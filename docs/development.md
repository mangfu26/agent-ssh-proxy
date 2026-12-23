# 开发指南

> 本文档覆盖目录结构、本地开发、测试与冒烟脚本、代码约定，以及“代码改动 → 应同步哪个文档”的映射。阅读时机：动手改代码、补测试、跑本地验证前。文档同步的强制规则以 [AGENTS.md](../AGENTS.md) 为准。

## 目录结构

```text
cmd/agent-ssh-proxy/     可执行程序入口与启动装配；main_test.go
internal/autostart/      当前用户登录自启动注册（Windows Run 键、macOS LaunchAgent、Linux systemd 用户单元 / XDG autostart）
internal/core/           领域类型、状态常量、APIError、版本与时间格式
internal/events/         进程内事件中心：单调序号、环形缓冲、非阻塞订阅与 lagged/resync
internal/httpapi/        REST 路由、SSE 事件流、鉴权、同源检查、JSON、静态资源、审计
internal/mcpserver/      MCP Streamable HTTP 服务与 9 个工具
internal/secret/         AES-256-GCM 凭据加解密
internal/sshx/           SSH 拨号、帧协议、终端、任务管理器、输出读取、终端/任务/输出事件
internal/store/          SQLite 表结构、查询、幂等与重启恢复、审计事件发布
internal/web/            go:embed 的前端构建产物访问层
web/                     Vue 3 + TypeScript + Vite 管理台源码
  src/api/               HTTP 客户端、端点封装、类型、SSE 实时事件流客户端
  src/lib/               登录态、SSE 订阅组合式函数、健康监测、主题与动效偏好、格式化与状态映射
  src/views/             概览、主机、凭据、终端、任务、审计、设置页面
  src/components/        外壳（顶栏、侧栏、模态、Toast）与对话框、输出查看等组件
  src/styles/            base.css：Calm UI 设计令牌与全局原语
scripts/                 构建脚本与两个冒烟脚本（smoke.mjs、ssh-smoke.mjs）
tests/ssh/               真实 SSH 端到端测试用 OpenSSH 容器 fixture
docs/                    本套设计与契约文档
.github/workflows/       三平台检查（前端构建、测试、vet）与 tag 驱动的 Release 发版流水线
.opencode/、opencode.json  OpenCode Agent 配置：lead/executor 角色定义与模型设置，不含敏感信息
```

技术栈：Go 1.27.1、标准库 `net/http`、`golang.org/x/crypto/ssh`、`golang.org/x/sys`（Windows 注册表）、`modernc.org/sqlite`（纯 Go）、`modelcontextprotocol/go-sdk`；前端 Vue 3.5、TypeScript 5.8（`strict`）、Vite 6、lucide 图标。前端不使用第三方 CDN，也不把测试框架打进产品依赖。

## 本地开发

### 后端

```bash
go run ./cmd/agent-ssh-proxy --data-dir ./data
```

默认监听 `127.0.0.1:8080`。启动日志会打印带 `#token=` 的管理链接；首次启动会在数据目录生成 `api_token` 与 `master.key`。之后可用 `go run ./cmd/agent-ssh-proxy --data-dir ./data --print-token` 只读查看已有令牌；`--version` 打印版本，`--help` 查看中文帮助（所有参数以双横线展示）。

### 前端

另开一个终端：

```bash
cd web
npm ci
npm run dev
```

- Vite 开发服务器默认从 5173 端口启动（`strictPort: false`，端口占用时会自动换）。
- 代理 `/api`、`/mcp`、`/healthz` 到 `http://127.0.0.1:8080`，并在代理请求上把 `Origin`/`Referer` 改写为后端地址，避免开发跨源被拒绝。
- `/api` 代理流式转发响应，包括 `GET /api/events` 的 SSE 事件帧；开发代理不做响应缓冲或压缩，无需为 SSE 额外配置。
- 后端必须运行在 8080；如修改后端端口，需要同步修改 `web/vite.config.ts` 的 `backend`。
- 打开 Vite 地址后，用后端启动日志中的令牌登录。

生产构建：

```bash
cd web
npm run build
```

产物写入 `internal/web/dist`，Go 构建时通过 `go:embed all:dist` 嵌入。只做类型检查可用 `npm run typecheck`。

完整二进制构建使用 `scripts/build.ps1` / `scripts/build.sh`，参数（含 `--all`、`--skip-frontend`、`--version`）见 [deployment.md](deployment.md)；`-Version` / `--version` 会用 ldflags 注入版本号，默认使用 `core.Version`。

## 测试与冒烟脚本

### Go 测试

```bash
go test ./... -count=1
go vet ./...
```

覆盖范围：

| 位置 | 重点 |
|---|---|
| `internal/sshx/frames_test.go` | 帧解析跨块、CRLF、前缀噪声、畸形 END、哨兵（含哨兵与标记间噪声的剥离）、无换行有界输出、Shell 引号。 |
| `internal/sshx/terminal_test.go` | 进程内 SSH 服务器上的 Shell 状态保持、退出码、并发拒绝、幂等、断线 unknown、终端数量上限、指纹信任、stdin 不吞协议、多行命令、取消、配置锁、启动身份、IPv6、截断、UTF-8 边界、拒绝任务的独立输出路径、`ApplySettings` 运行时上限生效。 |
| `internal/sshx/events_test.go` | 终端/任务/输出/审计事件：终端创建与 `running`/`idle`/`disconnected`/删除、任务 `queued`/`running`/`succeeded`/`failed`/`rejected` 与幂等重放不重复广播、主机指纹确认的 `host.updated`、输出事件偏移连续且与输出文件逐字节一致、超 32 KiB 切片、UTF-8 边界暂存、批次周期刷新、达到输出上限不发虚假增量并带 `output_truncated`。 |
| `internal/sshx/sshtest_test.go` | 进程内最小 SSH 服务器：接受密码、分配 PTY、运行真实 POSIX Shell；`stallSetup` 模拟不响应的服务器。 |
| `internal/store/store_test.go` | 条件状态更新、删除守卫、历史保留、终端插入竞态、settings 默认行/更新往返/迁移幂等。 |
| `internal/store/events_test.go` | `AddAudit` 成功后发布 `audit.created`（payload 与 AuditEntry 一致）；写入失败保持原错误且不发布事件。 |
| `internal/store/pagination_test.go` | 任务游标分页与 `limit`、`SummarizeTasks` 任务统计、审计 `before_id` 过滤、终端 `scope` 与游标分页。 |
| `internal/events/events_test.go` | 序号从 1 单调递增与 `Data` 编码、环形缓冲续传窗口（含 `oldest-1` 边界、淘汰与超前游标 resync）、订阅期间并发发布不丢不重、慢订阅者标记 lagged 且不阻塞发布、并发订阅/退订/重复关闭、`Close` 唤醒订阅者与幂等、关闭后发布丢弃。 |
| `internal/httpapi/server_test.go` | 公开健康检查、Bearer、秘密不回显、CRUD 形状、空列表、同源、MCP 鉴权、404、请求体、凭据更新语义、设置 GET 实时值/PUT 部分更新与越界拒绝/审计。 |
| `internal/httpapi/events_test.go` | SSE 端点：无令牌/错误令牌 JSON 401、跨源 Origin JSON 403、响应头、配置写触发 `host.created`/`credential.created`/`audit.created` 且不回显秘密、`Last-Event-ID` 补发、淘汰/非法/超前游标先发 `resync`、心跳注释帧（缩短间隔）、并发订阅与断开后订阅数归零。 |
| `internal/httpapi/autostart_test.go` | 自启动 GET 形状与无控制器降级、PUT 开启/关闭与审计、`--allow-remote` 审计警告、`enabled` 缺失/`null`/畸形 JSON、错误码映射（`autostart_unsupported`/`autostart_transient_executable`/`autostart_failed`）、失败不写审计、鉴权与同源。 |
| `internal/httpapi/pagination_test.go` | 任务/终端/审计游标分页参数与错误码（`invalid_limit`/`invalid_cursor`/`invalid_scope`）、`limit` 截断、`GET /api/tasks/summary` 与 `SummarizeTasks`、`GET /api/terminals/{id}`。 |
| `internal/autostart/*_test.go` | 平台构建标签分别覆盖：`stale`/命令渲染确定性、临时目录可执行文件拒绝注册、测试注册表键往返（不触碰真实 Run 键）；Linux systemd 用户单元与 XDG 回退渲染与生命周期、双位置检查与关闭清两处、历史 XDG 报告；macOS plist 渲染、解析畸形拒绝、生命周期与畸形 plist 视为未开启。 |
| `internal/mcpserver/server_test.go` | 工具 schema、结构化输出、空列表、工具错误体。 |
| `internal/secret/box_test.go` | 加解密往返、篡改/错误密钥拒绝、新 nonce、密钥长度。 |
| `cmd/agent-ssh-proxy/main_test.go` | 回环判定、默认数据目录拼接与 `--data-dir` 覆盖、令牌/主密钥持久化、损坏秘密不覆盖；中文帮助（双横线参数名、不出现单横线误展示、`--help`/`-h` 输出到 stdout 且退出码 0）、未知参数中文提示与用法并非零退出、`--version`（输出含 `core.Version`、不产生文件、优先于 `--print-token`）、`--print-token`（精确输出已有令牌且不创建/修改文件、与 `--data-dir` 组合、缺失令牌或数据目录报错且不创建、损坏令牌报错且不覆盖、错误不回显令牌内容）、`explicitAutostartArgs` 忽略退出类参数。 |

`internal/sshx` 的集成测试会尝试使用系统 POSIX Shell（Windows 上优先 Git Bash）；找不到时跳过。可用 `AGENT_SSH_PROXY_TEST_SHELL` 指定 Shell。

### HTTP / MCP 冒烟

针对一个**独立数据目录**启动的服务：

```powershell
$env:ASP_URL = 'http://127.0.0.1:18080'
$env:ASP_TOKEN = '<测试服务令牌>'
node .\scripts\smoke.mjs
```

脚本使用 Node 原生 `fetch`，检查静态首页、健康检查、令牌、跨源拒绝、`GET /api/events` 的鉴权与事件流（无令牌/错误令牌返回 JSON 401、事件流响应头、REST 变更触发 `credential.created`/`host.created` 且不回显秘密、`Last-Event-ID` 补发、非法或陈旧游标返回 `resync`）、设置与自启动状态（`GET /api/autostart` 只读检查，绝不修改注册）、配置 CRUD、引用约束、审计，以及真实 MCP `initialize`、工具清单和 `hosts_list` 调用；结束时关闭事件流、删除自己创建的 Profile、主机和凭据，但保留审计。

### 真实 SSH 端到端

设施说明见 [tests/ssh/README.md](../tests/ssh/README.md)，脚本为 `scripts/ssh-smoke.mjs`，需要：

```text
ASP_URL、ASP_TOKEN
SSH_TEST_USER、SSH_TEST_PASSWORD、SSH_TEST_KEY_FILE
可选：SSH_TEST_HOST、SSH_TEST_PORT、SSH_SMOKE_DEADLINE_MS
```

脚本通过 HTTP API 驱动真实 Linux OpenSSH fixture，覆盖双认证、指纹确认、状态保持、非零退出、幂等、忙终端、中断、终端隔离、`exit` 后 unknown、10 终端上限与清理。它对独立测试实例运行，会保留审计与任务输出。

当前实际验证状态与未覆盖项见 [verification.md](verification.md)。

### CI

`.github/workflows/check.yml` 在 Windows、Ubuntu、macOS 三个 runner 上执行检查：`npm ci`、`npm run build`（前端类型检查与编译验证）、`go test ./...`、`go vet ./...`。普通分支推送、PR 和手动触发只跑这些检查，不产出构建产物，也不上传 artifact。Go 版本从 `go.mod` 读取，Node 固定 24。

`.github/workflows/release.yml` 只响应 `v*` tag 推送（workflow 权限 `contents: write`），在 ubuntu runner 上完成发版：校验 tag 指向的提交在 `main`、tag 版本与 `core.Version` 一致、从 `CHANGELOG.md` 提取对应版本段落；随后执行同样的前端与 Go 检查，用 `bash scripts/build.sh --all --skip-frontend --version <版本>` 构建六平台，校验产物文件名必须为 `agent-ssh-proxy` / `agent-ssh-proxy.exe`，逐平台打 zip 并创建 GitHub Release。完整步骤、prerelease 语义与附件命名例外见 [deployment.md](deployment.md) 的「发版流程」。

## 代码约定

- **错误即契约**：业务错误用 `core.Errorf(status, code, ...)` 构造，资源不存在用 `core.NotFound(kind)`；HTTP 层统一 `writeAPIError` 渲染 `{error,code,fingerprint}`。新增错误码时同步 [api.md](api.md)。
- **JSON 输入**：handler 使用 `decodeJSON`，它限制 1 MiB 且拒绝空体、多文档；输出用 `writeJSON`。
- **秘密不序列化**：`Credential` 类型没有秘密字段；秘密只在 `CredentialSecret` 与加密 BLOB 中流动。凭据更新用指针区分“未提交”和“提交空值”。
- **持久化**：`internal/store` 直接写 SQL，无 ORM；表结构集中在 `migrate()`，使用 `CREATE TABLE/INDEX IF NOT EXISTS`；运行时设置（空闲超时、每主机终端上限、单任务输出上限）存于单行 `settings` 表；数据库连接数固定为 1。
- **锁顺序**：配置写锁 `configMu` 先于管理器互斥量 `mu`。HTTP 的主机/凭据/Profile 写操作由 `configMutation` 包装；终端创建和 Profile 测试自己持有读锁。不要在配置锁内调用终端路由或创建终端。
- **SSH 输出泵不可阻塞**：`pump` 内联解析并写输出文件，任务输出达到上限后丢弃而不是反压；`frameParser.Feed` 只能由输出泵单协程调用。`task.output` 事件只在写文件成功后追加内存批次并做非阻塞发布（约 75 毫秒或 32 KiB flush），绝不在输出泵上等待网络或订阅者；合并与节流不得改变输出文件字节、顺序、上限或截断语义。
- **事件广播非阻塞**：`events.Hub.Publish` 只做 JSON 编码、入环形缓冲和非阻塞投递；慢订阅者由有界队列丢弃并标记 lagged，由 SSE 处理器发送 `resync`。不要在持锁路径做阻塞 IO；配置写锁内可以发布（非阻塞）。事件 payload 不含凭据秘密；`audit.created` 只在 `store.AddAudit` 成功写入后发布一次，不改变 store 错误语义。
- **状态收敛集中**：终端/任务的完成与 unknown 处理集中在 `terminal.go`；避免在多个入口重复写状态，防止已完成任务被改写。终端/任务事件在既有状态收敛点广播（`StartTask`、`finishCurrent`、`onSessionEnd`、`CreateTerminal`、`CloseTerminal`），不要在多个入口重复发同一状态事件。
- **审计**：配置变更、连接、任务生命周期都要写审计；不要在审计消息中放秘密。审计失败只记日志，不影响主流程。
- **时间与 ID**：统一用 `core.Now()`/`core.FormatTime`（UTC RFC 3339）；新 ID 用 `store.NewID(prefix)`，调用方不要把 ID 结构当契约。
- **前端**：令牌存 `sessionStorage`，401 触发重新登录；请求封装在 `web/src/api/client.ts`，不要在组件里直接拼 Authorization。实时更新使用 `web/src/api/events.ts` 的单例 SSE 客户端：`fetch` + `ReadableStream` 读取 `GET /api/events`，令牌与 `Last-Event-ID` 放请求头，不使用原生 `EventSource`、不把令牌放进 URL；断线指数退避重连，401 触发会话过期并停止重连。`web/src/lib/realtime.ts` 随登录态启停连接，暴露连接状态与最后事件 id，`useStreamEvent` / `useResync` 负责组件级订阅与自动清理。页面首屏与手动刷新走 REST，增量按事件载荷合并；收到 `resync` 或重连后发现缺口时重新拉取相关 REST 快照。历史列表使用只读游标分页：首屏页大小为任务 50 条、审计 50/100/200 条（默认 100）、终端 open 最多 500 条与 closed 100 条、终端本终端任务 50 条、概览近期任务 7 条；返回条数达到页大小即可能还有更旧记录（`hasMore`）。存在更旧记录时由卡片/面板底部的显式「加载更多」按钮用 `before` / `before_id` 请求更旧页并追加去重排序；加载中禁用按钮并显示 spinner，失败 toast 且保留列表与 `hasMore`，不使用无限滚动。首屏、筛选变化、手动刷新与 `resync` 重置到第一页；主动加载更多不截断已有结果。SSE 合并受本地内存上限保护（任务列表与单终端任务 500 条、审计 1000 条），达到上限丢弃已加载旧记录时把 `hasMore` 置回 true 以允许重新加载；终端事件只把未关闭或已加载范围内的终端合并进分页集合（未加载的旧 closed 不加入）。任务页工具栏「进行中」计数胶囊与概览统计卡使用 `GET /api/tasks/summary`（`active`、`awaiting_approval`、`abnormal_24h`）；任务页 summary 未加载或请求失败时计数回退为按已加载任务本地统计，任务事件到达时合并式刷新 summary（in-flight 去重，不轮询）；概览近期任务只保留最新 7 条。终端页 open 与 closed 分开加载，只有勾选「显示已关闭」才请求已关闭首页；单终端定位走 `GET /api/terminals/{id}` 后按需合并选中，不回退拉全量。任务页与审计页的文本搜索仅过滤已加载记录（状态/主机/终端筛选由服务端参数参与分页查询）。禁止周期轮询；大输出分页预算耗尽时由 `task.output`、`task.updated` 或自续读队列继续，不恢复定时器。顶栏与侧栏的运行态在线提示由 SSE 连接状态驱动，`/healthz` 只在启动和重连成功时调用。
- **构建产物命名**：二进制文件名固定为 `agent-ssh-proxy`（Windows 加 `.exe`），禁止平台/架构/版本号后缀；平台信息只放在 `dist/<平台>-<架构>/` 子目录名中。发版流水线有产物文件名校验步骤；唯一例外是 Release 附件 zip 命名为 `agent-ssh-proxy-<平台>-<架构>.zip`（见 [deployment.md](deployment.md) 的「发版流程」）。`build.ps1` / `build.sh` 的 `-Version` / `--version` 参数用 ldflags 注入版本号，默认使用 `core.Version`。`build.ps1` 含中文注释，必须保存为 **UTF-8 with BOM**：Windows PowerShell 5.1 对无 BOM 文件按 ANSI 解析，会破坏脚本解析。
- **换行符**：由 `.gitattributes` 约束——`*.sh` 强制 LF（CRLF 会导致 bash 执行失败）；`internal/web/dist/**` 禁止换行转换，保留构建原始字节；其余文本提交时规范化为 LF。

### 前端设计系统（Calm UI）

- 视觉遵循 Calm UI：圆润胶囊几何、单一强调色、平面发丝线层次、紧凑密度、克制动效；不使用渐变、发光或玻璃拟态（仅模态遮罩保留背景模糊）。
- 设计令牌与全局原语集中在 `web/src/styles/base.css`：暗色为默认，亮色由 `html[data-theme="light"]` 覆盖同一组语义令牌；组件内禁止硬编码颜色、圆角、时长与投影魔法值（令牌定义与功能性 spinner/skeleton 除外）。
- `web/src/lib/theme.ts` 管理 `data-theme`（`dark` / `light`）与 `data-motion`（`full` / `reduced`），偏好持久化到 localStorage（`asp.theme`、`asp.motion`）；默认暗色，`prefers-reduced-motion: reduce` 时默认降低动效。`html[data-motion="reduced"]` 将过渡时长压到 1ms 并停用/减速循环动画。`web/index.html` 内联脚本在首帧前应用主题与动效，`meta[name="theme-color"]` 随主题更新。
- 顶栏固定形态：连接状态胶囊（含版本）、安全状态胶囊（≤900px 收为带 `aria-label`/`title` 的盾牌图标）、暗/亮双项胶囊（`.segmented`）、动效 ghost 小胶囊。侧栏在 >900px 可折叠为 52px 图标栏（持久化 `asp.sidebar-collapsed`），621–900px 自动图标栏，≤620px 为抽屉式导航。
- **页面不设页面级标题、副标题或 eyebrow**：页面顶部统一为紧凑单行工具条（筛选/计数/操作），当前页面名称只由顶栏面包屑显示；区块标题使用面板标题（`.panel-title`，15px/700）或 `.section-title`。新增页面必须遵循，不要重新引入页面头组件。
- 任务页顶部为单行工具栏：状态、主机、终端筛选与限宽搜索框依次排列且不显示可见字段标签，筛选含义由默认选项（「全部状态 / 全部主机 / 全部终端」）、搜索占位符与 `aria-label` 表达，存在筛选条件时追加「清除筛选」；右侧操作组靠右，依次为「进行中」计数胶囊（仅存在进行中任务时显示）、「查看最新」开关（`base.css` 通用工具胶囊原语 `.tool-chip`，开启时使用 `.active` 强调态）、刷新与新建终端；空间不足时操作组换行并靠右对齐（≤620px 占满整行）。页面采用固定视口高度的工作区：上方任务列表与下方预览区约各占一半高度（约 1:1），列表在面板内滚动（表头吸顶），预览区按约 2:3 分为命令（左）与输出（右，复用 `OutputViewer` 的 `fill` 模式）；命令面板底部仅显示命令目的（未填写时显示「未填写目的」）。单击任务行切换预览，「详情」进入完整详情页；≤900px 改为页面自然滚动、列表限高、命令与输出上下堆叠。「查看最新」默认开启：筛选结果中最新的任务发生变化时自动选中第一行并将任务列表滚回顶部；开启时手动选择非最新任务会关闭开关并保留该选择，关闭状态下仅当当前选中被筛选掉时回退选中最新，重新开启立即选中最新；关闭或手动选择不改动列表滚动。任务列表首屏只加载 50 条，并并行读取 `GET /api/tasks/summary`；工具栏「进行中」计数胶囊使用 summary 的全局 `active`，summary 未加载或失败时回退按已加载任务统计。卡片底部（表格滚动区外）固定紧凑底栏显示已加载条数与每页大小，存在更旧任务时提供「加载更早任务」按钮；筛选变化与刷新重置第一页，搜索仅覆盖已加载记录，终端选项由 open 终端与已加载已关闭终端合并；任务 SSE 事件到达时合并式刷新 summary（in-flight 去重，不轮询）。
- 终端页采用左侧吸顶会话列表与右侧工作区双栏（≤1050px 折为单列，会话列表内部滚动）：首屏只加载 open 终端（最多 500 条）；勾选「显示已关闭」时追加已关闭首页 100 条，并在列表底部显示已加载已关闭终端数量与「加载更早的已关闭终端」按钮。本终端任务历史首屏 50 条，底部显示已加载条数与「加载更早任务」按钮。
- 概览页保持工具栏、统计条与「近期任务 + 侧栏」网格布局；统计卡数值来自 `/api/tasks/summary`（进行中任务、等待审批提示、24h 异常任务），活跃终端按 open 终端中 starting/idle/running 计数、提示展示未关闭终端数量；近期任务只展示最新 7 条。
- 设置与接入页为全宽布局：工具栏与所有卡片铺满 `.app-content` 的可用宽度，不设页面级最大宽度；状态/服务设置与底部双栏在 ≤1050px 折为单列，运行时设置三列在 ≤860px 折为单列，只读设置两列在 ≤620px 折为单列。
- 浮层约定：确认与表单弹窗统一使用 `AppModal`（`.modal-panel`，宽 ≤400px、圆角 18px、`size="sm"` 为 360px；正文内部滚动；底栏按钮右对齐，破坏性确认使用 `.btn-danger-solid`）；短暂结果用右下角 Toast（`--shadow-float`）；持续提示用 `.notice` 横幅（`info` / `warn` / `danger`）。投影只保留 `--shadow-float` 与 `--shadow-modal` 两档，页面内面板、表格、统计条一律无投影。
- 滚动条统一为细胶囊滑块，按 `@supports selector(::-webkit-scrollbar)` 对双引擎分流实现，不隐藏。字体优先本地 Manrope / IBM Plex Mono 并回退系统字体，不引第三方 CDN、不新增前端依赖。
- 界面结构与可访问性约定，改动 UI 时避免无故变更以下选择器、占位符与可访问名称：`nav-*` testid、`page-content`、`login-token`、`login-submit`、`.host-card` 内按钮顺序与可访问名、表单占位符（如“生产机 root 密码”“输入 SSH 登录密码”“留空保持不变”“例如：生产 Web 节点”“10.0.0.12 或 example.internal”“22”“例如：部署账号”“root”）；`.modal-panel` 关闭后从 DOM 移除、`.output-pre` / `.output-foot`（含 600K 文案）、`textarea.key-area`、`label.field` 含“私钥口令”文本且内部有 input。

## 代码改动 → 文档同步映射

规则源是 [AGENTS.md](../AGENTS.md)。改动代码后按下表检查；表中未覆盖的改动，先补映射再改文档。

| 改动位置/内容 | 应同步的文档 |
|---|---|
| `cmd/agent-ssh-proxy/main.go`：启动参数、中文帮助、只读退出动作（`--version`/`--print-token`）、默认值、启动/关闭流程、数据目录文件、自启动注册参数收集 | [deployment.md](deployment.md)；令牌/密钥行为同步 [security.md](security.md)；面向用户的启动参数同步 [README.md](../README.md) |
| `cmd/agent-ssh-proxy/main_test.go`：入口与启动参数测试覆盖 | [development.md](development.md)、[verification.md](verification.md) |
| `internal/autostart/*`：自启动机制、注册位置、命令渲染、`stale` 判定、错误语义 | [deployment.md](deployment.md)、[api.md](api.md)、[architecture.md](architecture.md)、[security.md](security.md) |
| `internal/core/types.go`：实体字段、终端/任务状态、错误类型、版本 | [architecture.md](architecture.md)、[api.md](api.md)、[protocol.md](protocol.md) |
| `internal/events/*`：事件中心序号、环形缓冲、非阻塞广播、lagged/resync、关闭语义 | [api.md](api.md)、[architecture.md](architecture.md)、[security.md](security.md)、[development.md](development.md) |
| `internal/store/store.go`：表结构、索引、删除约束、重启恢复、任务幂等、审计写入后发布 `audit.created` | [architecture.md](architecture.md)、[protocol.md](protocol.md)、[api.md](api.md) |
| `internal/httpapi/*`：路由、请求/响应、状态码、鉴权、同源、静态资源、SSE 事件流与配置事件源 | [api.md](api.md)；鉴权/同源/秘密/事件流同步 [security.md](security.md)、[architecture.md](architecture.md) |
| `internal/mcpserver/server.go`：工具名、输入输出、错误体、服务端指令 | [api.md](api.md) |
| `internal/sshx/frames.go`、`terminal.go`、`manager.go`：帧格式、握手、PID 校验、解析缓冲、任务状态、输出游标、中断、终端/任务/输出事件源 | [protocol.md](protocol.md)；语义概览同步 [architecture.md](architecture.md)；事件清单同步 [api.md](api.md) |
| `internal/sshx/dial.go`：认证方式、主机指纹回调、拨号错误 | [security.md](security.md)；错误码同步 [api.md](api.md) |
| `internal/secret/box.go`：加密算法、密钥长度、存储格式 | [security.md](security.md) |
| `web/`：页面、交互、SSE 实时客户端与订阅、构建配置、开发代理 | [development.md](development.md)；影响接口契约时同步 [api.md](api.md)；前端实时数据流同步 [architecture.md](architecture.md) |
| `scripts/build.*`、`web/vite.config.ts`、`internal/web/assets.go`：构建流程、平台、嵌入、版本注入 | [deployment.md](deployment.md)、[development.md](development.md) |
| `CHANGELOG.md`：发版说明段落 | [deployment.md](deployment.md) |
| `.gitattributes`、`.gitignore`：换行符与忽略规则 | [development.md](development.md) |
| `.opencode/`、`opencode.json`：Agent 角色与模型配置 | [development.md](development.md) |
| `scripts/smoke.mjs`、`ssh-smoke.mjs`、`tests/ssh/`、`.github/workflows/` | [verification.md](verification.md)、[development.md](development.md) |
| 新增/调整文档文件或索引 | [AGENTS.md](../AGENTS.md)、[README.md](../README.md) |

文档要求：中文优先；术语保留原文时就近加中文说明；只描述当前状态，禁止 ADR 或变更历史；文档之间用相对链接互链，避免重复内容。发现文档与代码冲突时按 AGENTS.md 的模板上报，不要静默修改任一方。
