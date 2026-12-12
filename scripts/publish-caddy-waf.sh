#!/usr/bin/env bash
# 构建 WAF 增强版 Caddy 并发布到公开发行仓库 by-yitong/litepanel-dist。
# 面板「安装 Caddy → WAF 版」按 releases/latest/download/caddy-waf-linux-amd64 拉取,
# 发布新 Release 即完成更新(面板无需改代码)。
#
# 用法:
#   ./scripts/publish-caddy-waf.sh                 # 默认 tag: caddy-waf-v<官方Caddy版本>
#   TAG=caddy-waf-v2.11.8 ./scripts/publish-caddy-waf.sh
set -euo pipefail

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST_REPO="by-yitong/litepanel-dist"
ASSET="caddy-waf-linux-amd64"
OUT="$REPO/backend/caddy-linux"

log() { printf '\033[1;34m[publish]\033[0m %s\n' "$*"; }
die() { printf '\033[1;31m[publish]\033[0m %s\n' "$*" >&2; exit 1; }

# ---------- 1. xcaddy 构建(coraza + ratelimit,与 deploy.sh 同参) ----------
XCGO="$(command -v xcaddy || true)"
if [ -z "$XCGO" ] && [ -x "$(go env GOPATH)/bin/xcaddy" ]; then
  XCGO="$(go env GOPATH)/bin/xcaddy"
fi
[ -n "$XCGO" ] || { go install github.com/caddyserver/xcaddy/cmd/xcaddy@latest; XCGO="$(go env GOPATH)/bin/xcaddy"; }

log "构建 WAF Caddy ..."
GOOS=linux GOARCH=amd64 "$XCGO" build \
  --with github.com/corazawaf/coraza-caddy/v2 \
  --with github.com/mholt/caddy-ratelimit \
  --output "$OUT"

# ---------- 2. 产物校验(面板安装时同口径) ----------
"$OUT" list-modules 2>/dev/null | grep -q 'http.handlers.waf' || die "产物缺少 coraza 模块"
CADDY_VER="$("$OUT" version | head -1 | awk '{print $1}')"
log "产物就绪:Caddy $CADDY_VER(模块校验通过)"

# ---------- 3. 发布(同 tag 重发则覆盖资产) ----------
TAG="${TAG:-caddy-waf-v$CADDY_VER}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
cp "$OUT" "$TMP/$ASSET"

if gh release view "$TAG" -R "$DIST_REPO" >/dev/null 2>&1; then
  log "Release $TAG 已存在,覆盖资产 $ASSET ..."
  gh release upload "$TAG" -R "$DIST_REPO" "$TMP/$ASSET" --clobber
else
  log "创建 Release $TAG ..."
  gh release create "$TAG" -R "$DIST_REPO" "$TMP/$ASSET" \
    --title "WAF 增强版 Caddy $CADDY_VER" \
    --notes "Caddy $CADDY_VER + coraza-caddy(内嵌 OWASP CRS)+ caddy-ratelimit,linux/amd64。LitePanel 面板「安装 Caddy」选 WAF 版即自动下载。"
fi

URL="https://github.com/$DIST_REPO/releases/latest/download/$ASSET"
log "已发布:$URL"
curl -sIL "$URL" | grep -q '^HTTP/2 200' && log "匿名下载验证通过" || die "匿名下载验证失败"
