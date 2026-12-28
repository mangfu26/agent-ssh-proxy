# 连接身份与终端接口

> 本文档是 [api.md](api.md) 的子文档，覆盖连接身份（Profile）、连接测试与主机指纹确认、终端的请求/响应契约。认证、通用约定、错误码与任务接口见 [api.md](api.md) 与其索引；任务与输出语义见 [protocol.md](protocol.md)。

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

### 列出终端（游标分页）

```text
GET /api/terminals?scope=all&limit=100&before=<终端ID>
```

- `scope` 可选，取值为 `all`（默认，不过滤）、`open`（`status` 不为 `closed`）、`closed`（`status` 为 `closed`）；其它值返回 `400 invalid_scope`。
- `limit` 默认 100，必须为正整数（非法返回 `400 invalid_limit`），上限 500，超过按 500 截断。
- 结果按 `created_at DESC, id DESC` 排序（最新在前），直接返回 Terminal 数组。
- `before` 可选，值为上一页最后一条终端的 `id`；服务端校验该终端存在，不存在返回 `400 invalid_cursor`。返回排序上严格位于该终端之后（更旧）的终端，并继续应用 `scope`；游标终端本身无需匹配 `scope`。

### 查询单个终端

`GET /api/terminals/{id}` 返回 Terminal 对象（与列表一致，叠加内存中的实时状态）；终端不存在返回 `404 not_found`。

删除终端：先写入 `exit`，最多等待 3 秒，再强制关闭连接；仅存在于数据库中的已断开终端直接标记为 `closed`。成功返回 `204`。关闭时仍未收到完成标记的当前任务记为 `cancelled`；已经收到 END 的任务保留真实结果。
