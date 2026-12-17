# HTTP 与 MCP 接口契约

> 本文档覆盖 REST 路由、请求/响应形状、错误码、鉴权与同源规则，以及 MCP 工具契约。阅读时机：改动接口、新增 MCP 工具、编写客户端或对接 Agent 前。任务/输出语义见 [protocol.md](protocol.md)。

服务默认地址 `http://127.0.0.1:8080`，版本 `0.2.0`。除 `/healthz` 和 Web 静态资源外，`/api/...` 与 `/mcp` 都需要认证。

## 认证与同源

```http
Authorization: Bearer <服务访问令牌>
```

- 令牌比较使用常量时间；缺失或错误返回 `401`，并带 `WWW-Authenticate: Bearer realm="agent-ssh-proxy"`。
- 所有 REST 与 MCP 请求共用同一个管理员令牌；令牌不区分用户或权限。
- 浏览器请求若带 `Origin` 头，必须与请求的 `Host` 同源（scheme 必须为 `http`/`https`，主机和端口一致；省略端口时按 scheme 默认 80/443 处理）。`Origin: null`、带路径/查询/片段的 Origin 或跨源请求返回 `403 origin_forbidden`。
- 不带 `Origin` 的请求（curl、MCP 客户端、原生应用）允许通过；服务不检查请求自身的传输 scheme，便于 TLS 终止代理保留原始 `Host`。
- 同源 `OPTIONS` 预检返回 `204`，并允许 `Authorization`、`Content-Type`、`Mcp-Session-Id`、`Mcp-Protocol-Version` 请求头。
- `/healthz` 与静态页面公开；静态页面本身不含数据，数据请求仍需令牌。

## 通用约定

- 请求与响应均为 JSON（`application/json; charset=utf-8`）；请求体上限 1 MiB，必须是单个 JSON 文档，空请求体报 `invalid_json`。
- 列出资源时直接返回 JSON 数组；空结果为 `[]`，不是 `null`，也不包装分页对象。
- 时间戳为 UTC RFC 3339；ID 是不透明字符串。
- 删除成功返回 `204`，无响应体。
- 错误体：

```json
{
  "error": "可读错误信息",
  "code": "机器可读错误码",
  "fingerprint": "涉及主机密钥时的当前指纹"
}
```

`code` 与 `fingerprint` 为空时省略。

## REST 路由总表

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/healthz` | 公开健康检查。 |
| GET | `/api/settings` | 读取运行时设置。 |
| PUT | `/api/settings` | 更新运行时设置。 |
| GET | `/api/autostart` | 读取登录自启动注册状态。 |
| PUT | `/api/autostart` | 开启或关闭登录自启动。 |
| GET | `/api/audit` | 审计事件列表，可筛选。 |
| GET / POST | `/api/hosts` | 列出 / 创建主机。 |
| PUT / DELETE | `/api/hosts/{id}` | 更新 / 删除主机。 |
| GET / POST | `/api/credentials` | 列出 / 创建凭据。 |
| PUT / DELETE | `/api/credentials/{id}` | 更新 / 删除凭据。 |
| GET / POST | `/api/profiles` | 列出 / 创建连接身份。 |
| PUT / DELETE | `/api/profiles/{id}` | 更新 / 删除连接身份。 |
| POST | `/api/profiles/{id}/test` | 测试 SSH 认证；可确认主机指纹。 |
| GET / POST | `/api/terminals` | 列出 / 打开终端。 |
| DELETE | `/api/terminals/{id}` | 关闭终端。 |
| GET / POST | `/api/tasks` | 列出 / 提交任务。 |
| GET | `/api/tasks/{id}` | 查询任务。 |
| POST | `/api/tasks/{id}/interrupt` | 向运行中的任务发送 Ctrl-C。 |
| GET | `/api/tasks/{id}/output` | 按字节偏移读取输出。 |
| GET / HEAD | `/` 及任意静态路径 | 内嵌 Web 管理台，SPA 回退到 `index.html`。 |
| 任意 | 未定义的 `/api/...` | 认证后返回 JSON `404 not_found`。 |

## 健康与设置

`GET /healthz`（仅 GET）：

```json
{ "status": "ok", "version": "0.2.0" }
```

其他方法返回 `405 method_not_allowed`。

`GET /api/settings`：

```json
{
  "listen": "127.0.0.1:8080",
  "data_dir": "C:\\Users\\me\\AppData\\Roaming\\agent-ssh-proxy",
  "max_terminals_per_host": 10,
  "version": "0.2.0",
  "mcp_endpoint": "/mcp",
  "idle_timeout_minutes": 10,
  "task_output_limit_mib": 100
}
```

- `listen`、`data_dir`、`version`、`mcp_endpoint` 来自启动参数与固定配置；`idle_timeout_minutes`、`max_terminals_per_host`、`task_output_limit_mib` 持久化在 SQLite 设置表中，数值都是实时值。
- `listen` 与 `data_dir` 只能通过命令行控制；`PUT /api/settings` 不接受这两个字段。
- 各平台数据目录默认值见 [deployment.md](deployment.md)。

`PUT /api/settings`：部分更新运行时设置。

```json
{
  "idle_timeout_minutes": 30,
  "max_terminals_per_host": 4,
  "task_output_limit_mib": 256
}
```

- 只修改请求中出现的字段，缺省字段保持原值；请求中没有任何可修改字段时返回 `400 invalid_settings`。
- 范围：`idle_timeout_minutes` 1–10080、`max_terminals_per_host` 1–100、`task_output_limit_mib` 1–1024。越界或类型错误返回 `400 invalid_settings`。
- 成功返回 `200` 和更新后的设置视图，字段与 `GET /api/settings` 一致。
- 成功变更写审计事件 `settings.updated`，消息包含各字段的旧值与新值。
- `idle_timeout_minutes` 与 `max_terminals_per_host` 立即生效；`task_output_limit_mib` 只对变更后提交的任务生效，变更前已提交的任务保持提交时的上限。
- 该请求与其它配置写操作一样需要 Bearer 令牌，并受同源检查约束；MCP 不提供修改设置的工具。

## 自启动

登录自启动由操作系统注册管理，是唯一事实来源，数据库不保存相关字段。各平台机制与注册位置见 [deployment.md](deployment.md)。

`GET /api/autostart` 返回当前状态：

```json
{
  "supported": true,
  "enabled": true,
  "mechanism": "windows-run-key",
  "command": "<已注册的命令>",
  "current_command": "<当前二进制与参数会注册的命令>",
  "stale": false
}
```

- `supported`：当前环境能否注册自启动。控制器不可用（例如无法定位可执行文件）或平台不受支持时为 `false`，此时 `reason` 给出原因，`enabled` 为 `false`；`GET` 仍返回 `200`。
- `enabled`：是否已存在生效的操作系统注册。
- `mechanism`：注册机制，取值为 `windows-run-key`、`macos-launch-agent`、`linux-systemd-user`、`linux-xdg-autostart` 之一；`supported` 为 `false` 时为空字符串。
- `command`：操作系统中的已注册命令（检测位置与格式见 [deployment.md](deployment.md)）；未注册时为空字符串。
- `current_command`：用当前可执行文件与启动参数渲染出的命令，开启时会写入该值。
- `stale`：仅在 `enabled` 为 `true` 时可能为 `true`，表示已注册命令与 `current_command` 不一致（例如二进制移动或启动参数变化）。重新开启（`PUT {"enabled":true}`）会覆盖旧注册。
- 读取注册失败返回 `500 autostart_failed`。

`PUT /api/autostart`：

```json
{ "enabled": true }
```

- `enabled` 必填（布尔值）；缺失或为 `null` 返回 `400 invalid_autostart`，类型不是布尔值按 JSON 解析失败返回 `400 invalid_json`。
- `true` 时写入当前命令；`false` 时删除注册。成功返回 `200` 与更新后的状态对象，字段同 `GET /api/autostart`。
- 当前环境不支持或控制器不可用：`400 autostart_unsupported`。
- 当前可执行文件位于系统临时目录（例如 `go run` 产生的临时二进制）：`400 autostart_transient_executable`，不写入任何注册。
- 其它读写失败：`500 autostart_failed`。
- 成功变更为 `true` 写审计 `autostart.enabled`，消息包含机制与注册命令；若服务以 `--allow-remote` 启动，追加该参数随注册持久化的警告。成功变更为 `false` 写审计 `autostart.disabled`，消息包含机制。
- 该请求与其它配置写操作一样需要 Bearer 令牌，并通过同源检查与配置写锁；MCP 不提供自启动工具。

## 主机

创建请求：

```json
{
  "name": "应用服务器",
  "address": "192.0.2.10",
  "port": 22,
  "notes": "示例地址"
}
```

- `name`、`address` 必填；`port` 省略或为 0 时使用 22，范围 1–65535。
- 成功返回 `201` 和 Host 对象。
- Host 对象包含 `id`、`name`、`address`、`port`、`notes`、`host_key`、`created_at`。`host_key` 是已固定的服务器主机密钥 SHA256 指纹，未信任时为空字符串。

更新（`PUT`）与创建使用相同字段：

- `name`、`address` 必填；`port` 为 0 或省略时保留原端口，非 0 时校验范围。
- `notes` 以请求为准（可清空）。
- 修改 `address` 或 `port` 时，如果主机仍有活动终端，返回 `409 host_in_use`；名称和备注可随时更新。
- 更新 `address` 不会清除已固定的 `host_key`，连接新地址时若指纹不同会得到 `host_key_changed`，需要重新确认。

删除：

- 主机仍有活动终端时返回 `409 host_in_use`。
- 删除主机同时删除其 Profile；Terminal、Task、输出文件和审计记录保留。
- 成功返回 `204`。

## 凭据

创建密码凭据：

```json
{
  "name": "部署账户密码",
  "type": "password",
  "password": "<密码>"
}
```

创建私钥凭据：

```json
{
  "name": "部署账户私钥",
  "type": "private_key",
  "private_key": "-----BEGIN OPENSSH PRIVATE KEY-----\n...",
  "passphrase": "<可选，私钥解密口令>"
}
```

- `name` 必填；`type` 必须是 `password` 或 `private_key`。
- `password` 类型必须提供非空 `password`；`private_key` 类型必须提供非空 `private_key`。
- 成功返回 `201` 和 Credential 对象；响应只有 `id`、`name`、`type`、`created_at`，永远不包含密码、私钥或口令。

更新（`PUT`）：

- 只更新 `name`/`type` 时省略秘密字段，原秘密保持不变。
- 提交 `password`、`private_key`、`passphrase` 中任意一个即视为修改秘密。
- 修改类型时必须同时提交新秘密，否则 `400 invalid_credential`。
- 替换 `private_key` 时，`passphrase` 属于**新私钥**：省略或传空字符串会清除旧口令；新私钥有口令时必须同时提交。只改名称不会改动原私钥及口令。
- 切换到 `password` 类型会清空私钥和口令；切换到 `private_key` 类型会清空密码。

删除：被 Profile 引用时返回 `409 credential_in_use`；成功返回 `204`。

支持的私钥格式由 SSH 库决定。凭据创建与更新只校验私钥字段非空，不解析内容；私钥在测试连接或打开终端时解析，解析失败返回 `400 invalid_private_key`。

## 连接身份（Profile）

创建请求：

```json
{
  "name": "deploy",
  "host_id": "<主机ID>",
  "username": "deploy",
  "credential_id": "<凭据ID>",
  "init_script": "cd /srv/app"
}
```

- `name`、`host_id`、`username`、`credential_id` 必填；引用的主机或凭据必须存在，否则 `400 invalid_host` / `400 invalid_credential`。
- `init_script` 可选；终端建立成功后，它作为 `purpose="init"` 的系统任务执行。
- 成功返回 `201` 和 Profile 对象；响应包含 `credential_id`，不包含任何秘密。

更新：

- 字段规则同创建。
- 修改 `host_id`、`username` 或 `credential_id` 时，如果该 Profile 仍有活动终端，返回 `409 profile_in_use`；只改名称或初始化脚本可以正常更新。
- 删除：有活动终端时返回 `409 profile_in_use`；成功返回 `204`。

### 连接测试与主机指纹确认

`POST /api/profiles/{id}/test` 建立 SSH 连接并完成认证，但不打开 Shell。请求体可以为空；需要确认指纹时提交：

```json
{ "trust_fingerprint": "SHA256:<精确指纹>" }
```

响应：

```json
{ "ok": true, "fingerprint": "SHA256:<服务器当前指纹>" }
```

主机密钥采用 TOFU（Trust On First Use，首次使用即信任）流程：

1. 首次测试未知主机返回 `409 host_key_untrusted`，错误体带当前 `fingerprint`。
2. 人类核对指纹后，带 `trust_fingerprint` 重试；提交值必须与本次握手观察到的指纹完全一致，否则 `409 host_key_mismatch`。
3. 匹配时固定到 Host 的 `host_key`；审计记录 `host.trusted`。
4. 已固定的主机后来呈现不同密钥时返回 `409 host_key_changed`，错误体带新指纹；不会自动替换。

打开终端不会自动信任主机；未信任或指纹变化都会以 `409` 失败。MCP 没有信任工具，首次信任需通过 REST 或 Web 管理台完成。

## 终端

创建请求：

```json
{
  "profile_id": "<连接身份ID>",
  "title": "应用故障排查"
}
```

- `profile_id` 必填；`title` 省略时使用 Profile 名称。
- 创建是同步的：完成 SSH 握手、PTY 与启动帧后才返回 `201` 和 Terminal 对象；SSH 连接或启动失败返回对应的 `502` 错误，不会留下终端记录。
- 同一主机同时允许的活动终端数由设置 `max_terminals_per_host` 决定（默认 10），超出返回 `409 too_many_terminals`。

Terminal 对象：

```json
{
  "id": "term_...",
  "host_id": "host_...",
  "profile_id": "prof_...",
  "title": "应用故障排查",
  "status": "idle",
  "created_at": "2026-01-02T03:04:05Z",
  "last_activity": "2026-01-02T03:04:05Z"
}
```

状态为 `starting`、`idle`、`running`、`disconnected`、`closed` 之一。`current_task_id` 仅在有当前任务时出现，`last_error` 仅在终端有错误信息时出现。列表返回数据库中的终端，并用内存中的实时状态覆盖仍存活的终端；已关闭的历史终端也会列出。

删除终端：先写入 `exit`，最多等待 3 秒，再强制关闭连接；仅存在于数据库中的已断开终端直接标记为 `closed`。成功返回 `204`。关闭时仍未收到完成标记的当前任务记为 `cancelled`；已经收到 END 的任务保留真实结果。

## 任务

### 列出任务

```text
GET /api/tasks?host_id=<id>&terminal_id=<id>&status=<status>&limit=500
```

- 过滤条件都可省略。
- `limit` 默认 500，必须为正整数；结果按 `created_at DESC, id DESC` 排序。
- 返回 Task 数组。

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
GET /api/audit?limit=100&host_id=<id>
```

- `limit` 默认 100，最大 1000，必须为正整数。
- `host_id` 可选。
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

## 错误码

| HTTP | `code` | 触发场景 |
|---|---|---|
| 400 | `invalid_json` | 请求体缺失、超过 1 MiB、不是单个 JSON 文档。 |
| 400 | `invalid_host` / `invalid_port` | 主机字段缺失、地址为空、端口越界；Profile 引用不存在的主机。 |
| 400 | `invalid_credential` / `invalid_credential_type` | 凭据名称或秘密缺失、类型非法、修改类型未提交新秘密；Profile 引用不存在的凭据。 |
| 400 | `invalid_profile` / `invalid_terminal` / `invalid_task` | Profile 必填字段缺失，或创建终端时引用的 Profile 不存在；`invalid_terminal` 对应 `profile_id` 缺失；`invalid_task` 对应 `terminal_id` 缺失。 |
| 400 | `invalid_command` | 命令缺失或为空白（REST 与 MCP 一致）。 |
| 400 | `invalid_limit` / `invalid_offset` | 分页参数非法。 |
| 400 | `invalid_settings` | 设置字段类型错误或越界，或未提供任何可修改的设置字段。 |
| 400 | `invalid_autostart` | `PUT /api/autostart` 缺少 `enabled` 字段或值为 `null`。 |
| 400 | `autostart_unsupported` | 当前环境或进程不支持登录自启动。 |
| 400 | `autostart_transient_executable` | 当前可执行文件位于系统临时目录（如 `go run`），拒绝注册。 |
| 400 | `invalid_private_key` | 私钥无法解析（发生在测试连接或打开终端时）。 |
| 400 | `missing_credential_secret` | 凭据没有可用的密码或私钥。 |
| 401 | `unauthorized` | 缺少或错误的 Bearer 令牌。 |
| 403 | `origin_forbidden` | 跨源、`null` 或非法 Origin。 |
| 404 | `not_found` | 资源或 API 路径不存在。 |
| 405 | `method_not_allowed` | `/healthz` 或静态资源使用了不支持的方法。 |
| 409 | `host_in_use` | 主机仍有活动终端（删除，或修改地址/端口）。 |
| 409 | `profile_in_use` | Profile 仍有活动终端（删除，或修改主机/用户名/凭据）。 |
| 409 | `credential_in_use` | 凭据仍被 Profile 引用。 |
| 409 | `too_many_terminals` | 主机活动终端达到设置的活动终端上限（默认 10 个）。 |
| 409 | `terminal_busy` | 终端已有运行中的任务。 |
| 409 | `terminal_not_ready` | 终端状态不允许接受任务。 |
| 409 | `terminal_not_connected` | 终端已不在线，或命令无法写入。 |
| 409 | `task_not_running` / `interrupt_failed` | 中断目标不是当前任务 / Ctrl-C 写入失败。 |
| 409 | `request_conflict` | 同一 `request_id` 使用了不同负载。 |
| 409 | `host_key_untrusted` | 主机尚未固定指纹，错误体带 `fingerprint`。 |
| 409 | `host_key_changed` | 已固定指纹与服务器当前密钥不一致。 |
| 409 | `host_key_mismatch` | 提交的 `trust_fingerprint` 与本次握手不一致。 |
| 409 | `host_not_found` / `profile_not_found` | 终端连接期间配置被删除。 |
| 500 | `internal_error` | 未归类的内部错误。 |
| 500 | `secret_seal_failed` / `secret_decrypt_failed` / `secret_invalid` | 凭据加解密或存储负载异常。 |
| 500 | `output_file_failed` | 无法创建任务输出文件。 |
| 500 | `autostart_failed` | 读取或修改操作系统自启动注册失败。 |
| 502 | `connection_failed` | TCP 连接失败或超时。 |
| 502 | `ssh_handshake_failed` | SSH 握手失败。 |
| 502 | `ssh_session_failed` / `pty_failed` / `shell_failed` | 打开 session、PTY 或 Shell 失败。 |
| 502 | `shell_unsupported` | 启动帧超时或 Shell 身份不可用。 |
| 503 | `shutting_down` | 服务正在关闭，拒绝新建终端。 |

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

错误码与 REST 一致（见上表）。调用方应先检查 `isError`，再解析文本。
