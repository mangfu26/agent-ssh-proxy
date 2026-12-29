# 验证步骤与真实 SSH 设施

> 本文档记录可重复执行的验证命令、浏览器验收步骤、六平台构建与真实 SSH 验证设施。阅读时机：执行验证或端到端/界面验收前。验证结论与已知限制见 [verification.md](verification.md)；编码/测试约定见 [conventions.md](conventions.md)；端到端/界面视觉验收必须直接操作真实可见浏览器窗口完成（禁止无头浏览器、CDP 脚本或自动截图替代）。

## Go 与前端构建

```bash
go test ./... -count=1
go vet ./...
```

跨平台静态检查与测试编译：

```bash
GOOS=linux go vet ./...
GOOS=darwin go vet ./...
GOOS=linux go test -c -o /dev/null ./internal/autostart
GOOS=darwin go test -c -o /dev/null ./internal/autostart
```

PowerShell 中用 `$env:GOOS='linux'` 临时设置并随后 `Remove-Item Env:GOOS`；`-o` 需指向可写临时路径（Windows 上不能为 `/dev/null`）。

命令行只读动作：

```bash
go run ./cmd/agent-ssh-proxy --help
go run ./cmd/agent-ssh-proxy --version
go run ./cmd/agent-ssh-proxy --data-dir <已有数据目录> --print-token
```

```bash
cd web
npm ci
npm run build
```

## HTTP / MCP 冒烟

针对一个**独立数据目录**启动的服务（示例端口 18080）：

```bash
go run ./cmd/agent-ssh-proxy --listen 127.0.0.1:18080 --data-dir ./tests/ssh/data
```

另开终端：

```powershell
$env:ASP_URL = 'http://127.0.0.1:18080'
$env:ASP_TOKEN = '<测试服务令牌>'
node .\scripts\smoke.mjs
```

脚本使用 Node 原生 `fetch`，检查静态首页、健康检查、令牌、跨源拒绝、`GET /api/events` 的鉴权与事件流（无令牌/错误令牌返回 JSON 401、事件流响应头、REST 变更触发 `credential.created`/`host.created` 且不回显秘密、`Last-Event-ID` 补发、非法或陈旧游标返回 `resync`）、设置与自启动状态（`GET /api/autostart` 只读检查，绝不修改注册）、配置 CRUD、引用约束、审计，以及真实 MCP `initialize`、工具清单和 `hosts_list` 调用；结束时关闭事件流、删除自己创建的 Profile、主机和凭据，但保留审计。覆盖清单见 [verification.md](verification.md)「HTTP / MCP 冒烟覆盖」。

## 管理台外观与交互验收（直接操作可见浏览器）

通过真实可见的浏览器窗口完成：

1. 构建临时二进制并启动独立实例：`go build -o <临时目录>/agent-ssh-proxy.exe ./cmd/agent-ssh-proxy`，以 `--data-dir <临时目录>/data --listen 127.0.0.1:18080` 运行，从启动日志取 `#token=`。
2. 通过 HTTP API 预置凭据、主机、连接身份；需要列表分页、工作台或筛选场景时，用 HTTP API 与临时 SQLite 预置主机/凭据/连接身份、未关闭与已关闭终端、各状态任务（含示例输出文件）及审计记录（例如 3 主机、2 凭据、3 连接身份、2 个未关闭与 105 个已关闭终端、63 条任务、130 条审计），不连接真实 SSH。
3. 在可见的 Edge/Chromium 窗口打开 `http://127.0.0.1:18080/#token=<令牌>`，直接点击导航、主题“暗/亮”与动效胶囊、列头筛选、工具条筛选、连接身份浮层、弹窗与表单；逐页确认无 `h1`/`.page-header`/`.eyebrow`（可用 DevTools 查询 `document.querySelectorAll('h1, .page-header, .eyebrow').length`）、无原生 `<select>`（`document.querySelectorAll('select').length === 0`）、面板 `box-shadow: none`、可见 `.btn-primary` ≤1；检查任务/审计页表头 `ColumnFilter`、凭据工具条类型筛选（`AppSelect` compact，`aria-label="按类型筛选"`）与计数/清除筛选、主机卡片「N 个身份」浮层（按钮 `aria-haspopup="dialog"` / `aria-expanded` / `aria-controls`，浮层 `role="dialog"`、Teleport 到 body、`position: fixed`、`z-index: 100`，点击外部 / Esc 回焦 / resize / 页面滚动关闭，测试/终端/编辑/删除/添加身份前先关闭）、工具栏 `data-level` 阶梯、表格容器内横向滚动与吸顶表头、凭据/主机卡片网格列数（窄屏 1 列，`@container (min-width: 760px)` 2 列、`(min-width: 1200px)` 3 列）、筛选或刷新时的 `aria-busy` 与骨架（输出加载时 `OutputViewer` 的 7 条 `.skeleton-line`）；检查弹窗的 `role`/`aria-labelledby`/Esc 关闭与滚动解锁。
4. 调整视口或使用设备模拟切换 900×680、720×560（任务页）与 390×844（全部页面、任务详情与登录页），检查容器查询布局（含主机/凭据卡片网格折列与工具条不溢出）、无整页横向溢出、侧栏 52px 图标栏/屏外抽屉与顶栏降级级别；清除 `sessionStorage['agent-ssh-proxy.token']` 后重新加载 `#/connect`，用错误令牌与 `data-testid="login-token"`/`data-testid="login-submit"` 检查错误态与成功跳转；用 `#/tasks/<不存在ID>` 检查紧凑空态。
5. 结束后关闭标签页、停止临时服务，并删除临时数据目录与截图产物（不写入仓库）。

验收前必读 [development.md](development.md)「前端设计系统（Calm UI）」与 [verification.md](verification.md)。

## 六平台构建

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

脚本所需环境变量：

```text
ASP_URL、ASP_TOKEN
SSH_TEST_USER、SSH_TEST_PASSWORD、SSH_TEST_KEY_FILE
可选：SSH_TEST_HOST、SSH_TEST_PORT、SSH_SMOKE_DEADLINE_MS
```

脚本通过 HTTP API 驱动真实 Linux OpenSSH fixture，覆盖双认证、指纹确认、状态保持、非零退出、幂等、忙终端、中断、终端隔离、`exit` 后 unknown、10 终端上限与清理。它对独立测试实例运行，会保留审计与任务输出；启动步骤见 tests/ssh 的 README。完整覆盖清单见 [verification.md](verification.md)「HTTP / MCP 冒烟覆盖」与「当前状态」。

**当前未完成真实运行**：本机 Docker CLI 存在，但 Docker 引擎命名管道不存在，容器未构建、未启动。脚本与 fixture 入口通过语法检查，但这不算 SSH 功能验证。待 Docker 可用后按 README 在 Linux 容器上执行，并据实更新 [verification.md](verification.md)。

验证脚本失败时会输出 HTTP 状态与响应/远端输出；真实 SSH 脚本还受 `SSH_SMOKE_DEADLINE_MS`（默认 300000）全局超时保护。
