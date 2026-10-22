# Containers 容器 — 共享相关契约(v0.7)

容器接口完整契约(列表字段来源、未安装 Docker 降级)见 [docs/api.md](../api.md) 的 Containers 章节;本文档只维护 v0.7 资源共享引入的变更,与代码同步。

## 列表新增字段

`GET /api/v1/containers` 的 ContainerItem 新增:

```json
{
  "id": "a1b2c3d4e5f6",
  "name": "lp-1-web",
  "owner": "admin",
  "shared": true,
  "...": "..."
}
```

- `shared`:当前请求用户是**被共享者**(非归属人、非 admin)时为 `true`;归属行(admin 或 `litepanel.owner` 标签命中自己)恒为 `false`。

可见性变更(v0.7):普通用户除带自己归属标签的容器外,还可见**共享给自己或所有人**(含 `view` 及以上)的容器;其余容器不可见。admin 行为不变。

## 操作与日志权限矩阵

归属人(`litepanel.owner` 标签命中)/admin 恒全权限;被共享者按授权档位:

| 操作 | 所需权限 | 不足时响应 |
|---|---|---|
| `GET /containers`(列表可见) | `view` | 未共享/不存在 → 该项不出现 |
| `GET /containers/:id/logs` | `view` | `404` `容器不存在或无权访问` |
| `POST /containers/:id/operations`:`start` / `stop` / `restart` | `manage` | `403` `共享权限不足` |
| `POST /containers/:id/operations`:`remove` | `delete` | `403` `共享权限不足` |

无任何授权时按 id 操作/读日志 → `404` `容器不存在或无权访问`(不泄露存在性);Docker 列表失败按 500 返回;未安装 Docker 时操作接口仍为 400 `未安装 Docker`。
