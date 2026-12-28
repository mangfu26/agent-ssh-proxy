# AGENTS.md

> 本文件是 AI Agent 与开发者进入本项目的**唯一文档入口**：只放项目速览、硬规则、文档地图与自进化协议，正文知识一律在 `docs/`。
> 面向人类的快速上手见 [README.md](README.md)；Agent 角色与协作方式见 [.opencode/agents/lead.md](.opencode/agents/lead.md)、[.opencode/agents/executor.md](.opencode/agents/executor.md)。

## 项目速览

**Agent SSH Proxy** 是面向 AI Agent 的 SSH 运维中间层：让 Agent 以受控、可审计的方式连接 Linux 主机执行排查、巡检与部署命令。

- 形态：单个跨平台 Go 二进制（Windows / Linux / macOS，Go 1.27.1 + Vue 3 / TypeScript / Vite），内嵌中文 Web 管理台与 MCP（Model Context Protocol，模型上下文协议）端点，运行时无需 Go、Node.js 或系统 OpenSSH。
- 接入：Web 管理台（人类）+ MCP（Agent），共用同一服务内核；默认监听 `127.0.0.1:8080`；数据目录为系统标准配置目录下的 `agent-ssh-proxy`（Go `os.UserConfigDir`），可用 `--data-dir` 覆盖。
- 模块名 `agent-ssh-proxy`，入口 `cmd/agent-ssh-proxy/`；版本号以 `internal/core/types.go` 的 `core.Version` 为唯一事实源。
- 核心能力：密码/私钥认证、凭据独立复用、每主机默认最多 10 个有状态终端（可配置）、异步命令任务、增量输出、完整审计、主机指纹确认、审批扩展点。

## 硬规则

- 文档是项目当前状态的快照，禁止 ADR（Architecture Decision Record，架构决策记录）或任何决策/变更历史；`CHANGELOG.md` 是发版说明例外，平时不维护，只在推进版本时由上一版本 tag 到 HEAD 的 git log 生成（[docs/conventions.md](docs/conventions.md)）。
- 代码与文档必须在同一次改动内同步：按 [docs/development.md](docs/development.md)「代码改动 → 文档同步映射」检查；映射未覆盖先补映射。
- 文档与代码冲突不静默：不默认任何一方为权威，按下方「冲突上报模板」交开发者裁决。
- 秘密不回显：HTTP/MCP 响应、SSE 事件、日志、审计与错误信息都不得包含密码、私钥或口令；凭据秘密只经 `CredentialSecret` 与加密存储流动（[docs/security.md](docs/security.md)）。
- 非阻塞红线：SSH 输出泵不可阻塞；事件发布非阻塞，慢订阅者只标记 lagged；状态收敛集中在 `internal/sshx/terminal.go`；审计失败只记日志、不影响主流程（[docs/conventions.md](docs/conventions.md)）。
- 构建产物固定命名 `agent-ssh-proxy`（Windows 加 `.exe`），禁止平台/架构/版本后缀；`scripts/build.ps1` 必须保存为 UTF-8 with BOM；`*.sh` 强制 LF；`internal/web/dist/**` 禁止换行转换（[docs/conventions.md](docs/conventions.md)）。
- 前端不引第三方 CDN、不新增前端框架依赖；实时更新用 `fetch` + `ReadableStream` 的 SSE 单例，不用原生 `EventSource`；禁止周期轮询（[docs/development.md](docs/development.md)）。
- 端到端/界面视觉验收必须直接操作真实可见的浏览器窗口：逐页导航、真实点击与输入、切换主题/动效、调整视口；禁止无头浏览器、CDP 脚本或自动截图替代（[docs/verification-procedures.md](docs/verification-procedures.md)）。
- 版本只允许 SemVer，由 coding Agent 按改动自动推进（开发者与管理人员不手动改），唯一事实源为 `internal/core/types.go` 的 `core.Version`；每次推进必须把版本号与 CHANGELOG 新段落一并提交后再打 `v<semver>` tag；纯 docs/test/ci/chore 不推进版本（[docs/conventions.md](docs/conventions.md)）。
- 文档使用简体中文；术语保留原文时就近补中文说明（如「RBAC（Role-Based Access Control，基于角色的访问控制）」）。

## 文档地图

| 文件 | 内容 | 何时读 |
|---|---|---|
| [docs/architecture.md](docs/architecture.md) | 分层与模块、事件中心与实时推送、实体模型、终端/任务语义、审批扩展点、身份与部署边界、数据与持久化 | 理解整体设计、改动架构或数据模型前 |
| [docs/protocol.md](docs/protocol.md) | SSH 持续 Shell 帧协议、启动握手、PID 校验、任务状态机、输出字节游标、中断、超时 | 改动终端、任务调度、输出读取或中断逻辑前 |
| [docs/api.md](docs/api.md) | 认证与同源、通用约定、REST 路由总表、错误码、API 子文档索引 | 改动接口或对接 Agent 前先读 |
| [docs/api-config-hosts.md](docs/api-config-hosts.md) | 健康与设置、自启动、主机、凭据 | 改配置类接口前 |
| [docs/api-profiles-terminals.md](docs/api-profiles-terminals.md) | 连接身份、连接测试与主机指纹确认、终端（列表分页与单终端查询） | 改连接身份或终端接口前 |
| [docs/api-tasks-audit.md](docs/api-tasks-audit.md) | 任务（列表/统计/提交/查询/中断/输出）、审计 | 改任务或审计接口前 |
| [docs/api-events-mcp.md](docs/api-events-mcp.md) | 实时事件流（SSE）契约、MCP 传输/工具/错误 | 改事件流或 MCP 工具前 |
| [docs/security.md](docs/security.md) | 威胁模型、凭据加密与主密钥、访问令牌、主机指纹 TOFU、监听边界、审计与秘密处理、数据目录保护 | 改动认证/凭据/审计，或考虑对外暴露前 |
| [docs/deployment.md](docs/deployment.md) | 构建依赖/脚本/产物、发版流水线与 CI 校验、启动参数 | 打包、发版、调整启动参数前 |
| [docs/deployment-runtime.md](docs/deployment-runtime.md) | 数据目录、备份、升级、运行时依赖、登录自启动、以系统服务运行、首次使用顺序 | 部署、迁移、配置自启动或系统服务前 |
| [docs/deployment-remote.md](docs/deployment-remote.md) | 远程部署拓扑 A–D（仅本机、SSH 隧道、HTTPS 反向代理、直接非回环） | 配置远程访问前 |
| [docs/development.md](docs/development.md) | 目录结构、本地开发、CI、前端设计系统（Calm UI）、前端数据流约定、代码改动→文档同步映射 | 动手改代码、改前端或补测试前 |
| [docs/conventions.md](docs/conventions.md) | 编码、测试、提交与协作、版本与发布、已知的坑 | 写代码、提交、发版前 |
| [docs/verification.md](docs/verification.md) | 当前验证状态、HTTP/MCP 冒烟覆盖、实时事件与界面验收结论、已知限制 | 评估质量、确认覆盖范围前 |
| [docs/verification-procedures.md](docs/verification-procedures.md) | 可重复验证命令、浏览器验收步骤、六平台构建、真实 SSH 验证设施 | 执行验证或端到端验收前 |

## 自进化协议 (v1)

### 会话开始

1. 读本文件（CANON）。
2. 按文档地图的「何时读」读取对应 `docs/` 文件；不要全量读。
3. 动手写代码前读 [docs/conventions.md](docs/conventions.md)；接口类改动先读 [docs/api.md](docs/api.md)；端到端/界面验收前先读 [docs/verification.md](docs/verification.md) 与 [docs/verification-procedures.md](docs/verification-procedures.md) 以及 [docs/development.md](docs/development.md) 的「前端设计系统（Calm UI）」。

### 任务结束自检

仅当发生显著变更时更新文档：

- 新增/删除模块或模块边界变化 → docs/architecture.md
- 新增/修改约定 → docs/conventions.md（前端实现约定 → docs/development.md）
- 设计原因变化 → 覆盖对应文档的现状描述，不追加历史
- 发现新的坑/隐式约束 → docs/conventions.md「已知的坑」或对应文档
- 文档条目的代码对象已不存在或内容过时 → 移除该条目
- 硬规则变化 → 本文件（需开发者确认）
- 接口/协议/安全/部署/验证行为变化 → 按 docs/development.md 的映射同步对应文档
- 代码行为或交付物变化 → 按 docs/conventions.md「版本与发布」推进版本（git 项目：更新 `core.Version`，由上一版本 tag 至 HEAD 的 git log 生成 `CHANGELOG.md` 新版本段落，与版本号同一提交后再打 `v<semver>` tag 并推送；`CHANGELOG.md` 平时不维护）。提醒开发者：推送 `v*` tag 会触发 `.github/workflows/release.yml` 发版。

不满足则不写。小 fix 不产生文档 churn。

### 写法规则

- 文档是项目当前状态的快照，只记代码表达不了的：当前设计的原因、约束、坑。
- 不留存历史、过时、冲突内容；不写「曾经是什么/为什么改」。
- 一个事实只存一处；本文件只放速览 + 硬规则 + 索引。
- 论断锚定代码路径（`path:行` 或模块名）；不复制代码细节。
- 预算：本文件 ≤150 行；单个 docs 文件 ≤200 行，超出则拆分并在本文件「文档地图」登记。
- 文档语言为简体中文；术语保留原文时就近补中文说明。

### 过时清理与冲突解决

- 过时清理：条目对应的代码对象已不存在、或内容已失效时立即移除；不留「已废弃」等历史标记。
- 冲突解决：文档与代码冲突时任何一方都不自动成为权威。按下方模板向开发者展示冲突点，共同确认哪边正确后再修正代码或文档；不得静默以一方覆盖另一方。

### 决策历史（默认禁用）

不使用 ADR 或类似机制记录历史决策。若认为项目确有必要记录决策历史，可向开发者提问一次，由开发者决定是否设立；仅在开发者明确要求时建立，否则不创建。

### 人工干预

- 开发者可随时修改任何文档；以开发者最新确认的版本为准。
- 更新自主度：常规文档更新与过时清理静默执行；硬规则变更与文档-代码冲突需开发者确认。
- 有疑问先问再写；开发者可回答「以后再补」→ 文档标注「待补充」，不编造。

### 冲突上报模板

发现文档-代码冲突时，按此格式上报，等待开发者裁决：

```text
冲突：<一句话描述>
文档出处：<文件#章节> 主张：<...>
代码出处：<path:行> 行为：<...>
原因：<为何不一致>
建议选项：<A / B / 其他>，待开发者选择
```
