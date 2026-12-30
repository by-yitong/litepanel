#!/usr/bin/env python3
"""LitePanel AI 客户端(零依赖,Python 3 标准库)。

用法:
  export LITEPANEL_URL="http://服务器IP:8899"
  export LITEPANEL_TOKEN="lp_..."          # 面板「设置 → API Token」创建
  python3 litepanel_client.py sites
  python3 litepanel_client.py apps
  python3 litepanel_client.py docker-status
  python3 litepanel_client.py agent-tools
  python3 litepanel_client.py agent exec '{"command":"hostname"}'
  python3 litepanel_client.py get /sites
  python3 litepanel_client.py post /apply '{"manifest":{"apps":[],"sites":[]},"dryRun":true}'
  python3 litepanel_client.py put /sites/1 '{"remark":"x"}'
  python3 litepanel_client.py delete /sites/1

--url/--token 参数优先于环境变量。输出 JSON;失败打印 code/message/hint 并非零退出。
完整说明见同目录 SKILL.md。
"""
import argparse
import json
import os
import sys
import urllib.error
import urllib.request


def request(base, token, method, path, body=None):
    if not path.startswith("/"):
        path = "/" + path
    url = base.rstrip("/") + "/api/v1" + path
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method)
    req.add_header("Authorization", "Bearer " + token)
    req.add_header("X-LitePanel-Source", "cli")
    if data is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=120) as resp:
            return resp.status, json.loads(resp.read().decode() or "{}")
    except urllib.error.HTTPError as e:
        raw = e.read().decode(errors="replace")
        try:
            return e.code, json.loads(raw)
        except json.JSONDecodeError:
            return e.code, {"code": e.code, "message": raw[:500], "hint": ""}


def main():
    ap = argparse.ArgumentParser(description="LitePanel AI 客户端")
    ap.add_argument("--url", default=os.environ.get("LITEPANEL_URL", "http://127.0.0.1:8899"))
    ap.add_argument("--token", default=os.environ.get("LITEPANEL_TOKEN", ""))
    ap.add_argument("cmd", help="sites|apps|docker-status|agent-tools|agent|get|post|put|delete")
    ap.add_argument("args", nargs="*", help="路径/工具名与 JSON 参数")
    a = ap.parse_args()
    if not a.token:
        print("缺 Token:设置 LITEPANEL_TOKEN 或 --token(面板「设置 → API Token」创建)", file=sys.stderr)
        return 2

    shortcuts = {
        "sites": ("GET", "/sites", None),
        "apps": ("GET", "/apps", None),
        "docker-status": ("GET", "/docker/status", None),
        "containers": ("GET", "/containers", None),
        "crons": ("GET", "/crons", None),
        "agent-tools": ("GET", "/agent/tools", None),
        "openapi": ("GET", "/openapi.json", None),
    }
    if a.cmd in shortcuts:
        method, path, body = shortcuts[a.cmd]
    elif a.cmd == "agent":
        if not a.args:
            print("用法: agent <工具名> '<JSON>'", file=sys.stderr)
            return 2
        method, path = "POST", "/agent/tools/" + a.args[0]
        body = json.loads(a.args[1]) if len(a.args) > 1 else {}
    elif a.cmd in ("get", "post", "put", "delete"):
        if not a.args:
            print(f"用法: {a.cmd} <路径> ['<JSON>']", file=sys.stderr)
            return 2
        method, path = a.cmd.upper(), a.args[0]
        body = json.loads(a.args[1]) if len(a.args) > 1 else None
    else:
        print(f"未知命令 {a.cmd},见文件头用法", file=sys.stderr)
        return 2

    status, payload = request(a.url, a.token, method, path, body)
    print(json.dumps(payload, ensure_ascii=False, indent=2))
    if status == 202:
        print("已进写审批队列:请用户在面板批准,轮询 GET /api/v1/approvals", file=sys.stderr)
        return 0
    return 0 if status < 400 else 1


if __name__ == "__main__":
    sys.exit(main())
