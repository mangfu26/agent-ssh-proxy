# HTTP 与 MCP 接口契约

> 本文档覆盖认证与同源、通用约定、REST 路由总表与错误码，以及各 API 子文档的索引。阅读时机：改动接口、新增 MCP 工具、编写客户端或对接 Agent 前。任务/输出语义见 [protocol.md](protocol.md)。

服务默认地址 `http://127.0.0.1:8080`；版本号来自 `internal/core/types.go` 的 `core.Version`（由 `/healthz`、`/api/settings` 与 `--version` 报告）。除 `/healthz` 和 Web 静态资源外，`/api/...` 与 `/mcp` 都需要认证。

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
| GET | `/api/events` | SSE（Server-Sent Events，服务器发送事件）实时事件流。 |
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
| GET / POST | `/api/terminals` | 按页列出 / 打开终端，支持 `scope`、`limit`、`before`。 |
| GET | `/api/terminals/{id}` | 查询单个终端（含实时状态）。 |
| DELETE | `/api/terminals/{id}` | 关闭终端。 |
| GET / POST | `/api/tasks` | 按页列出 / 提交任务，列表支持 `limit`、`before` 与筛选。 |
| GET | `/api/tasks/summary` | 任务轻量统计（活跃、待审批、24 小时内异常数）。 |
| GET | `/api/tasks/{id}` | 查询任务。 |
| POST | `/api/tasks/{id}/interrupt` | 向运行中的任务发送 Ctrl-C。 |
| GET | `/api/tasks/{id}/output` | 按字节偏移读取输出。 |
| GET / HEAD | `/` 及任意静态路径 | 内嵌 Web 管理台，SPA 回退到 `index.html`。 |
| 任意 | 未定义的 `/api/...` | 认证后返回 JSON `404 not_found`。 |

## 子文档索引

| 文档 | 覆盖内容 |
|---|---|
| [api-config-hosts.md](api-config-hosts.md) | 健康与设置、自启动、主机、凭据。 |
| [api-profiles-terminals.md](api-profiles-terminals.md) | 连接身份（含连接测试与主机指纹确认）、终端（含列表分页与单终端查询）。 |
| [api-tasks-audit.md](api-tasks-audit.md) | 任务（列表/统计/提交/查询/中断/输出）、审计。 |
| [api-events-mcp.md](api-events-mcp.md) | 实时事件流（SSE，含鉴权/帧/payload/续传）、MCP（传输/工具/错误）。 |

## 错误码

| HTTP | `code` | 触发场景 |
|---|---|---|
| 400 | `invalid_json` | 请求体缺失、超过 1 MiB、不是单个 JSON 文档。 |
| 400 | `invalid_host` / `invalid_port` | 主机字段缺失、地址为空、端口越界；Profile 引用不存在的主机。 |
| 400 | `invalid_credential` / `invalid_credential_type` | 凭据名称或秘密缺失、类型非法、修改类型未提交新秘密；Profile 引用不存在的凭据。 |
| 400 | `invalid_profile` / `invalid_terminal` / `invalid_task` | Profile 必填字段缺失，或创建终端时引用的 Profile 不存在；`invalid_terminal` 对应 `profile_id` 缺失；`invalid_task` 对应 `terminal_id` 缺失。 |
| 400 | `invalid_command` | 命令缺失或为空白（REST 与 MCP 一致）。 |
| 400 | `invalid_limit` / `invalid_offset` | 分页参数非法（`limit` 不是正整数或偏移为负）。 |
| 400 | `invalid_cursor` | 游标非法：`GET /api/tasks?before=` 或 `GET /api/terminals?before=` 指向不存在的资源，或 `GET /api/audit?before_id=` 不是正整数。 |
| 400 | `invalid_scope` | `GET /api/terminals` 的 `scope` 不是 `all`、`open` 或 `closed`。 |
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
