# 当前验证状态

> 本文档记录仓库当前的验证结论、可重复执行的检查命令、真实 SSH 测试设施与已知未覆盖项。阅读时机：评估质量、复现结果、确认某项能力是否被验证前。这里只描述当前状态，不记录变更历史。

## 验证环境

- Windows amd64，Go 1.27.1，Node.js 24.18.0，npm 11.18.0。
- 构建脚本固定 `CGO_ENABLED=0`。
- 浏览器检查使用独立的 Microsoft Edge 无头实例，不复用个人浏览器会话。

## 当前状态

| 检查 | 状态 |
|---|---|
| `go test ./... -count=1` | 通过（`cmd`、`httpapi`、`mcpserver`、`secret`、`sshx`、`store`）。 |
| `go vet ./...` | 无诊断。 |
| `go test ./internal/sshx ./internal/store -count=3` | 三轮通过，无 flake。 |
| 六平台交叉编译（windows/linux/darwin × amd64/arm64） | 全部成功，产物为 `dist/<平台>-<架构>/agent-ssh-proxy[.exe]`。 |
| 产物命名校验（release 流水线步骤的本地等价逻辑） | 通过：正确命名接受；平台后缀、版本号后缀、空产物均拒绝。该步骤只在 tag 发版流水线执行，已在 GitHub 实际运行通过。 |
| 版本注入（`-ldflags -X agent-ssh-proxy/internal/core.Version=...`） | 通过：注入构建的启动横幅显示 `9.9.9-test`；不注入时显示 `core.Version` 的 `0.1.0`。 |
| CHANGELOG 版本段落提取（`release.yml` 的 awk 逻辑） | 通过：`0.1.0` 段落提取非空（15 行）；不存在的版本提取为空。 |
| GitHub Release 流水线整体 | 通过：`v0.1.0` 已在 GitHub 真实发版——tag 在 main 校验、版本一致性校验、CHANGELOG 段落提取、六平台构建（`--all`）、命名校验、逐平台 zip 内容校验、Release 创建全部通过；Release 正文为 CHANGELOG `0.1.0` 段落，附件为 6 个 `agent-ssh-proxy-<平台>-<架构>.zip`。 |
| `scripts/smoke.mjs` | 25 项检查通过。 |
| `scripts/ui-smoke.mjs` | 管理台 7 个页面、令牌 URL 清理、刷新保持认证、390px 窄屏、错误令牌、表单创建/编辑/删除均通过。 |
| 前端输出组件竞态检查（`scripts/race-check.mjs`，Playwright 路由 mock，13 项） | 通过，13/13。 |
| Go 服务入口测试 | 通过：回环地址判定、默认数据目录（`os.UserConfigDir` 拼接）、`--data-dir` 覆盖、令牌/主密钥复用、损坏秘密文件不被覆盖。 |
| 运行时设置（`GET/PUT /api/settings`） | 通过：真实进程端到端部分更新、范围校验 400 `invalid_settings`、审计旧→新、重启后持久化；浏览器表单交互 8/8（渲染、保存、回显、越界拦截、恢复默认）。 |
| 真实 Linux OpenSSH 端到端 | **未运行**：本机 Docker 引擎不可达。 |
| `go test -race` | **未运行**：环境无 cgo/gcc。 |

### HTTP / MCP 冒烟覆盖

`scripts/smoke.mjs` 的 25 项检查覆盖：

- 公开 `/healthz` 与内嵌首页；
- 缺少令牌、错误令牌、跨源 Origin 的拒绝；
- settings 报告终端上限 10；
- hosts、credentials、profiles、terminals、tasks、audit 列表返回数组；
- 主机、密码凭据、Profile 的创建；
- 凭据创建与列表不回显秘密；
- 仅更新凭据元数据、不重交秘密；
- 被 Profile 引用的凭据删除返回 409；
- 不存在的任务返回 404；
- 主机操作产生审计，审计不回显凭据秘密；
- MCP `initialize`、工具清单包含 SSH 操作、`hosts_list` 调用成功。

脚本创建的资源会在结束时删除；审计会保留，因此必须指向独立数据目录的实例。

### UI 冒烟覆盖

`scripts/ui-smoke.mjs` 检查：

- `#token=` 引导登录并从地址栏移除令牌；
- overview、hosts、credentials、terminals、tasks、audit、settings 七个页面可加载；
- 通过真实表单创建/编辑凭据，编辑时不回显密码；
- 创建主机与连接身份，刷新后仍保留；
- 通过确认对话框删除 Profile、主机、凭据；
- 刷新后仍保持认证；
- 390px 宽度下页面不横向溢出；
- 错误令牌回到登录页；
- 页面无未捕获异常，正常 UI 请求无 4xx/5xx。

截图默认写入 `dist/ui-check/`；截图中的测试主机是临时夹具，已清理。

### 前端输出组件竞态检查

脚本为 `scripts/race-check.mjs`（挂具源码在 `scripts/race-check/`），用 Playwright 路由 mock 驱动真实的输出组件与凭据对话框，13 项全部通过，不需要后端服务。覆盖：

- 任务快速切换时输出不混合、不出现空白；
- 任务完成后补读尾部输出；
- 大输出按分页读到末尾；
- 下载动作锁定当前任务；
- 私钥口令的清除语义。

### 运行时设置验证

对独立数据目录的真实进程验证过：

- `GET /api/settings` 返回实时值（默认 10/10/100）与新增 `task_output_limit_mib` 字段；
- `PUT /api/settings` 部分更新生效并返回完整视图；越界、类型错、空对象均返回 400 `invalid_settings` 且不落库、不写审计；
- 变更写入审计 `settings.updated`（旧值→新值）；
- 重启同数据目录后设置保持；
- Web 设置页表单：保存成功 toast、服务端实时值同步、刷新回显、越界输入前端拦截且不写服务端。

Go 测试另覆盖：settings 表默认行与迁移幂等、`ApplySettings` 后终端上限立即生效（调低后创建被拒）。

## 可重复执行的命令

### Go 与前端构建

```bash
go test ./... -count=1
go vet ./...
```

```bash
cd web
npm ci
npm run build
```

### HTTP / MCP 冒烟

先启动一个独立数据目录的服务（示例端口 18080）：

```bash
go run ./cmd/agent-ssh-proxy --listen 127.0.0.1:18080 --data-dir ./tests/ssh/data
```

另开终端：

```powershell
$env:ASP_URL = 'http://127.0.0.1:18080'
$env:ASP_TOKEN = '<测试服务令牌>'
node .\scripts\smoke.mjs
```

### UI 冒烟

```powershell
$env:ASP_URL = 'http://127.0.0.1:18080'
$env:ASP_TOKEN = '<测试服务令牌>'
$env:PLAYWRIGHT_MODULE = '<playwright-core 的 index.mjs 绝对路径>'
node .\scripts\ui-smoke.mjs
```

默认使用已安装的 Edge；可用 `BROWSER_EXECUTABLE` 指定独立 Chromium，用 `UI_ARTIFACTS` 指定截图目录。`playwright-core` 不是产品运行依赖。

### 前端输出组件竞态检查

```powershell
$env:PLAYWRIGHT_MODULE = '<playwright-core 的 index.mjs 绝对路径>'
node .\scripts\race-check.mjs
```

脚本自己启动挂具服务（默认 `http://127.0.0.1:5199/race-check.html`，可用 `RACE_CHECK_PORT` 改端口），所有 `/api` 请求由 Playwright 路由 mock，所以不需要先启动服务或构建前端。默认使用已安装的 Edge，可用 `BROWSER_EXECUTABLE` 指定独立 Chromium。13 项全通过时输出 `13/13 checks passed` 并以退出码 0 结束，任一失败输出 `FAILURES:` 清单并以退出码 1 结束。

### 六平台构建

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1 -AllPlatforms
```

```bash
bash scripts/build.sh --all
```

## 真实 SSH 验证设施

设施位于 [tests/ssh/README.md](../tests/ssh/README.md)：

- Alpine + OpenSSH 容器，专用账户 `agenttest`，启动时生成临时客户端密钥；
- 只绑定 `127.0.0.1`，默认映射端口 `12222`；
- 容器名使用 `agent-ssh-proxy-test-` 前缀；不读取用户 `~/.ssh`；
- 配套脚本 `scripts/ssh-smoke.mjs` 通过 HTTP API 驱动服务，检查：
  - 密码与私钥两种认证、错误密码拒绝；
  - 首次主机指纹确认、错误指纹拒绝、确认后成功；
  - 持续 Shell 的 `cd`/`export` 保持、中文输出、非零退出码；
  - 请求幂等、忙终端 409、Ctrl-C 中断后真实非零结束且终端可复用；
  - 不同终端环境隔离；
  - `exit` 后任务 `unknown`、服务仍存活；
  - 每主机 10 终端上限与资源清理。

脚本所需环境变量与启动步骤见 tests/ssh 的 README；它要求独立的数据目录，结束时保留审计和任务输出。

**当前未完成真实运行**：本机 Docker CLI 存在，但 Docker 引擎命名管道不存在，容器未构建、未启动。脚本与 fixture 入口通过语法检查，但这不算 SSH 功能验证。待 Docker 可用后按 README 在 Linux 容器上执行，并据实更新本节。

## 已知限制

- **`-race` 未运行**：环境无 cgo/gcc。并发正确性目前依赖重复测试、条件更新与代码审查，不等于 race detector 结论。
- **真实 OpenSSH 的 PTY 行为未实测**：本地测试使用进程内 SSH 服务器 + Git Bash/系统 Shell；解析器已覆盖 `\r\n` 哨兵形态，但未在真实 Linux sshd 上跑完整端到端。
- **非本机平台未运行**：其他五个平台只做了交叉编译，未在对应系统上启动或测试。
- **真实 SSH fixture 未启动**：Docker 不可用导致的覆盖缺口见上节。
- **容量限制**：任务列表默认最近 500 条；单任务输出上限默认 100 MiB（可配置）；没有全局存储配额、自动清理或历史分页。
- **输出上限的生效语义未做行为级验证**：「只对变更后提交的任务生效」由提交时捕获上限的代码路径保证，未用真实 SSH 生成超限输出实测。
- **空闲回收时序无自动化测试**：回收器 20 秒扫描、阈值分钟级，无快取注入手段；心跳/输出不计入活动由代码路径与审查保证。
- **默认数据目录未真机启动验证**：为避免向真实用户配置目录落盘，只用单测断言路径拼接与 `--data-dir` 覆盖；实际启动均显式指定临时目录。
- **UI 自动化依赖外部浏览器**：`playwright-core` 与 Edge/Chromium 不随产品分发，未安装时无法执行 UI 冒烟。
- **前端 13 项竞态检查不在 Go 测试内**：它依赖独立的 Playwright 路由 mock 检查，未随 CI 默认执行。

验证脚本失败时会输出 HTTP 状态与响应/远端输出；真实 SSH 脚本还受 `SSH_SMOKE_DEADLINE_MS`（默认 300000）全局超时保护。
