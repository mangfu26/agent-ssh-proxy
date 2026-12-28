# 任务与审计接口

> 本文档是 [api.md](api.md) 的子文档，覆盖任务（列表/统计/提交/查询/中断/输出）与审计的请求/响应契约。认证、通用约定与错误码见 [api.md](api.md)；任务状态机、输出字节游标与 unknown 判定见 [protocol.md](protocol.md)。

## 任务

### 列出任务

```text
GET /api/tasks?host_id=<id>&terminal_id=<id>&status=<status>&limit=500&before=<任务ID>
```

- 过滤条件 `host_id`、`terminal_id`、`status` 都可省略。
- `limit` 默认 500，必须为正整数（非法返回 `400 invalid_limit`），上限 1000，超过按 1000 截断。
- 结果按 `created_at DESC, id DESC` 排序，返回 Task 数组。
- `before` 可选，值为上一页最后一条任务的 `id`；服务端校验该任务存在，不存在返回 `400 invalid_cursor`。返回排序上严格位于该任务之后（更旧）的任务，并继续应用筛选条件；游标任务本身无需匹配当前筛选条件。页面大小仍是 `limit`，调用方以「当前页为空」判断已到末尾。

### 任务统计

```text
GET /api/tasks/summary
```

返回轻量统计对象（不拉取任务列表）：

```json
{
  "active": 2,
  "awaiting_approval": 1,
  "abnormal_24h": 3
}
```

- `active`：`status` 属于 `queued`、`evaluating`、`awaiting_approval`、`running` 的任务总数。
- `awaiting_approval`：`status` 为 `awaiting_approval` 的任务总数。
- `abnormal_24h`：`status` 属于 `failed`、`rejected`、`unknown` 且 `created_at` 不早于当前 UTC 时间减 24 小时的任务数。

### 提交任务

```json
{
  "terminal_id": "<终端ID>",
  "command": "pwd; uname -a",
  "purpose": "检查工作目录与内核版本",
  "actor_id": "local-user",
  "agent_id": "my-agent",
  "request_id": "<本次逻辑请求唯一ID>"
}
```

- `terminal_id`、`command` 必填；`command` 不能为空白。`command` 缺失或为空白返回 `400 invalid_command`，`terminal_id` 缺失返回 `400 invalid_task`。
- HTTP 请求省略 `actor_id` 时记为 `web`；MCP 省略时记为 `api`。两者都只是来源标记。
- 新任务返回 `201`；`request_id` 命中已有任务且负载一致时返回 `200`（重放）。
- 同一终端正在运行任务时返回 `409 terminal_busy`；终端存在但不可接受命令时返回 `409 terminal_not_ready` 或 `409 terminal_not_connected`。
- 相同 `request_id` 配合不同负载返回 `409 request_conflict`。
- 返回 Task 对象不代表命令已经执行完成。

Task 对象：

```json
{
  "id": "task_...",
  "terminal_id": "term_...",
  "host_id": "host_...",
  "command": "pwd; uname -a",
  "purpose": "检查工作目录与内核版本",
  "actor_id": "local-user",
  "agent_id": "my-agent",
  "status": "running",
  "created_at": "2026-01-02T03:04:05Z",
  "started_at": "2026-01-02T03:04:05Z",
  "output_truncated": false
}
```

- `exit_code`、`started_at`、`finished_at`、`error` 在无值时省略。
- `output_truncated` 总是存在；仅在输出超过单任务上限、确实丢弃了字节时为 `true`。
- 任务状态与 unknown 语义见 [protocol.md](protocol.md)。

### 查询任务

`GET /api/tasks/{id}` 返回 Task 对象；任务不存在返回 `404 not_found`。

### 中断任务

`POST /api/tasks/{id}/interrupt`，请求体可为空或 `{}`。

- 只向该终端当前任务的远端 PTY 写入 Ctrl-C，不等待命令结束。
- 成功返回 `200` 和中断前的任务快照；真实结果仍需继续查询。
- 任务不是当前运行任务：`409 task_not_running`；终端不在线：`409 terminal_not_connected`；写入失败：`409 interrupt_failed`。

### 读取输出

```text
GET /api/tasks/{id}/output?offset=0&limit=65536
```

- `offset` 默认 0，必须非负，负值返回 `400 invalid_offset`；`limit` 默认 65536，必须为正，服务端上限 1 MiB。
- `offset` 是**字节**游标，不是字符数；继续读取时使用响应中的 `next_offset`。
- 响应：

```json
{
  "data": "命令输出文本",
  "next_offset": 21,
  "has_more": false
}
```

- 页尾可能被裁剪到完整 UTF-8 边界；页面不会包含半个字符（单个 rune 大于整页的极端情况除外）。
- `has_more: false` 只表示当前已读到文件末尾；运行中的任务仍可能继续产生输出。
- 任务没有输出文件时返回空 `data` 和 `next_offset=0`。

## 审计

```text
GET /api/audit?limit=100&host_id=<id>&before_id=<审计ID>
```

- `limit` 默认 100，最大 1000，必须为正整数。
- `host_id` 可选。
- `before_id` 可选，必须为正整数（非法返回 `400 invalid_cursor`）；只返回 `id` 小于该值的记录，`host_id` 筛选继续生效。
- 返回 AuditEntry 数组，按 `id DESC`（最新在前）排序。

AuditEntry：

```json
{
  "id": 42,
  "type": "terminal.opened",
  "actor_id": "web",
  "host_id": "host_...",
  "terminal_id": "term_...",
  "task_id": "task_...",
  "message": "terminal opened for profile deploy",
  "created_at": "2026-01-02T03:04:05Z"
}
```

`host_id`、`terminal_id`、`task_id` 在无关时省略。审计不记录凭据正文；`actor_id` 是来源标记（配置操作通常为 `web`，MCP 操作为 `mcp`，系统事件为 `system`）。
