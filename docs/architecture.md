# 架构与模块边界

> 本文档覆盖服务分层、模块职责、实体模型，以及终端、任务、审批和身份边界。阅读时机：理解整体设计、改动数据模型或跨模块行为前。线协议细节见 [protocol.md](protocol.md)，接口契约见 [api.md](api.md)。

## 定位与总览

Agent SSH Proxy 是一个单二进制服务：同一进程内提供 REST API、SSE 事件流、内嵌的中文 Web 管理台和 MCP（Model Context Protocol，模型上下文协议）端点，并直接使用 Go SSH 库连接远端 Linux 主机。HTTP 与 MCP 共用同一套终端与任务内核。

```text
浏览器（Vue 管理台） ── REST / SSE / 静态资源 ─┐
Agent（MCP 客户端） ── /mcp ───────────────────┴─ internal/httpapi ─┬─ internal/sshx ── SSH ── 远端 PTY / 持续 Shell
                                                                    ├─ internal/store ── SQLite
                                                                    ├─ internal/events ── 进程内事件中心
                                                                    ├─ internal/secret ── 主密钥加密
                                                                    └─ internal/autostart ── 操作系统登录自启动注册
```

MCP 端点挂在 HTTP 层之下，复用同一套 Bearer 令牌与同源检查；MCP 工具直接调用 `sshx.Manager` 和 `store.Store`，不经过 REST 路由。REST 写操作、SSH 状态变化与审计写入都会向事件中心发布事件，浏览器通过 `GET /api/events`（SSE）接收增量通知；完整状态仍从 REST 读取。

## 分层与模块

| 模块 | 职责 |
|---|---|
| `cmd/agent-ssh-proxy` | 程序装配：解析启动参数、加载或创建访问令牌与主密钥、打开数据库、恢复上次运行状态、构造 `sshx.Manager`、自启动控制器与 `httpapi.Server`、注册 MCP 处理器、监听端口并处理退出信号。 |
| `internal/core` | 领域类型与常量：`Host`、`Credential`、`Profile`、`Terminal`、`Task`、`AuditEntry`、`Settings`、`OutputChunk`，终端/任务状态常量，`APIError` 与错误构造函数，版本号与时间格式。该包不进行 I/O。 |
| `internal/httpapi` | REST 路由、`GET /api/events` SSE 事件流、Bearer 鉴权、同源检查、JSON 编解码与错误渲染、嵌入前端静态资源、配置写锁包装。 |
| `internal/autostart` | 当前用户登录自启动的检查、开启与关闭：按平台读写操作系统注册（Windows Run 键、macOS LaunchAgent、Linux systemd 用户单元或 XDG autostart 桌面项），渲染注册命令并检测 `stale`。不读写数据库，操作系统注册是唯一事实来源。 |
| `internal/mcpserver` | 基于官方 Go SDK 的 MCP Streamable HTTP 处理器，注册 9 个工具，调用 `store` 与 `sshx.Manager`。 |
| `internal/sshx` | SSH 连接与鉴权、主机指纹回调、持续 Shell 会话、帧解析、任务执行与状态机、输出文件写入与读取、空闲回收、配置锁；在状态收敛点广播终端、任务与输出事件。 |
| `internal/events` | 进程内事件中心：单调递增序号、最近事件环形缓冲、非阻塞广播与有界订阅队列、慢订阅者 lagged 标记、`Close` 唤醒订阅者。不进行 I/O，不依赖其他内部包。 |
| `internal/store` | SQLite 持久化（`modernc.org/sqlite`，纯 Go）、表结构与索引、CRUD、任务幂等、重启恢复；审计写入成功后广播 `audit.created`。 |
| `internal/secret` | AES-256-GCM 凭据加解密封装 `Box`。 |
| `internal/web` | 通过 `go:embed` 把 `web` 的构建产物嵌入二进制，并提供以 `index.html` 为根的 `fs.FS`。 |
| `web` | Vue 3 + TypeScript + Vite 源码（REST 客户端与 SSE 实时订阅），构建输出到 `internal/web/dist`。 |

依赖方向自上而下：`httpapi` 与 `mcpserver` 依赖 `sshx`、`store`、`core`；`httpapi` 另依赖 `autostart` 与 `events`；`sshx` 依赖 `store`、`secret`、`core`、`events`；`store` 依赖 `core`、`events`；`events`、`autostart` 与 `core` 是叶子包，不依赖其他内部包（`autostart` 只额外使用标准库与 Windows 注册表所需的 `golang.org/x/sys/windows/registry`）。

启动装配顺序见 `cmd/agent-ssh-proxy/main.go`：校验监听地址 → 构造自启动控制器（可执行文件绝对路径 + 显式传入的启动参数）→ 创建数据目录 → 加载令牌与主密钥 → 打开数据库并迁移 → 恢复上次终端/任务状态 → 创建事件中心并装配到 Store、Manager 与 HTTP Server → 监听并打印管理链接。自启动控制器构造失败时只记录警告并降级为“不支持自启动”，不阻止服务启动。优雅关闭时先关闭事件中心（唤醒并结束所有 SSE 连接），再关闭 HTTP 服务器与终端管理器。

## 事件中心与实时推送

- `internal/events` 的 `Hub` 为每条事件分配进程内单调递增的 `seq`（从 1 开始，重启归零），写入最近 1024 条的环形缓冲，并做 JSON 编码。`Publish` 只做编码、入环和非阻塞投递，绝不在发布方等待订阅者。
- 每个订阅者有独立的有界队列与唤醒信号；队列溢出时丢弃排队事件、记录 `lagged` 与溢出事件序号，由 SSE 处理器先发送 `resync` 事件（`id` 为溢出事件序号，其后事件 `id` 都更大）再继续推送。`Hub.Close` 幂等地关闭 `done` 并唤醒所有订阅者；关闭后的发布被丢弃。
- 事件源与触发点：
  - `internal/httpapi`：主机、凭据、Profile 的创建/更新/删除，设置更新与自启动开关在写库成功后广播对应资源事件（`host.deleted` 等删除事件 payload 为 `{"id"}`）；`Manager.TestProfile` 固定主机指纹后广播 `host.updated`。
  - `internal/sshx`：在状态收敛点广播——`CreateTerminal` 广播 `terminal.created`；`StartTask` 广播 `task.created`（`queued`）与切换 `running` 的 `task.updated`、`terminal.updated`；策略拒绝/挂起/失败后广播 `task.updated`；`finishCurrent` 广播任务终态 `task.updated` 与回到 `idle` 的 `terminal.updated`；`onSessionEnd` 广播 `disconnected` 的 `terminal.updated` 或关闭的 `terminal.deleted`；`CloseTerminal` 对数据库终端的关闭广播 `terminal.deleted`。
  - 输出泵：`taskExec.WriteOutput` 在正常写文件后把已写字节追加到内存批次；约每 75 毫秒或累积满 32 KiB 时发布 `task.output`（按 UTF-8 rune 边界裁剪，未完整 rune 留到下次），任务结束时 flush 剩余字节；达到输出上限后不再有字节写入，因此不会产生虚假增量。合并只影响事件，不改变输出文件字节、顺序、上限与截断。
  - 审计：`store.AddAudit` 成功写入并回填 ID/时间后广播 `audit.created`，覆盖 `httpapi` 与 `sshx` 的全部审计来源且每条只发一次；写入失败仍返回原错误且不广播。
- 事件类型清单、payload 形状与 SSE 帧/续传契约见 [api-events-mcp.md](api-events-mcp.md)。

管理台（`web/`）的数据流：

- 页面进入、筛选变化与手动刷新通过 REST 拉取快照；写操作仍走 REST，成功后由服务端事件回推。
- 历史列表使用只读游标分页（`limit` + `before` / `before_id`）：首屏页大小为任务 50 条、审计 50/100/200 条（默认 100）、终端 open 最多 500 条与 closed 100 条、本终端任务 50 条、概览近期任务 7 条；返回条数达到页大小即可能还有更旧记录。存在更旧记录时由卡片/面板底部的显式「加载更多」按钮请求更旧页并追加去重排序，不使用无限滚动；首屏、筛选变化、手动刷新与 `resync` 重置到第一页，主动加载更多不截断已有结果。
- 概览只并行读取 `listHosts`、open 终端（`scope=open&limit=500`）、近期任务（`limit=7`）、`listCredentials` 与 `GET /api/tasks/summary`；统计卡使用 `active`、`awaiting_approval`、`abnormal_24h`，活跃终端按 open 终端中 `starting`/`idle`/`running` 计数。任务事件到达时只保留最新 7 条并合并式刷新 `taskSummary`（in-flight 请求去重，不轮询），终端事件只维护 open 集合。
- 任务页首屏并行读取任务第一页（`limit=50`）、主机、open/closed 终端（500/100）与 `GET /api/tasks/summary`；工具栏「进行中」计数胶囊使用 summary 的全局 `active`，summary 未加载或请求失败时回退按已加载任务本地统计；任务 SSE 事件到达时合并式刷新 summary（in-flight 请求去重，不轮询）。
- 终端页按 scope 分开加载 open 与 closed（只有勾选「显示已关闭」才请求 closed 首页），单终端定位 `/terminals?select=<id>` 找不到时调用 `GET /api/terminals/{id}` 并按需合并选中，不回退拉取全量；任务页的终端名称查询同样以 open 500 与 closed 100 合并。任务页与审计页的文本搜索、凭据页的类型筛选只过滤已加载记录（凭据一次读取全部，无分页）；任务页的状态/主机/终端筛选与审计页的主机筛选作为服务端参数参与分页查询，入口均为表头列筛选控件（`ColumnFilter`；任务页筛选聚焦列头，顶部工具条只留跨列搜索与操作组）。
- 登录后只建立一条 `GET /api/events` 连接（`fetch` + `ReadableStream`，Bearer 令牌与 `Last-Event-ID` 放在请求头，不使用 `EventSource`）；各页面按事件类型把 payload 合并进本地列表与详情状态，删除事件按 `id` 移除或改为 `closed`。SSE 合并受本地内存上限约束（任务列表与单终端任务 500 条、审计 1000 条）；达到上限丢弃已加载旧记录时把 `hasMore` 置回 true，未加载的旧已关闭终端不加入分页集合。
- 连接断开按指数退避自动重连；服务端补发缓冲事件或发 `resync`。前端收到 `resync`（或重连成功但没有事件游标可续传）时重新拉取当前页面相关的 REST 快照，再继续应用后续事件；事件与加载并发时以重新拉取收敛。
- 任务输出由 `task.output` 按字节偏移增量追加；本地游标与事件 `offset` 不连续（缺口/重叠）或收到 `resync`、任务终态时，用 REST 从本地游标补读。`OutputViewer` 保留最近 600K 字符的显示窗口，下载与分页仍走 REST，分页预算耗尽时用自续读队列完成剩余读取。
- 连接状态（连接中、已连接、重连中、离线）驱动顶栏的状态胶囊与重连提示；`/healthz` 只在启动和每次重连成功时调用以刷新版本信息。

界面视觉与响应式约定见 [development.md](development.md) 的「前端设计系统（Calm UI）」：设计令牌与全局原语集中在 `web/src/styles/base.css`（唯一页面级滚动容器为 `.app-content`），`web/src/lib/theme.ts` 管理暗/亮主题与动效偏好；页面不设页面级标题、名称只由顶栏面包屑显示。顶栏与各页工具条通过 `web/src/lib/fit.ts` 的 `useFitLadder` 按实测宽度输出 `data-level` 逐级降级，页面布局使用容器查询；数据表所有列保持可见、只在表格容器内横向滚动，筛选使用表头 `ColumnFilter`；加载态使用带 `aria-busy` 的同形骨架，空态为紧凑行内布局。

## 实体模型

| 实体 | 主要字段 | 约束与说明 |
|---|---|---|
| **Host** | `id`、`name`、`address`、`port`、`notes`、`host_key`、`created_at` | `host_key` 是已确认的服务器主机密钥 SHA256 指纹；删除主机时在同一事务内删除其 Profile，拒绝删除仍有活动终端的主机。 |
| **Credential** | `id`、`name`、`type`、`created_at`，以及数据库中的加密 `secret` | `type` 为 `password` 或 `private_key`；明文负载为 `{password, private_key, passphrase}`，加密后存储，任何 API/MCP 响应都不包含秘密。 |
| **Profile** | `id`、`name`、`host_id`、`username`、`credential_id`、`init_script`、`created_at` | 连接身份 = 主机 + 远端用户名 + 凭据引用；`init_script` 在终端建立后作为系统任务执行。 |
| **Terminal** | `id`、`host_id`、`profile_id`、`title`、`status`、`created_at`、`last_activity`、`current_task_id`、`last_error` | 对应一条持续存在的 SSH Shell；数据库记录会被内存中的实时状态覆盖（`ListTerminals`/`GetTerminal`）。 |
| **Task** | `id`、`terminal_id`、`host_id`、`command`、`purpose`、`actor_id`、`agent_id`、`status`、`exit_code`、`created_at`、`started_at`、`finished_at`、`error`、`output_truncated` | 一次异步命令；`request_id`、`payload_hash`、`output_path` 仅在内部使用（JSON 中隐藏）。 |
| **AuditEntry** | `id`、`type`、`actor_id`、`host_id`、`terminal_id`、`task_id`、`message`、`created_at` | 配置、连接、任务生命周期等事件；只追加，不记录凭据正文。 |
| **Settings** | `idle_timeout_minutes`、`max_terminals_per_host`、`task_output_limit_mib` | 单行运行时设置，默认 10、10、100；通过 `PUT /api/settings` 修改，契约见 [api.md](api.md)。 |

关系：Host 1—N Profile；Credential 1—N Profile；Host 和 Profile 各自 1—N Terminal；Terminal 1—N Task；AuditEntry 通过可空外键引用 host/terminal/task。

标识符由前缀加随机十六进制组成（如 `host_…`、`term_…`、`task_…`），调用方应视作不透明字符串。所有时间戳为 UTC 的 RFC 3339 字符串。

删除语义：

- 凭据被 Profile 引用时拒绝删除（`credential_in_use`）。
- Profile 有活动终端时拒绝删除（`profile_in_use`）。
- Host 有活动终端时拒绝删除（`host_in_use`）；删除 Host 会删除其 Profile，但保留 Terminal、Task、输出文件与审计历史。
- 历史终端可以处于 `disconnected` 或 `closed`；它们不再计入活动连接数。

## 终端语义概览

- 每个 Terminal 独立建立一条 SSH 连接，申请 **远端** PTY（pseudo-terminal，伪终端），启动一条持续存在的远端 Shell。本机不需要 PTY，也不依赖系统 OpenSSH。
- 同一终端内顺序执行任务，工作目录、导出的环境变量和 Shell 函数在任务之间保留；不同终端之间互不共享 Shell 状态。
- 每主机同时允许的活动终端数默认 10，可在设置中调整；计数以 Manager 内存中的活动终端为准。
- 终端状态：`starting`（连接与启动握手）、`idle`（可接受任务）、`running`（有任务）、`disconnected`（连接丢失）、`closed`（已关闭）。
- 断线或服务重启不会恢复原 Shell：重启时残留终端被标记为 `disconnected`，未完成任务被标记为 `unknown`。
- 心跳每 30 秒发送一次 `keepalive@openssh.com`；空闲回收器每 20 秒扫描一次，关闭空闲超过空闲阈值的终端（默认 10 分钟，可在设置中调整）。终端活动时间由控制操作（创建终端、提交任务、中断任务）与任务完成刷新，心跳与远端输出都不计入。
- 终端创建是同步的：只有完成 SSH 握手、PTY 和启动帧确认后才会持久化并返回；连接失败不会留下终端记录。

完整帧格式、启动握手和任务完成判定见 [protocol.md](protocol.md)。

## 任务语义概览

- 提交任务立即返回，不等待命令结束；调用方轮询任务状态并增量读取输出。
- 同一终端同时只允许一个任务，忙时返回 `terminal_busy`；不同终端可以并行。
- 任务完成依赖远端 Shell 打印的结束标记与退出码，而不是 HTTP 超时或提示符。无法确认完成的任务记为 `unknown`，不得当作成功。
- `request_id` 提供幂等：相同 `request_id` 且请求负载哈希一致时返回原任务（HTTP 200），负载不同则 `request_conflict`。
- 输出写入数据目录下的单任务文件，单任务上限默认 100 MiB，可在设置中调整；达到上限后继续排空远端输出但丢弃后续字节，并置 `output_truncated`。
- 中断任务只向远端 PTY 写入 Ctrl-C（`0x03`），不伪造 `cancelled`；真实结果由 Shell 的结束标记决定。

任务状态、输出游标和 unknown 判定见 [protocol.md](protocol.md)；HTTP 形状见 [api.md](api.md)。

## 执行策略与审批扩展点

所有任务在写入远端 Shell 之前经过统一的 `Policy` 接口：

```go
Evaluate(ctx, PolicyRequest) (PolicyDecision, reason string, err error)
```

`PolicyRequest` 包含 `TerminalID`、`HostID`、`Command`、`Purpose`、`ActorID`、`AgentID`。三种决策：

| 决策 | 当前行为 |
|---|---|
| `Allow` | 进入执行阶段。默认策略 `AllowAllPolicy` 对所有命令返回 `Allow`。 |
| `Deny` | 任务记为 `rejected`，记录原因并写审计事件，不发送到远端。 |
| `Pending` | 任务记为 `awaiting_approval` 并写审计事件。当前版本没有审批、恢复执行或过期接口，任务不会自动继续。 |

任务状态常量中还定义了 `evaluating` 与 `expired`，当前实现不会把它们写入数据库：策略求值是同步的，也没有审批过期流程。接入自定义策略时，应保持决策结果与任务状态、审计记录一致。

## 身份与部署边界

- 认证是**单一管理员令牌**模型：所有 REST 与 MCP 请求共用一个 Bearer 令牌，令牌持有者拥有全部权限。
- `actor_id`、`agent_id` 是任务与审计中的来源标记，不是经过认证的多用户身份；服务不会据此做授权。
- 当前没有 RBAC（Role-Based Access Control，基于角色的访问控制）、用户账户、配额或按资源授权。
- 默认只监听回环地址；监听非回环地址必须显式传入 `--allow-remote`。服务本身不终止 TLS。
- 登录自启动是**当前用户级**边界：注册写入当前用户的登录配置，登录时以同一用户权限启动，不提升权限、不是系统服务；注册内容不含访问令牌或主密钥。
- 对外暴露时应使用 HTTPS 反向代理或 SSH 隧道，并保护数据目录与主密钥。详见 [security.md](security.md) 与 [deployment-remote.md](deployment-remote.md)。

## 数据与持久化

- SQLite 保存主机、凭据密文、Profile、终端、任务、审计索引和运行时设置（单行 `settings` 表）；连接数固定为 1，启用 WAL（Write-Ahead Logging，预写式日志）。
- 运行时设置包含空闲超时、每主机活动终端上限和单任务输出上限，默认分别为 10 分钟、10 个和 100 MiB。空闲超时与终端上限修改后立即生效；单任务输出上限对修改后提交的任务生效，已提交的任务保持提交时的上限。
- 登录自启动不保存在数据库中：操作系统注册就是唯一事实来源，`GET /api/autostart` 每次直接读取操作系统状态；备份/迁移数据目录不包含自启动注册。
- 数据目录默认是系统标准配置目录下的 `agent-ssh-proxy`（Go `os.UserConfigDir`），以 `0700` 创建，可用 `--data-dir` 覆盖；分平台路径见 [deployment.md](deployment.md)。
- 凭据秘密使用 AES-256-GCM 加密后存入数据库；主密钥位于数据目录的 `master.key`。
- 任务原始输出位于数据目录的 `output/<task-id>.log`，任务行在创建时即记录该路径，`rejected`、`awaiting_approval` 和失败的任务同样如此；输出文件只在策略允许执行时创建，未执行的任务没有输出文件。
- 任务、终端、输出与审计历史没有自动清理或全局配额；游标分页（`limit` + `before` / `before_id`）只限制单次读取范围，不删除或归档历史记录；删除配置不会删除历史任务、输出和审计。

数据目录、备份与迁移要求见 [deployment-runtime.md](deployment-runtime.md)。

## 当前版本的能力边界

- 只支持 POSIX 风格的 `sh`、`bash`、`zsh` 远端 Shell；不支持 Windows 远端 Shell。
- 不读取 `~/.ssh/config`，不使用系统 SSH Agent，不提供跳板机/ProxyJump 配置。
- 不提供全屏交互程序的人类接管；密码只用于 SSH 登录，不提供交互式 `sudo` 密码输入流程。
- 不支持一次请求在多个主机或多终端上编排；并发由调用方创建多个终端实现。
- 设计细节以代码为准；若文档与代码冲突，按 [AGENTS.md](../AGENTS.md) 的规则上报，不静默取舍。
