# 终端 Web SSH(/api/v1/terminal)

基于 WebSocket + PTY 的交互式终端,对标 mdserver-web 的 webssh。面板在服务端以 PTY 运行 shell,前端(如 xterm.js)通过 JSON 文本帧双向转发输入输出。

**多用户(v0.6)**:所有登录用户可用。普通用户会话工作目录为 `<wwwroot>/<username>`(启动前自动创建);admin 工作目录不变。注意:面板以单一系统用户运行,终端即该 OS 用户的完整权限,不做命令级限制(非安全隔离边界)。

## 握手

```
GET /api/v1/terminal/ws?token=<jwt>
```

- 协议:HTTP Upgrade → WebSocket(HTTPS 环境用 `wss://`,开发环境 `ws://`)。
- 认证:浏览器 WebSocket 无法携带 `Authorization` 头,统一使用 `?token=<jwt>` 查询参数(与 SSE 相同的认证回退,由 authRequired 中间件处理)。
- 初始终端尺寸:80 列 x 24 行;连接建立后客户端应立即发送 `resize` 帧同步真实尺寸。
- shell:`/bin/bash`(不存在时回退 `/bin/sh`),环境变量继承面板进程并强制 `TERM=xterm-256color`。

握手错误(升级前按普通 HTTP 响应):

| HTTP | 场景 |
|---|---|
| 401 | 缺少 token / token 无效或已过期 |
| 400 | WebSocket 升级失败(非法升级请求) |

## 消息协议

全部为 JSON **文本帧**(`TextMessage`)。

### 客户端 → 服务端

| type | 字段 | 说明 |
|---|---|---|
| `input` | `data: string` | 写入 PTY 的按键/粘贴内容,含 `\r`(回车)、`\n`、控制序列(`\u0003`=Ctrl+C 等) |
| `resize` | `cols: int`、`rows: int` | 终端尺寸变化(cols/rows 需 > 0,否则忽略) |

未知 `type` 或非法 JSON 帧直接忽略,不报错、不断连。单条消息长度上限 1MB,超限服务端主动断开。

### 服务端 → 客户端

| type | 字段 | 说明 |
|---|---|---|
| `output` | `data: string` | PTY 输出(UTF-8 有损转换;跨读块截断的多字节序列已拼接完整,非法字节替换为 U+FFFD) |
| `exit` | `code: int` | shell 进程退出码,此帧之后服务端关闭连接 |

`exit.code` 语义:

- `0`:shell 正常退出(如执行 `exit`)。
- `>0`:shell 以非零码退出。
- `-1`:会话数超限、shell 启动失败、shell 被信号杀死或异常退出。

### 示例帧

```json
// 客户端:键入命令
{ "type": "input", "data": "ls -la\r\n" }
// 客户端:调整尺寸
{ "type": "resize", "cols": 120, "rows": 40 }

// 服务端:PTY 输出
{ "type": "output", "data": "root@panel:~# " }
// 服务端:会话结束
{ "type": "exit", "code": 0 }
```

## 会话行为

- **并发上限 5**:面板全局最多 5 个同时存活的终端会话。超限时服务端立即发送:
  1. `{ "type": "output", "data": "会话数已达上限(最多 5 个),请先关闭其他终端会话后再试" }`
  2. `{ "type": "exit", "code": -1 }`
  随后关闭连接(不启动任何 shell)。
- **结束条件**:客户端断开 WebSocket、或 shell 进程退出,任一发生 → 服务端杀死 shell 进程 → 发送 `exit` 帧 → 关闭连接、释放会话名额。
- **不做断线重连**:连接断开会话即销毁,客户端需重新建立连接。

## 前端接入示例

```js
const ws = new WebSocket(`wss://panel.example.com/api/v1/terminal/ws?token=${getToken()}`);
ws.onmessage = (e) => {
  const msg = JSON.parse(e.data);
  if (msg.type === "output") term.write(msg.data);
  if (msg.type === "exit") ws.close();
};
ws.onopen = () => {
  ws.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
};
term.onData((data) => ws.send(JSON.stringify({ type: "input", data })));
term.onResize(({ cols, rows }) => ws.send(JSON.stringify({ type: "resize", cols, rows })));
```
