# 规范

> 本文档记录编码、测试、提交协作、版本与发布约定和已知的坑。阅读时机：写代码、补测试、提交或发版前。文档同步规则见 [AGENTS.md](../AGENTS.md)，代码→文档映射见 [development.md](development.md)，验证命令见 [verification-procedures.md](verification-procedures.md)。

## 编码

以下约定由代码归纳，改动对应模块时遵守。

- **错误即契约**：业务错误用 `core.Errorf(status, code, ...)` 构造，资源不存在用 `core.NotFound(kind)`；HTTP 层统一 `writeAPIError` 渲染 `{error,code,fingerprint}`。新增错误码时同步 [api.md](api.md) 的错误码表。
- **JSON 输入**：handler 使用 `decodeJSON`，它限制 1 MiB 且拒绝空体、多文档；输出用 `writeJSON`。
- **秘密不序列化**：`Credential` 类型没有秘密字段；秘密只在 `CredentialSecret` 与加密 BLOB 中流动。凭据更新用指针区分“未提交”和“提交空值”。
- **持久化**：`internal/store` 直接写 SQL，无 ORM；表结构集中在 `migrate()`，使用 `CREATE TABLE/INDEX IF NOT EXISTS`；运行时设置（空闲超时、每主机终端上限、单任务输出上限）存于单行 `settings` 表；数据库连接数固定为 1。
- **锁顺序**：配置写锁 `configMu` 先于管理器互斥量 `mu`。HTTP 的主机/凭据/Profile 写操作由 `configMutation` 包装；终端创建和 Profile 测试自己持有读锁。不要在配置锁内调用终端路由或创建终端。
- **SSH 输出泵不可阻塞**：`pump` 内联解析并写输出文件，任务输出达到上限后丢弃而不是反压；`frameParser.Feed` 只能由输出泵单协程调用。`task.output` 事件只在写文件成功后追加内存批次并做非阻塞发布（约 75 毫秒或 32 KiB flush），绝不在输出泵上等待网络或订阅者；合并与节流不得改变输出文件字节、顺序、上限或截断语义。
- **事件广播非阻塞**：`events.Hub.Publish` 只做 JSON 编码、入环形缓冲和非阻塞投递；慢订阅者由有界队列丢弃并标记 lagged，由 SSE 处理器发送 `resync`。不要在持锁路径做阻塞 IO；配置写锁内可以发布（非阻塞）。事件 payload 不含凭据秘密；`audit.created` 只在 `store.AddAudit` 成功写入后发布一次，不改变 store 错误语义。
- **状态收敛集中**：终端/任务的完成与 unknown 处理集中在 `internal/sshx/terminal.go`；避免在多个入口重复写状态，防止已完成任务被改写。终端/任务事件在既有状态收敛点广播（`StartTask`、`finishCurrent`、`onSessionEnd`、`CreateTerminal`、`CloseTerminal`），不要在多个入口重复发同一状态事件。
- **审计**：配置变更、连接、任务生命周期都要写审计；不要在审计消息中放秘密。审计失败只记日志，不影响主流程。
- **时间与 ID**：统一用 `core.Now()`/`core.FormatTime`（UTC RFC 3339）；新 ID 用 `store.NewID(prefix)`，调用方不要把 ID 结构当契约。
- **构建与产物**：二进制文件名固定为 `agent-ssh-proxy`（Windows 加 `.exe`），不带平台/架构/版本后缀，平台信息只在 `dist/<平台>-<架构>/` 子目录名与 Release 附件 zip 名中体现；`build.ps1` / `build.sh` 的 `-Version` / `--version` 用 ldflags 注入版本号，默认使用 `core.Version`。命名契约与发版校验见 [deployment.md](deployment.md)。
- **换行符**：由 [`.gitattributes`](../.gitattributes) 约束——`*.sh` 强制 LF；`internal/web/dist/**` 禁止换行转换，保留构建原始字节；其余文本提交时规范化为 LF。
- **前端**：组件实现约定（令牌存储、请求封装、SSE 单例、分页与事件合并、设计系统）见 [development.md](development.md)「前端数据流约定」与「前端设计系统（Calm UI）」；不引第三方 CDN、不新增前端框架依赖、禁止周期轮询。

## 测试

必须运行并通过的检查（命令细节见 [verification-procedures.md](verification-procedures.md)）：

```bash
go test ./... -count=1
go vet ./...
cd web && npm run build   # 含 vue-tsc --noEmit 类型检查与 Vite 构建
```

- 改动 `internal/sshx`、`internal/store` 等并发敏感包时建议 `-count=3` 复跑（`-race` 需要 cgo/gcc，当前未运行）。
- 改动前端后必须重建 `internal/web/dist`（`npm run build`），Go 通过 `go:embed all:dist` 嵌入。
- 改动接口/路由时同步 `internal/httpapi` 测试与 `scripts/smoke.mjs` 冒烟覆盖；改动真实 SSH 行为时同步 `scripts/ssh-smoke.mjs`。
- 改动终端/任务/事件/输出逻辑时补齐对应测试：状态机与 unknown、幂等与忙终端、输出字节游标与 UTF-8 边界、事件源与 `resync`。
- 端到端/界面视觉验收必须直接操作真实可见浏览器完成，见 [verification-procedures.md](verification-procedures.md)。
- CI（`.github/workflows/check.yml`）在 Windows、Ubuntu、macOS 三平台运行 `npm ci`、`npm run build`、`go test ./...`、`go vet ./...`。

Go 测试覆盖重点：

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
| `cmd/agent-ssh-proxy/main_test.go` | 回环判定、默认数据目录拼接与 `--data-dir` 覆盖、令牌/主密钥持久化、损坏秘密不覆盖、中文帮助与退出动作（`--help`/`--version`/`--print-token`）、未知参数提示、`explicitAutostartArgs` 忽略退出类参数。 |

`internal/sshx` 的集成测试会尝试使用系统 POSIX Shell（Windows 上优先 Git Bash）；找不到时跳过。可用 `AGENT_SSH_PROXY_TEST_SHELL` 指定 Shell。

## 提交与协作

- 主分支为 `main`；发版 tag 与 Release 流程以 `main` 上的提交为准（[deployment.md](deployment.md)）。
- 提交信息使用 Conventional 风格中文主题：`feat:`（新功能）、`fix:`（修复）、`docs:`（文档）、`chore:`（杂务）、`ci:`、`test:`，可带中文说明，例如 `feat: 历史列表游标分页`。
- 发版提交使用 `chore(release): vX.Y.Z`，与版本号、`CHANGELOG.md` 同一提交。
- 推送分支或开 PR 会触发 `.github/workflows/check.yml` 三平台检查（前端构建、测试、vet）；普通推送不产出构建产物。提交前保持上述检查通过。
- Agent 协作：lead 负责规划、委派与验收，executor 负责实施并在同一次改动内按 [development.md](development.md) 的映射同步文档；冲突不静默，按 [AGENTS.md](../AGENTS.md) 的冲突上报模板提交。

## 版本与发布

- **格式**：版本号只允许 SemVer（`MAJOR.MINOR.PATCH`）；文档不写死版本号。首个版本 `0.1.0` 已建立。
- **自动推进**：由 coding Agent 根据代码变更自动推进版本，开发者与项目管理人员不手动修改；纯 docs/chore/test/ci 变更不推进版本。
- **幅度**：破坏性变更 → major（当前 major 为 0 时升 minor）；新功能 → minor；修复、性能等影响交付物的改动 → patch。以 git 提交记录与 diff 为依据。

### git 项目

- **唯一事实源**：`internal/core/types.go` 的 `core.Version`（Go 模块无包版本字段，经开发者确认作为包清单 version 字段的等价唯一来源；`web/package.json` 的 `version` 与产品版本无关）。构建用 ldflags 注入版本、发版流水线校验 tag 与 `core.Version` 一致。
- **tag**：每次推进版本必须打 `v<semver>` tag；tag 一经创建不可移动或覆盖；tag 指向 `main` 上包含版本号与 `CHANGELOG.md` 新段落的提交。
- **CHANGELOG.md**：平时不维护、不手改；只在推进版本时由上一版本 tag 到 `HEAD` 的 git log 生成。旧版本段落保留，新版本段落插在最上方。格式为 `## [X.Y.Z] - YYYY-MM-DD`，条目取提交主题并按类型组织（或逐条列出）；须保持发版流水线 `awk` 提取契约：遇到下一个 `## [` 结束。

推进版本流程（严格按顺序）：

1. 提交本次全部代码变更，保持工作区干净。
2. 读取上一版本 tag（无 tag 时从首个提交起）到 `HEAD` 的 git log，确定下一版本号，更新 `internal/core/types.go` 的 `core.Version`（不带 `v` 前缀）。
3. 用同一段 git log 生成新版本段落，前插写入 [CHANGELOG.md](../CHANGELOG.md)。
4. 将版本号变更与 `CHANGELOG.md` 一并提交（如 `chore(release): vX.Y.Z`）。
5. 在该提交上打 `vX.Y.Z` tag，并随代码一起推送；推送 tag 触发 [`.github/workflows/release.yml`](../.github/workflows/release.yml) 发版。

禁止先打 tag 再生成或修改 `CHANGELOG.md` / 版本号；CHANGELOG 必须包含在 tag 指向的提交内。发布流水线的校验与打包步骤见 [deployment.md](deployment.md)「发版流程」。

## 已知的坑

- `scripts/build.ps1` 含中文注释，必须保存为 **UTF-8 with BOM**：Windows PowerShell 5.1 对无 BOM 文件按 ANSI 解析，会破坏脚本解析。
- `.gitattributes` 强制 `*.sh` LF（CRLF 会导致 bash 执行失败）；`internal/web/dist/**` 禁止换行转换，保留构建原始字节。
- 改前端后必须 `cd web && npm run build` 重建 `internal/web/dist`，Go 通过 `go:embed all:dist` 嵌入；只改 `web/src` 不重建，二进制仍带旧管理台。
- 数据库连接数固定为 1；输出泵与事件发布不可阻塞；配置锁 `configMu` 必须先于管理器锁 `mu`（见「编码」）。
- 终端 `unknown` 不能当作成功（命令可能已执行）；`exit` 命令使 Shell 退出时任务结果为 `unknown`。
- Shell 状态按终端隔离；不同终端不共享工作目录与环境变量，同一终端同一时间只能运行一个任务。
- 文档与代码冲突时不要静默修改任一方；按 `AGENTS.md` 的冲突上报模板交开发者裁决。
- 浏览器验收必须操作真实可见浏览器窗口；禁止无头浏览器、CDP 脚本或自动截图替代。
- 默认数据目录位置由 Go `os.UserConfigDir` 决定；备份/迁移必须包含整个目录（尤其 `master.key`），只复制数据库会导致凭据无法解密（[deployment-runtime.md](deployment-runtime.md)）。
- 普通分支推送/PR 只跑检查不产出构建产物；六平台产物与命名校验只在 `v*` tag 发版流水线执行。
