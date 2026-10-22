# 计划任务 API(Crons)

面板版本 `0.1.0`。基础前缀 `/api/v1`,以下接口均需 `Authorization: Bearer <jwt>`(通用 envelope 与错误码见 docs/api.md「通用约定」)。

**多用户(v0.6)**:CronJob 带 `ownerId`/`ownerUsername` 归属;普通用户仅见、仅可操作自己的任务(访问他人任务 → `404`),`name` 唯一性按用户范围;`run` 与调度器触发的执行,产生的 Task 归任务所有者。admin 全量。

计划任务由 5 字段 cron 表达式(分 时 日 月 周)驱动,调度器每 20s 检查一次;漏跑不补,同一任务上一次执行未结束时跳过本次触发。

## 数据模型 CronJob

| 字段 | 类型 | 说明 |
|---|---|---|
| id | int | 主键 |
| name | string | 任务名称,唯一 |
| spec | string | 5 字段 cron 表达式,支持 `*`、`*/n`、`a`、`a-b`、`a-b/n`、`a/n` 与逗号列表(如 `1,15 2-6/2 * * 1-5`) |
| type | string | `shell`(脚本内容)/ `url`(GET 请求地址) |
| command | string | shell 脚本内容或 URL |
| enabled | bool | 是否启用 |
| lastRunAt | string/null | 上次触发时间 |
| lastStatus | string | 上次执行状态:`running` / `success` / `failed` |
| lastTaskId | int/null | 上次执行对应的任务中心 Task ID |
| createdAt / updatedAt | string | 时间戳 |
| nextRunAt | string/null | 服务端计算的下一次触发时间(列表/详情接口附加字段;禁用时为 null) |

## GET /api/v1/crons

任务列表(按 id 正序),每项附计算出的 `nextRunAt`。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": [
    {
      "id": 1,
      "name": "每日备份",
      "spec": "30 3 * * *",
      "type": "shell",
      "command": "/opt/backup.sh",
      "enabled": true,
      "lastRunAt": "2026-10-17T03:30:00+08:00",
      "lastStatus": "success",
      "lastTaskId": 42,
      "createdAt": "2026-10-01T10:00:00+08:00",
      "updatedAt": "2026-10-17T03:30:05+08:00",
      "nextRunAt": "2026-10-18T03:30:00+08:00"
    }
  ]
}
```

## POST /api/v1/crons

新建计划任务。校验失败(名称为空 / spec 不可解析 / type 非法 / command 为空 / 名称重复)→ 400。

请求:

```json
{ "name": "每日备份", "spec": "30 3 * * *", "type": "shell", "command": "/opt/backup.sh", "enabled": true }
```

响应:

```json
// 200
{ "code": 0, "message": "success", "data": { "id": 1, "name": "每日备份", "spec": "30 3 * * *", "type": "shell", "command": "/opt/backup.sh", "enabled": true, "lastRunAt": null, "lastStatus": "", "lastTaskId": null, "createdAt": "2026-10-17T10:00:00+08:00", "updatedAt": "2026-10-17T10:00:00+08:00", "nextRunAt": "2026-10-18T03:30:00+08:00" } }
// 400
{ "code": 400, "message": "cron 表达式必须为 5 个字段(分 时 日 月 周): \"bad spec\"", "data": null }
```

## PUT /api/v1/crons/:id

全量更新任务定义(同 POST 校验规则),更新后调度立即生效。任务不存在 → 404。

请求/响应:同 POST(路径参数 `id` 为任务 ID)。

## DELETE /api/v1/crons/:id

删除任务定义;历史执行记录(Task)保留,仍可在任务中心查看。任务不存在 → 404。

```json
// 200
{ "code": 0, "message": "success", "data": { "ok": true } }
```

## POST /api/v1/crons/:id/run

立即执行一次(忽略 enabled,不影响调度节奏);返回本次执行的 Task ID。
同一任务上一次执行尚未结束 → 400。任务不存在 → 404。

```json
// 200
{ "code": 0, "message": "success", "data": { "taskId": 43 } }
// 400
{ "code": 400, "message": "上一次执行尚未结束", "data": null }
```

执行行为:
- `shell`:脚本写入 `<dataDir>/crons/<任务ID>.sh` 后以 `bash` 运行(独立进程组,可取消,输出进任务日志);
- `url`:发起 GET 请求,超时 30s,任务日志记录 HTTP 状态码与响应前 1KB;状态码 ≥ 400 判为失败。

## POST /api/v1/crons/:id/enabled

启用/停用任务,调度立即生效(停用后 `nextRunAt` 为 null)。任务不存在 → 404。

请求:

```json
{ "enabled": false }
```

响应:同 GET 列表项结构(更新后的任务)。

## GET /api/v1/crons/:id/runs

最近 20 条执行记录(Task 实体,按 targetType=`cron`、targetId=任务 ID 过滤,id 倒序)。任务不存在 → 404。

```json
// 200
{
  "code": 0,
  "message": "success",
  "data": [
    { "id": 43, "type": "cron", "name": "计划任务: 每日备份", "status": "success", "targetType": "cron", "targetId": 1, "error": "", "createdAt": "2026-10-17T03:30:00+08:00", "startedAt": "2026-10-17T03:30:00+08:00", "finishedAt": "2026-10-17T03:30:05+08:00" }
  ]
}
```

## POST /api/v1/crons/validate

校验表达式并预览接下来 3 次触发时间(非法时 HTTP 仍为 200,`valid=false` 且 `nextRuns` 为空数组)。

请求:

```json
{ "spec": "*/10 * * * *" }
```

响应:

```json
// 200 合法
{ "code": 0, "message": "success", "data": { "valid": true, "nextRuns": ["2026-10-17T10:10:00+08:00", "2026-10-17T10:20:00+08:00", "2026-10-17T10:30:00+08:00"] } }
// 200 非法
{ "code": 0, "message": "success", "data": { "valid": false, "error": "cron 表达式必须为 5 个字段(分 时 日 月 周): \"bad\"", "nextRuns": [] } }
```

## cron 表达式规则

- 5 字段依次为:分(0-59)、时(0-23)、日(1-31)、月(1-12)、周(0-7,0 与 7 均为周日);
- 每个字段支持 `*`、`*/n`、`a`、`a-b`、`a-b/n`、`a/n` 与逗号列表组合;
- 日与周字段同时受限时按标准 cron 语义取 OR(命中任一即触发),仅一方受限时只看该方;
- 不存在可达时间的表达式(如 `0 0 30 2 *`,2 月 30 日)在校验接口中 `valid=true` 但 `nextRuns` 为空。

## 错误码

| HTTP | 场景 |
|---|---|
| 400 | 名称/spec/type/command 校验失败、名称重复、执行中不允许重入、请求体解析失败 |
| 404 | 任务不存在 |
| 500 | 数据库读写失败等内部错误 |
