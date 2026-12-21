# AGENTS.md — 项目主入口

> 本文件是 AI Agent 与开发者进入本项目的**唯一文档入口**。保持轻量：只放项目说明、`docs/` 索引、文档自进化要求。具体内容一律在 `docs/`，不要在本文件展开细节。
> 面向人类的快速上手见 [README.md](README.md)；面向 Agent 的设计与契约见 `docs/`。

## 项目说明

**Agent SSH Proxy** 是面向 AI Agent 的 SSH 运维中间层：让 Agent 以受控、可审计的方式连接 Linux 主机执行排查/巡检/部署命令。

- 形态：单个跨平台 Go 二进制（Windows / Linux / macOS），内嵌中文 Web 管理台，运行时**无需** Go、Node.js 或系统 OpenSSH。
- 接入：Web 管理台（人类）+ MCP（Agent），共用同一服务内核。
- 核心能力：密码/私钥认证、凭据独立复用、每主机默认最多 10 个有状态终端（可配置）、异步命令任务、增量输出、完整审计、主机指纹确认、审批扩展点。
- 当前版本：`0.4.0`。模块名 `agent-ssh-proxy`，入口 `cmd/agent-ssh-proxy/`。
- 默认监听 `127.0.0.1:8080`；数据目录为系统标准配置目录下的 `agent-ssh-proxy`（Go `os.UserConfigDir`），可用 `--data-dir` 覆盖，见 [docs/deployment.md](docs/deployment.md)。

## docs/ 索引

| 文档 | 摘要 | 阅读时机 |
|---|---|---|
| [docs/architecture.md](docs/architecture.md) | 分层与模块、实体模型、终端/任务语义、审批扩展点、身份与部署边界 | 理解整体设计、改动架构或数据模型前 |
| [docs/protocol.md](docs/protocol.md) | SSH 持续 Shell 帧协议、启动握手、任务状态机、输出字节游标、unknown/截断语义 | 改动终端、任务调度、输出读取或中断逻辑前 |
| [docs/api.md](docs/api.md) | HTTP REST 与 MCP 工具契约、错误码、鉴权与同源规则 | 改动接口、新增工具或对接 Agent 前 |
| [docs/security.md](docs/security.md) | 凭据加密与主密钥、访问令牌、主机指纹信任、监听边界、审计与秘密不回显 | 改动认证/凭据/审计，或考虑对外暴露前 |
| [docs/deployment.md](docs/deployment.md) | 构建脚本、六平台产物、启动参数、数据目录与备份、远程部署拓扑 | 打包、部署、迁移或配置远程访问前 |
| [docs/development.md](docs/development.md) | 目录结构、本地开发、冒烟脚本、代码约定、Calm UI 设计系统、代码→文档同步映射 | 动手改代码、补测试、跑验证或执行端到端/界面验收前 |
| [docs/verification.md](docs/verification.md) | 当前验证状态、可重复检查命令、直接操作可见浏览器验收方法与结果、真实 SSH 验证设施、已知限制 | 执行端到端/界面视觉验收、评估质量、复现验证或确认未覆盖范围前 |

## 文档自进化要求

以下规则对**所有**贡献者（人类与 Agent）强制生效。

### 1. 文档与代码同步
需求、设计、代码任一发生变更时，必须**同一次改动内**同步更新对应文档，禁止文档落后于代码。改动代码后按 [docs/development.md](docs/development.md) 的「代码→文档」映射检查并更新受影响文档；若映射未覆盖，先补映射再更新。

### 2. 开发者决定优先（冲突不静默）
当文档与代码在逻辑/设计上冲突时：
- **禁止**静默处理；**禁止**默认优先文档；**禁止**默认优先代码。
- 必须明确列出：冲突的具体内容、冲突双方各自出处（`path:行` / 文档章节）、产生冲突的原因。
- 将冲突提交开发者裁决，协助其解决；在裁决前不要擅自把某一方改写为"正确"。

### 3. 不保留决策历史（无 ADR）
禁止 ADR（Architecture Decision Record，架构决策记录）或任何形式的决策/变更历史。文档只描述**当前**状态，永远保持最新；不记录"曾经是什么/为什么改"。验证类文档只写当前验证结论与可重复命令，不写变更日志。

例外：仓库根目录 [CHANGELOG.md](CHANGELOG.md) 是发版说明（Release notes）来源，按版本记录面向用户的变更摘要，不属于上述 `docs/` 决策/变更历史禁令范围；发版流程见 [docs/deployment.md](docs/deployment.md)。

### 4. 中文优先
文档使用简体中文。专业术语或翻译有歧义处可保留原文，但须在原文就近补充说明，格式示例：
- RBAC（Role-Based Access Control，基于角色的访问控制）
- PTY（pseudo-terminal，伪终端）
- TOFU（Trust On First Use，首次使用即信任）

### 5. 端到端视觉验收方式（强制）
端到端/界面视觉验证**必须直接操作真实可见的浏览器窗口完成**：逐页导航、真实点击与输入、切换主题/动效、调整视口并查看实际渲染。**禁止**用无头浏览器、CDP 脚本或自动截图替代验收。执行前必须阅读 [docs/verification.md](docs/verification.md) 与 [docs/development.md](docs/development.md) 的「前端设计系统（Calm UI）」。

### 冲突上报模板
发现文档-代码冲突时，按此格式上报，等待开发者裁决：
```
冲突：<一句话描述>
文档出处：<文件#章节> 主张：<...>
代码出处：<path:行> 行为：<...>
原因：<为何不一致>
建议选项：<A / B / 其他>，待开发者选择
```