# 开发指南

> 本文档覆盖目录结构、本地开发、测试与冒烟脚本、代码约定，以及“代码改动 → 应同步哪个文档”的映射。阅读时机：动手改代码、补测试、跑本地验证前。文档同步的强制规则以 [AGENTS.md](../AGENTS.md) 为准。

## 目录结构

```text
cmd/agent-ssh-proxy/     可执行程序入口与启动装配；main_test.go
internal/autostart/      当前用户登录自启动注册（Windows Run 键、macOS LaunchAgent、Linux systemd 用户单元 / XDG autostart）
internal/core/           领域类型、状态常量、APIError、版本与时间格式
internal/httpapi/        REST 路由、鉴权、同源检查、JSON、静态资源、审计
internal/mcpserver/      MCP Streamable HTTP 服务与 9 个工具
internal/secret/         AES-256-GCM 凭据加解密
internal/sshx/           SSH 拨号、帧协议、终端、任务管理器、输出读取
internal/store/          SQLite 表结构、查询、幂等与重启恢复
internal/web/            go:embed 的前端构建产物访问层
web/                     Vue 3 + TypeScript + Vite 管理台源码
  src/api/               HTTP 客户端、端点封装、类型
  src/views/             概览、主机、凭据、终端、任务、审计、设置页面
  src/components/        对话框、表格、输出查看等组件
  src/composables/       轮询等组合式函数
scripts/                 构建脚本与四个冒烟脚本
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

默认监听 `127.0.0.1:8080`。启动日志会打印带 `#token=` 的管理链接；首次启动会在数据目录生成 `api_token` 与 `master.key`。

### 前端

另开一个终端：

```bash
cd web
npm ci
npm run dev
```

- Vite 开发服务器默认从 5173 端口启动（`strictPort: false`，端口占用时会自动换）。
- 代理 `/api`、`/mcp`、`/healthz` 到 `http://127.0.0.1:8080`，并在代理请求上把 `Origin`/`Referer` 改写为后端地址，避免开发跨源被拒绝。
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
| `internal/sshx/sshtest_test.go` | 进程内最小 SSH 服务器：接受密码、分配 PTY、运行真实 POSIX Shell；`stallSetup` 模拟不响应的服务器。 |
| `internal/store/store_test.go` | 条件状态更新、删除守卫、历史保留、终端插入竞态、settings 默认行/更新往返/迁移幂等。 |
| `internal/httpapi/server_test.go` | 公开健康检查、Bearer、秘密不回显、CRUD 形状、空列表、同源、MCP 鉴权、404、请求体、凭据更新语义、设置 GET 实时值/PUT 部分更新与越界拒绝/审计。 |
| `internal/httpapi/autostart_test.go` | 自启动 GET 形状与无控制器降级、PUT 开启/关闭与审计、`--allow-remote` 审计警告、`enabled` 缺失/`null`/畸形 JSON、错误码映射（`autostart_unsupported`/`autostart_transient_executable`/`autostart_failed`）、失败不写审计、鉴权与同源。 |
| `internal/autostart/*_test.go` | 平台构建标签分别覆盖：`stale`/命令渲染确定性、临时目录可执行文件拒绝注册、测试注册表键往返（不触碰真实 Run 键）；Linux systemd 用户单元与 XDG 回退渲染与生命周期、双位置检查与关闭清两处、历史 XDG 报告；macOS plist 渲染、解析畸形拒绝、生命周期与畸形 plist 视为未开启。 |
| `internal/mcpserver/server_test.go` | 工具 schema、结构化输出、空列表、工具错误体。 |
| `internal/secret/box_test.go` | 加解密往返、篡改/错误密钥拒绝、新 nonce、密钥长度。 |
| `cmd/agent-ssh-proxy/main_test.go` | 回环判定、默认数据目录拼接与 `--data-dir` 覆盖、令牌/主密钥持久化、损坏秘密不覆盖。 |

`internal/sshx` 的集成测试会尝试使用系统 POSIX Shell（Windows 上优先 Git Bash）；找不到时跳过。可用 `AGENT_SSH_PROXY_TEST_SHELL` 指定 Shell。

### HTTP / MCP 冒烟

针对一个**独立数据目录**启动的服务：

```powershell
$env:ASP_URL = 'http://127.0.0.1:18080'
$env:ASP_TOKEN = '<测试服务令牌>'
node .\scripts\smoke.mjs
```

脚本使用 Node 原生 `fetch`，检查静态首页、健康检查、令牌、跨源拒绝、设置与自启动状态（`GET /api/autostart` 只读检查，绝不修改注册）、配置 CRUD、凭据不回显、引用约束、审计，以及真实 MCP `initialize`、工具清单和 `hosts_list` 调用；结束时删除自己创建的 Profile、主机和凭据，但保留审计。

### UI 冒烟

`playwright-core` 是可选开发依赖，不进入产品运行依赖。默认使用已安装的 Microsoft Edge：

```powershell
$env:ASP_URL = 'http://127.0.0.1:18080'
$env:ASP_TOKEN = '<测试服务令牌>'
$env:PLAYWRIGHT_MODULE = '<playwright-core 的 index.mjs 绝对路径>'
node .\scripts\ui-smoke.mjs
```

可选环境变量：`BROWSER_EXECUTABLE` 指定独立 Chromium；`UI_ARTIFACTS` 指定截图目录（默认 `dist/ui-check`）。

### 输出组件竞态检查

`scripts/race-check.mjs` 用 Playwright 路由 mock 驱动真实的 `OutputViewer.vue` 与 `CredentialDialog.vue`，检查任务切换竞态、完成态补读、大输出分页与 600K 保留窗口、下载锁定起始任务、私钥口令提交语义（13 项）。

```powershell
$env:PLAYWRIGHT_MODULE = '<playwright-core 的 index.mjs 绝对路径>'
node .\scripts\race-check.mjs
```

全部 `/api` 请求由路由 mock 应答，**不需要后端服务**，也不需要先构建前端。挂具源码在 `scripts/race-check/`，由 `web/node_modules` 里现成的 Vite 与 `@vitejs/plugin-vue` 加载（仅开发期借用，不写入产品依赖，也不经过 `web/vite.config.ts`），脚本启动后自行起停挂具静态服务。

可选环境变量：`RACE_CHECK_PORT` 指定挂具端口（默认 `5199`）；`BROWSER_EXECUTABLE` 指定独立 Chromium（默认使用已安装的 Edge）。缺少 `PLAYWRIGHT_MODULE` 或无法加载 `playwright-core` 时脚本给出明确报错并以非零码退出。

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
- **SSH 输出泵不可阻塞**：`pump` 内联解析并写输出文件，任务输出达到上限后丢弃而不是反压；`frameParser.Feed` 只能由输出泵单协程调用。
- **状态收敛集中**：终端/任务的完成与 unknown 处理集中在 `terminal.go`；避免在多个入口重复写状态，防止已完成任务被改写。
- **审计**：配置变更、连接、任务生命周期都要写审计；不要在审计消息中放秘密。审计失败只记日志，不影响主流程。
- **时间与 ID**：统一用 `core.Now()`/`core.FormatTime`（UTC RFC 3339）；新 ID 用 `store.NewID(prefix)`，调用方不要把 ID 结构当契约。
- **前端**：令牌存 `sessionStorage`，401 触发重新登录；请求封装在 `web/src/api/client.ts`；轮询使用 `usePolling`（带 in-flight 防重入、页面隐藏时暂停）；不要在组件里直接拼 Authorization。
- **构建产物命名**：二进制文件名固定为 `agent-ssh-proxy`（Windows 加 `.exe`），禁止平台/架构/版本号后缀；平台信息只放在 `dist/<平台>-<架构>/` 子目录名中。发版流水线有产物文件名校验步骤；唯一例外是 Release 附件 zip 命名为 `agent-ssh-proxy-<平台>-<架构>.zip`（见 [deployment.md](deployment.md) 的「发版流程」）。`build.ps1` / `build.sh` 的 `-Version` / `--version` 参数用 ldflags 注入版本号，默认使用 `core.Version`。`build.ps1` 含中文注释，必须保存为 **UTF-8 with BOM**：Windows PowerShell 5.1 对无 BOM 文件按 ANSI 解析，会破坏脚本解析。
- **换行符**：由 `.gitattributes` 约束——`*.sh` 强制 LF（CRLF 会导致 bash 执行失败）；`internal/web/dist/**` 禁止换行转换，保留构建原始字节；其余文本提交时规范化为 LF。

## 代码改动 → 文档同步映射

规则源是 [AGENTS.md](../AGENTS.md)。改动代码后按下表检查；表中未覆盖的改动，先补映射再改文档。

| 改动位置/内容 | 应同步的文档 |
|---|---|
| `cmd/agent-ssh-proxy/main.go`：启动参数、默认值、启动/关闭流程、数据目录文件、自启动注册参数收集 | [deployment.md](deployment.md)；令牌/密钥行为同步 [security.md](security.md) |
| `internal/autostart/*`：自启动机制、注册位置、命令渲染、`stale` 判定、错误语义 | [deployment.md](deployment.md)、[api.md](api.md)、[architecture.md](architecture.md)、[security.md](security.md) |
| `internal/core/types.go`：实体字段、终端/任务状态、错误类型、版本 | [architecture.md](architecture.md)、[api.md](api.md)、[protocol.md](protocol.md) |
| `internal/store/store.go`：表结构、索引、删除约束、重启恢复、任务幂等 | [architecture.md](architecture.md)、[protocol.md](protocol.md) |
| `internal/httpapi/*`：路由、请求/响应、状态码、鉴权、同源、静态资源 | [api.md](api.md)；鉴权/同源/秘密同步 [security.md](security.md) |
| `internal/mcpserver/server.go`：工具名、输入输出、错误体、服务端指令 | [api.md](api.md) |
| `internal/sshx/frames.go`、`terminal.go`、`manager.go`：帧格式、握手、PID 校验、解析缓冲、任务状态、输出游标、中断 | [protocol.md](protocol.md)；语义概览同步 [architecture.md](architecture.md) |
| `internal/sshx/dial.go`：认证方式、主机指纹回调、拨号错误 | [security.md](security.md)；错误码同步 [api.md](api.md) |
| `internal/secret/box.go`：加密算法、密钥长度、存储格式 | [security.md](security.md) |
| `web/`：页面、交互、构建配置、开发代理 | [development.md](development.md)；影响接口契约时同步 [api.md](api.md) |
| `scripts/build.*`、`web/vite.config.ts`、`internal/web/assets.go`：构建流程、平台、嵌入、版本注入 | [deployment.md](deployment.md)、[development.md](development.md) |
| `CHANGELOG.md`：发版说明段落 | [deployment.md](deployment.md) |
| `.gitattributes`、`.gitignore`：换行符与忽略规则 | [development.md](development.md) |
| `.opencode/`、`opencode.json`：Agent 角色与模型配置 | [development.md](development.md) |
| `scripts/smoke.mjs`、`ui-smoke.mjs`、`race-check.mjs`、`ssh-smoke.mjs`、`tests/ssh/`、`.github/workflows/` | [verification.md](verification.md)、[development.md](development.md) |
| 新增/调整文档文件或索引 | [AGENTS.md](../AGENTS.md)、[README.md](../README.md) |

文档要求：中文优先；术语保留原文时就近加中文说明；只描述当前状态，禁止 ADR 或变更历史；文档之间用相对链接互链，避免重复内容。发现文档与代码冲突时按 AGENTS.md 的模板上报，不要静默修改任一方。
