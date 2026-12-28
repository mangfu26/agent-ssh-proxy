# 配置类接口：健康与设置、自启动、主机、凭据

> 本文档是 [api.md](api.md) 的子文档，覆盖 `/healthz`、设置、自启动、主机与凭据的请求/响应契约。认证、通用约定与错误码见 [api.md](api.md)。示例中的 `<版本>` 指 `core.Version` 的当前值。

## 健康与设置

`GET /healthz`（仅 GET）：

```json
{ "status": "ok", "version": "<版本>" }
```

其他方法返回 `405 method_not_allowed`。

`GET /api/settings`：

```json
{
  "listen": "127.0.0.1:8080",
  "data_dir": "C:\\Users\\me\\AppData\\Roaming\\agent-ssh-proxy",
  "max_terminals_per_host": 10,
  "version": "<版本>",
  "mcp_endpoint": "/mcp",
  "idle_timeout_minutes": 10,
  "task_output_limit_mib": 100
}
```

- `listen`、`data_dir`、`version`、`mcp_endpoint` 来自启动参数与固定配置；`idle_timeout_minutes`、`max_terminals_per_host`、`task_output_limit_mib` 持久化在 SQLite 设置表中，数值都是实时值。
- `listen` 与 `data_dir` 只能通过命令行控制；`PUT /api/settings` 不接受这两个字段。
- 各平台数据目录默认值见 [deployment.md](deployment.md)「启动参数」。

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

登录自启动由操作系统注册管理，是唯一事实来源，数据库不保存相关字段。各平台机制与注册位置见 [deployment-runtime.md](deployment-runtime.md)「自启动」。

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
- `command`：操作系统中的已注册命令（检测位置与格式见 [deployment-runtime.md](deployment-runtime.md)「自启动」）；未注册时为空字符串。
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
