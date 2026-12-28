# 实时事件流（SSE）与 MCP

> 本文档是 [api.md](api.md) 的子文档，覆盖 `GET /api/events` 实时事件流与 MCP 端点契约。认证、通用约定与错误码见 [api.md](api.md)；事件中心内部机制见 [architecture.md](architecture.md)；事件的安全边界见 [security.md](security.md)。

## 实时事件流（SSE）

`GET /api/events` 以 SSE（Server-Sent Events，服务器发送事件）长连接推送服务端事件。REST 接口与行为保持不变，SSE 只做增量通知；完整状态仍由 REST 提供，前端按事件类型更新本地状态或重新拉取对应快照。

### 鉴权、同源与响应头

- 与 REST 共用 Bearer 令牌与同源检查：令牌放在请求头 `Authorization: Bearer <token>`，不要放在 URL 查询参数；未认证返回 `401 unauthorized`，跨源或非法 Origin 返回 `403 origin_forbidden`，错误体为与其它接口一致的 JSON（`Content-Type: application/json; charset=utf-8`），不会建立事件流。
- 浏览器用 `fetch` 携带 `Authorization` 请求头流式读取响应体；不使用原生 `EventSource`（它无法设置请求头）。
- 成功响应头：

```http
Content-Type: text/event-stream; charset=utf-8
Cache-Control: no-cache
Connection: keep-alive
X-Accel-Buffering: no
```

- 只有 `GET`；其它方法按未知 API 路径处理（认证后返回 `404 not_found`）。
- 服务关闭或事件中心关闭时，事件流结束并断开。

### 帧格式与心跳

每条事件立即 flush：

```text
id: <seq>
event: <type>
data: <json>

```

- `id` 是进程内事件序号，从 1 开始单调递增，重启归零，用于 `Last-Event-ID` 续传。
- `data` 是单行紧凑 JSON。
- 心跳：空闲时每 15 秒发送 SSE 注释帧 `: ping\n\n` 并 flush；注释帧不带 `id`、`event`、`data`。心跳间隔固定，不提供配置项或启动参数。
- `resync` 是服务端控制事件，同样带 `id` 与 `data`（见下）。

### 事件类型与 payload

payload 的 JSON 形状与 REST 资源对象一致，可直接复用客户端类型。

| 事件 | 触发 | payload |
|---|---|---|
| `host.created` / `host.updated` | 主机创建/更新成功；`POST /api/profiles/{id}/test` 确认并固定主机指纹时也会发 `host.updated` | Host 对象（同 `GET /api/hosts` 元素） |
| `host.deleted` | 主机删除成功 | `{"id":"host_..."}`；随主机删除的 Profile 不单独广播，前端据 `host_id` 移除或重拉快照 |
| `credential.created` / `credential.updated` | 凭据创建/更新成功 | Credential 对象（不含秘密） |
| `credential.deleted` | 凭据删除成功 | `{"id":"cred_..."}` |
| `profile.created` / `profile.updated` | 连接身份创建/更新成功 | Profile 对象 |
| `profile.deleted` | 连接身份删除成功 | `{"id":"prof_..."}` |
| `settings.updated` | `PUT /api/settings` 成功（没有字段变化时也会广播） | 设置视图，同 `GET /api/settings` |
| `autostart.updated` | `PUT /api/autostart` 成功 | 自启动状态，同 `GET /api/autostart` |
| `terminal.created` | 终端创建并持久化成功（启动握手完成后） | Terminal 对象，状态 `idle` |
| `terminal.updated` | 任务开始/完成引起的 `running`/`idle` 变化；连接断开 `disconnected` | Terminal 对象（含实时 `current_task_id`、`last_error` 等） |
| `terminal.deleted` | 终端关闭：手动关闭、空闲回收、关闭时断线，或关闭仅存在于数据库的已断开终端 | `{"id":"term_..."}`；该终端转为 `closed`，历史记录仍保留在 `GET /api/terminals` |
| `task.created` | 新任务行创建（状态 `queued`） | Task 对象 |
| `task.updated` | 任务状态流转：`running`、`rejected`、`awaiting_approval`、`failed`、`succeeded`、`unknown`、`cancelled` | Task 对象（与 `GET /api/tasks/{id}` 一致，终态含 `exit_code`/`finished_at`/`error`/`output_truncated`） |
| `task.output` | 运行中的任务产生新输出（按批次合并，见下） | `{"task_id","offset","data","next_offset"}` |
| `audit.created` | 任意审计记录写入成功后 | AuditEntry（同 `GET /api/audit` 元素，不含秘密） |
| `resync` | 见「续传与 `resync`」 | `{"reason":"..."}` |

补充语义：

- 幂等重放（`POST /api/tasks` 携带相同 `request_id` 且负载一致，返回已有任务）不重新广播 `task.created`；已有任务后续的真实状态变化仍正常广播。
- `POST /api/tasks/{id}/interrupt` 只发送 Ctrl-C，不产生 `task.updated`，只写审计 `task.interrupted`（以 `audit.created` 推送）；真实结果由后续 `task.updated` 广播。
- 策略拒绝/挂起会先广播 `task.created`（`queued`），再广播 `task.updated`（`rejected` / `awaiting_approval`）；策略求值失败或输出文件创建失败对应 `task.updated` 的 `failed`。
- 后台异步变化（任务完成、断线、空闲回收、输出）与 REST/MCP 触发的操作使用同一事件源；MCP 的终端与任务操作同样广播事件。
- 事件按状态变化发生顺序广播；跨协程的先后以 `id` 递增为准。
- 事件流包含与 REST 相同的数据范围，凭据事件绝不包含密码、私钥或口令。

#### `task.output` 语义

```json
{
  "task_id": "task_...",
  "offset": 0,
  "data": "命令输出文本",
  "next_offset": 21
}
```

- `offset` 与 `next_offset` 是输出文件中的**字节**位置，与 `GET /api/tasks/{id}/output` 的字节游标一致；`next_offset = offset + len(data)`（按 UTF-8 字节计）。
- 同一任务的连续 `task.output` 首尾相接：上一条的 `next_offset` 等于下一条的 `offset`，从 0 开始。
- `data` 使用与输出读取相同的 UTF-8 边界处理：批次边界的尾部未完整字符留到下一条事件，不会在事件边界切开一个字符；只有任务结束时仍未完整的字节会在最终事件中原样发出（与输出读取在文件末尾的行为一致）。
- 事件是批量的：输出泵累积字节后约每 75 毫秒 flush 一次，单条事件最多 32 KiB 原始字节（超出时切片并在 rune 边界对齐），任务结束时 flush 剩余字节。合并与节流不改变输出文件内容、写入顺序、上限与截断语义。
- 只发送实际写入输出文件的字节；达到单任务输出上限后不再有新字节，也不会发送虚假增量，截断由 `task.updated` 的 `output_truncated` 和审计 `task.output_truncated` 体现。
- 前端按 `offset` 续接/去重；本地游标与事件 `offset` 不一致或收到 `resync` 时，应改用 REST 读取输出。

### 续传：`Last-Event-ID` 与 `resync`

服务端在环形缓冲中保留最近 1024 条事件（进程内；重启后序号归零、缓冲清空）。

- 请求带 `Last-Event-ID: <seq>`（头名匹配大小写不敏感）时：
  - 若该游标仍可续传（不早于最老缓冲事件的前一条，且不大于当前最新序号），按序补发其后的事件再转入实时推送；等于最新序号时只转入实时推送。
  - 若该游标已被淘汰、领先于当前最新序号（例如服务重启后客户端仍带旧 ID），或头值不是合法的无符号整数，先发送一条 `resync` 事件，再转入实时推送。
- 不带 `Last-Event-ID`（或值为空）：不补发历史，直接实时订阅；前端首屏自行通过 REST 拉取快照。
- `resync` 事件：

```text
id: <seq>
event: resync
data: {"reason":"last_event_id_stale"}
```

`reason` 取值：

| reason | 含义 |
|---|---|
| `last_event_id_stale` | `Last-Event-ID` 已被环形缓冲淘汰或领先于服务端当前序号。 |
| `invalid_last_event_id` | `Last-Event-ID` 不是合法的无符号整数。 |
| `subscriber_lagged` | 订阅者消费过慢，服务端队列溢出并丢弃了中间排队的已发送范围；广播方不会被阻塞。 |

`resync` 的 `id` 是新游标：其后每条事件的 `id` 都大于它。收到 `resync` 后前端必须重新拉取相关 REST 快照（列表/详情/输出），再继续应用后续事件；不要把 `resync` 当作某个资源的更新。

- 客户端断开、请求取消或服务关闭时服务端会退订并退出；事件中心对慢客户端只做非阻塞投递，不会拖慢 SSH 输出泵、配置写接口或其它订阅者。

## MCP

### 传输与鉴权

- 端点：`/mcp`（同时注册 `/mcp/`）。
- 使用官方 Go SDK 的 Streamable HTTP 传输，`Stateless: true`。
- 与 REST 共用 Bearer 令牌与同源检查；未认证同样返回 `401`。
- 服务端指令要求 Agent：任务异步执行，轮询状态与输出；`unknown`/`failed` 不得自动重试；主机信任必须在 Web/REST 侧建立；服务端不泄露凭据秘密。

### 工具清单

| 工具 | 输入 | 成功输出 |
|---|---|---|
| `hosts_list` | 无 | `{"hosts":[HostView...]}`；HostView 含 `id`、`name`、`address`、`port`、`notes`、`trusted`、`created_at`，不含指纹。 |
| `profiles_list` | 无 | `{"profiles":[Profile...]}`；含 `credential_id`，不含秘密。 |
| `terminals_list` | 无 | `{"terminals":[Terminal...]}`。 |
| `terminals_open` | `{"profile_id","title"?}` | `{"terminal":Terminal}`。 |
| `terminals_close` | `{"terminal_id"}` | `{"terminal_id","closed":true}`。 |
| `commands_run` | `{"terminal_id","command","purpose"?,"actor_id"?,"agent_id"?,"request_id"?}` | `{"task":Task}`；重放时带 `"replayed":true`。 |
| `commands_status` | `{"task_id"}` | `{"task":Task}`。 |
| `commands_output` | `{"task_id","offset"?,"limit"?}` | `{"data","next_offset","has_more"}`。 |
| `commands_interrupt` | `{"task_id"}` | `{"task":Task}`（中断前快照）。 |

MCP 行为与 REST 的对应关系：

- `terminals_open` 同样要求主机指纹已固定，否则以 `host_key_untrusted`/`host_key_changed` 失败；MCP 没有确认指纹的工具。
- `commands_run` 提交后立即返回，通常状态为 `running`；一个终端同时只能有一个任务，忙时返回 `terminal_busy`。
- `commands_output` 使用与 REST 相同的字节游标、默认 65536 字节与 1 MiB 上限，但不做 REST 这样的参数校验：负 `offset` 按 0 处理，`limit <= 0` 使用默认值。
- `commands_interrupt` 只发送 Ctrl-C，不直接产生 `cancelled`；真实退出由 Shell 报告。
- `commands_status` 读取数据库中的任务；`output_truncated` 字段同样适用。

### 工具错误

MCP 工具的业务失败不使用 JSON-RPC 层面的错误，而是返回 `isError: true` 的结果，内容为一段 JSON 文本：

```json
{ "error": "可读信息", "code": "错误码", "fingerprint": "可选指纹" }
```

错误码与 REST 一致（见 [api.md](api.md)「错误码」）。调用方应先检查 `isError`，再解析文本。
