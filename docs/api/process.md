# Process API 进程管理

基础前缀 `/api/v1/processes`,需认证(`Authorization: Bearer <jwt>`)。响应 envelope 与通用错误码见 [api.md](../api.md)。

**本模块两个接口均为 admin-only**(进程列表与结束进程):普通用户调用 → 403 `需要管理员权限`。

纯实时采集(读取 `/proc`),无持久化、无新数据表。

## 进程结构

```json
{
  "pid": 1234,
  "ppid": 1,
  "name": "node",
  "user": "admins",
  "status": "running",
  "cpuPercent": 12.34,
  "memPercent": 4.2,
  "memory": 104857600,
  "threads": 9,
  "startTime": "2026-10-20T08:30:00+08:00",
  "command": "node server.js --port 3000"
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| pid | int | 进程号 |
| ppid | int | 父进程号 |
| name | string | 可执行名;取不到 name 的进程(通常已退出)不返回 |
| user | string | 属主用户名;解析失败回退为 uid 的十进制字符串 |
| status | string | `running` / `sleeping` / `stop` / `zombie` / `idle` / `wait` / `dead` / `unknown`(未知值与取不到时归 `unknown`) |
| cpuPercent | float | CPU 占用百分比,约 200ms 采样窗口;进程退出/采样失败为 0 |
| memPercent | float | 内存百分比;取不到为 0 |
| memory | int | RSS 字节;取不到为 0 |
| threads | int | 线程数;取不到为 0 |
| startTime | string | 启动时间 RFC3339(带本地时区);取不到为空字符串 |
| command | string | 完整命令行(各参数空格连接);为空(内核线程/僵尸)或失败时回退 `name` |

## GET /api/v1/processes

查询进程实时列表,按 `cpuPercent` 降序排列(并列按 `memory` 降序)。僵尸进程同样可见(零值兜底,不跳过)。

### 响应

```json
{
  "code": 0,
  "message": "success",
  "data": [
    { "pid": 1234, "ppid": 1, "name": "node", "user": "admins", "status": "running", "cpuPercent": 12.34, "memPercent": 4.2, "memory": 104857600, "threads": 9, "startTime": "2026-10-20T08:30:00+08:00", "command": "node server.js --port 3000" },
    { "pid": 987, "ppid": 2, "name": "kworker/0:1", "user": "0", "status": "idle", "cpuPercent": 0, "memPercent": 0, "memory": 0, "threads": 1, "startTime": "2026-10-01T09:00:00+08:00", "command": "kworker/0:1" }
  ]
}
```

### 错误码

| HTTP | 场景 |
|---|---|
| 500 | 读取系统进程列表失败 |

底层实现:gopsutil v4(`process.Pids()` → 逐个构造)。CPU 占用为两次 `CPUPercent()` 采样:先对全部进程预热一次建立基线,等待约 200ms,再取第二次调用值作为真实占用,因此本接口固有耗时约 200ms+。除 `name` 外的字段获取失败一律零值兜底,不跳过进程。

## POST /api/v1/processes/:pid/kill

结束指定进程(单点发送信号,不杀进程组)。

### 请求

路径参数 `pid`:目标进程号,须为正整数。

```json
{ "signal": "term" }
```

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| signal | string | 否 | `term`(缺省/空串,发 SIGTERM)/ `kill`(发 SIGKILL);其他非空值 → 400 |

### 响应

```json
{ "code": 0, "message": "success", "data": null }
```

### 错误码

| HTTP | 场景 |
|---|---|
| 400 | `pid` 非数字或 <=0(「非法的 pid」)/ `signal` 非法(「signal 仅支持 term/kill」)/ 目标为 init 进程(pid<=1,「拒绝结束 init 进程」)/ 目标为面板自身进程(「拒绝结束面板自身进程」) |
| 403 | 面板进程权限不足(EPERM,「无权限结束该进程(面板进程权限不足)」) |
| 404 | 进程不存在(ESRCH) |
| 500 | 其他发送失败 |

底层实现:`syscall.Kill(pid, SIGTERM|SIGKILL)`。守卫:pid<=1 与面板自身 pid 直接 400 拒绝,不发信号。

操作审计:kill 成功后记录 `action="process.kill"`,`targetType="process"`,`targetID=null`,`targetName="<pid>:<进程名>"`(名字尽力而为,进程已退出或取不到时仅记 pid),`detail="signal=term|kill"`。
