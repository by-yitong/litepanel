#!/usr/bin/env bash
# LitePanel 一键部署:前端构建 → 嵌入 Go 二进制 → 上传服务器 → 重启并验证。
#
# 用法:
#   LP_SSH_PASS='<密码>' ./deploy.sh            # 默认 root@120.46.214.182
#   LP_SSH_HOST=user@1.2.3.4 LP_SSH_PASS=... ./deploy.sh
#
# 说明:
# - 前端经 go:embed 打进二进制,服务器不再需要 /opt/litepanel/dist;
#   脚本会顺手把 systemd 单元里的 LITEPANEL_DIST 环境变量移除(内嵌优先级最低,留着会被覆盖)。
# - 二进制先传 .new 再 mv 原子替换,避免写运行中文件(ETXTBSY)。
# - 密码只经环境变量 LP_SSH_PASS 传入,SSH_ASKPASS 临时文件用完即删,不落盘。
set -euo pipefail

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
HOST="${LP_SSH_HOST:-root@120.46.214.182}"
REMOTE_DIR="${LP_REMOTE_DIR:-/opt/litepanel}"
UNIT="${LP_UNIT:-/etc/systemd/system/litepanel.service}"
PORT="${LP_PORT:-8899}"
BIN="$REPO/backend/litepanel-linux"

log() { printf '\033[1;34m[deploy]\033[0m %s\n' "$*"; }
die() { printf '\033[1;31m[deploy]\033[0m %s\n' "$*" >&2; exit 1; }

# ---------- 1. 前端构建 ----------
log "构建前端 (frontend/dist) ..."
cd "$REPO/frontend"
[ -d node_modules ] || npm install --no-audit --no-fund
npm run build --silent
[ -f dist/index.html ] || die "前端构建失败:dist/index.html 不存在"

# ---------- 2. 嵌入并编译 ----------
log "拷贝 dist → backend/internal/web/dist 并编译 linux/amd64 二进制 ..."
rm -rf "$REPO/backend/internal/web/dist"
cp -r "$REPO/frontend/dist" "$REPO/backend/internal/web/dist"
cd "$REPO/backend"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$BIN" ./cmd/server
[ -x "$BIN" ] || die "编译失败"

# 本地冒烟:确认内嵌前端生效(临时数据目录,3 秒后自动退出)
log "本地冒烟:验证内嵌前端 ..."
SMOKE_DIR="$(mktemp -d)"
SMOKE_LOG="$(mktemp)"
(cd / && LITEPANEL_PORT=18899 LITEPANEL_DATA_DIR="$SMOKE_DIR" timeout 3 "$BIN" >"$SMOKE_LOG" 2>&1 || true)
grep -q "使用内嵌前端" "$SMOKE_LOG" || { cat "$SMOKE_LOG"; die "内嵌前端未生效(启动日志缺少释放记录)"; }
rm -rf "$SMOKE_DIR" "$SMOKE_LOG"
log "二进制就绪:$(du -h "$BIN" | cut -f1) $(basename "$BIN")"

# ---------- 2.5 构建 WAF 增强版 Caddy(LP_WITH_WAF=0 可跳过) ----------
# coraza-caddy(OWASP CRS 内嵌)+ caddy-ratelimit(为 CC 防护预留),与面板一起分发;
# 服务器上的 Caddy 由面板托管于 <DataDir>/caddy/caddy,替换后随 litepanel 重启生效。
CADDY_BIN=""
if [ "${LP_WITH_WAF:-1}" = "1" ]; then
  log "构建 WAF 增强版 Caddy (coraza + ratelimit) ..."
  XCGO="$(command -v xcaddy || true)"
  if [ -z "$XCGO" ] && [ -x "$(go env GOPATH)/bin/xcaddy" ]; then
    XCGO="$(go env GOPATH)/bin/xcaddy"
  fi
  if [ -z "$XCGO" ]; then
    log "xcaddy 不存在,go install 安装 ..."
    go install github.com/caddyserver/xcaddy/cmd/xcaddy@latest
    XCGO="$(go env GOPATH)/bin/xcaddy"
  fi
  CADDY_BIN="$REPO/backend/caddy-linux"
  GOOS=linux GOARCH=amd64 "$XCGO" build \
    --with github.com/corazawaf/coraza-caddy/v2 \
    --with github.com/mholt/caddy-ratelimit \
    --output "$CADDY_BIN" || die "WAF Caddy 构建失败"
  [ -x "$CADDY_BIN" ] || die "WAF Caddy 构建产物不存在"
  "$CADDY_BIN" list-modules 2>/dev/null | grep -q 'http.handlers.waf' || die "WAF Caddy 缺少 coraza 模块"
  log "WAF Caddy 就绪:$(du -h "$CADDY_BIN" | cut -f1) $(basename "$CADDY_BIN")(已校验 coraza 模块)"
fi

# ---------- 3. 上传(无 sshpass 时走 SSH_ASKPASS) ----------
if [ -z "${LP_SSH_PASS:-}" ] && ! ssh -o BatchMode=yes -o ConnectTimeout=5 "$HOST" true 2>/dev/null; then
  die "需要密码:请以 LP_SSH_PASS='<密码>' 环境变量提供"
fi

ASKPASS=""
ssh_run() {
  if [ -n "${LP_SSH_PASS:-}" ]; then
    if [ -z "$ASKPASS" ]; then
      ASKPASS="$(mktemp)"; printf '#!/bin/sh\nprintf "%%s\\n" "$LP_SSH_PASS"\n' >"$ASKPASS"; chmod +x "$ASKPASS"
    fi
    DISPLAY=:0 SSH_ASKPASS="$ASKPASS" SSH_ASKPASS_REQUIRE=force setsid \
      ssh -o StrictHostKeyChecking=accept-new "$HOST" "$@"
  else
    ssh -o BatchMode=yes "$HOST" "$@"
  fi
}
cleanup() { [ -n "$ASKPASS" ] && rm -f "$ASKPASS" || true; }
trap cleanup EXIT

log "上传到 $HOST:$REMOTE_DIR/litepanel.new ..."
ssh_run "cat > $REMOTE_DIR/litepanel.new" <"$BIN"

# WAF 增强版 Caddy:先传 .new 再原子替换,旧二进制留 .bak 便于手动回滚
# (替换磁盘文件不影响运行中的进程;随下方 systemctl restart litepanel,
#  同 cgroup 的 caddy 一并被停,面板 Recover 以新二进制拉起)。
# 路径:面板托管的 Caddy 在 <DataDir>/caddy/caddy;DataDir 优先取 systemd unit 的
# LITEPANEL_DATA_DIR(与 config.go resolveDataDir 的最高优先级一致),无则回退 REMOTE_DIR。
if [ -n "$CADDY_BIN" ]; then
  DATA_DIR="$(ssh_run "grep -o '^Environment=LITEPANEL_DATA_DIR=.*' $UNIT 2>/dev/null | cut -d= -f3 | tail -1" || true)"
  [ -n "$DATA_DIR" ] || DATA_DIR="$REMOTE_DIR"
  log "上传 WAF Caddy 到 $HOST:$DATA_DIR/caddy/caddy ..."
  ssh_run "
set -e
mkdir -p $DATA_DIR/caddy
if [ -f $DATA_DIR/caddy/caddy ]; then cp $DATA_DIR/caddy/caddy $DATA_DIR/caddy/caddy.bak; fi
"
  ssh_run "cat > $DATA_DIR/caddy/caddy.new" <"$CADDY_BIN"
  ssh_run "chmod 0755 $DATA_DIR/caddy/caddy.new && mv $DATA_DIR/caddy/caddy.new $DATA_DIR/caddy/caddy"
fi

# ---------- 4. 远端替换 + 重启 + 验证 ----------
log "替换二进制并重启 litepanel 服务 ..."
ssh_run "
set -e
chmod 0755 $REMOTE_DIR/litepanel.new
mv $REMOTE_DIR/litepanel.new $REMOTE_DIR/litepanel
if [ -f $UNIT ] && grep -q '^Environment=LITEPANEL_DIST' $UNIT; then
  sed -i '/^Environment=LITEPANEL_DIST/d' $UNIT
  systemctl daemon-reload
fi
systemctl restart litepanel
sleep 2
systemctl is-active litepanel
curl -fsS http://127.0.0.1:$PORT/api/v1/auth/status
echo
journalctl -u litepanel -n 3 --no-pager | tail -3
" || die "远程重启或验证失败"

log "部署完成:http://$HOST 换成服务器 IP 访问(端口 $PORT)"
