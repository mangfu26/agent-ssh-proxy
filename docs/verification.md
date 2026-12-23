# 当前验证状态

> 本文档记录仓库当前的验证结论、可重复执行的检查命令、真实 SSH 测试设施与已知未覆盖项。阅读时机：评估质量、复现结果、确认某项能力是否被验证前。这里只描述当前状态，不记录变更历史。

## 验证环境

- Windows amd64，Go 1.27.1，Node.js 24.18.0，npm 11.18.0。
- 构建脚本固定 `CGO_ENABLED=0`。
- 界面外观与交互验收通过直接操作真实可见的 Microsoft Edge 浏览器窗口完成（独立临时数据目录的服务实例与独立标签页）。

## 当前状态

| 检查 | 状态 |
|---|---|
| `go test ./... -count=1` | 通过（`cmd`、`autostart`、`events`、`httpapi`、`mcpserver`、`secret`、`sshx`、`store`）。 |
| `go vet ./...` | 无诊断。 |
| 事件中心、SSE 端点与管理台实时接入（`internal/events`、`GET /api/events`、`web/src/api/events.ts`） | Go 测试通过：序号/环形缓冲续传/慢订阅 lagged/resync/关闭唤醒、SSE 鉴权与同源/响应头/配置事件/`Last-Event-ID` 补发与 resync/心跳/并发断开退订、终端任务输出审计事件源。前端通过 `fetch` + `ReadableStream` 接入单例 SSE，页面去掉周期轮询；HTTP 冒烟（34 项）本次复跑通过；真实浏览器实时/重连检查已有通过记录（SSE 客户端与订阅模块未改动）。 |
| 跨平台 `go vet` 与 `internal/autostart` 测试编译（`GOOS=linux`、`GOOS=darwin`） | 通过：两个目标平台 `go vet ./...` 无诊断，`go test -c ./internal/autostart` 编译成功。 |
| `go build ./...` 与前端 `npm run build`（含 `vue-tsc --noEmit`） | 通过：本轮前端分页改动后重建 `internal/web/dist` 产物成功；Go 包由 `go test ./... -count=1` 编译并测试通过。 |
| 游标分页与任务统计（`internal/store/pagination_test.go`、`internal/httpapi/pagination_test.go`） | `go test ./... -count=1` 通过：任务/审计/终端分页与 `limit` 默认值/截断/错误码（`invalid_limit`、`invalid_cursor`、`invalid_scope`）、`before`/`before_id` 只取更旧记录、终端 `scope`、`SummarizeTasks` 与 `GET /api/tasks/summary`、`GET /api/terminals/{id}`。 |
| 历史分页、加载更多与概览统计（真实可见浏览器，独立数据目录实例） | 通过：任务首屏 50 条并连续「加载更早任务」至 133 条、审计 100→150、终端默认只加载 open 且勾选已关闭后 100→120、本终端任务 50→66、很旧的已关闭终端经 `?select=` 用单终端接口定位选中、任务详情只按 ID 读取终端、概览统计与最新 7 条准确；控制台无错误、无整页横向溢出；详见下文「历史分页与概览统计验收」。 |
| Calm UI 外观与交互验收（直接操作可见浏览器，独立实例） | 通过：7 页暗/亮主题逐页检查无 `h1`/`.page-header`/`.eyebrow`、无页面级标题与副标题；主题与动效切换及持久化、侧栏折叠与窄屏抽屉、Dialog 规格与 Esc 关闭、900×680 与 390×844 视口无整页横向溢出、登录页与任务详情空态正常，正常页面控制台无错误；详见下文「Calm UI 外观与交互验收」。 |
| 设置页全宽与响应式布局（直接操作可见浏览器，独立实例） | 通过：桌面宽屏（2400×1200）下工具栏与所有卡片铺满 `.app-content` 可用宽度，右侧无大片空白，无整页横向溢出或越界元素；900×680 与 390×844 视口响应式折为单列且无横向溢出；暗/亮主题与真实输入、保存、令牌揭示交互正常，控制台无错误；详见下文「设置页全宽与响应式验收」。 |
| 任务页分栏预览（直接操作可见浏览器，独立实例） | 通过：顶部为单行合并筛选工具栏（无可见字段标签的状态/主机/终端/限宽搜索 + 清除筛选 + 右侧操作组：进行中计数胶囊、「查看最新」开关、刷新、新建终端）；列表与预览约各占一半高度（1:1），预览内命令与输出约 2:3；命令面板底部只显示目的（未填写显示「未填写目的」）；「查看最新」默认开启，自动刷新新增任务时自动选中最新并滚回列表顶部，关闭或手动选择时保持旧选择；暗/亮主题、900×680 与 390×844 无整页横向溢出，控制台无错误；详见下文「任务页分栏预览验收」。 |
| `go test ./internal/sshx ./internal/store -count=3` | 三轮通过，无 flake。 |
| 六平台交叉编译（windows/linux/darwin × amd64/arm64） | 全部成功，产物为 `dist/<平台>-<架构>/agent-ssh-proxy[.exe]`。 |
| 产物命名校验（release 流水线步骤的本地等价逻辑） | 通过：正确命名接受；平台后缀、版本号后缀、空产物均拒绝。该步骤只在 tag 发版流水线执行，已在 GitHub 实际运行通过。 |
| 版本注入（`-ldflags -X agent-ssh-proxy/internal/core.Version=...`） | 通过：注入构建的启动横幅显示 `9.9.9-test`；不注入时启动横幅与 `/healthz` 显示 `core.Version` 的 `0.6.0`。`--version` 直接读取 `core.Version` 输出 `agent-ssh-proxy <版本>`。 |
| 命令行只读动作（临时构建二进制实测，不覆盖 `dist/` 产物） | 通过：`--help` 与 `-h` 在 stdout 输出中文双横线用法并退出 0；`--version` 输出 `agent-ssh-proxy 0.6.0` 退出 0 且不创建 `--data-dir`；`--print-token --data-dir <已有令牌目录>` 仅输出令牌一行、退出 0 且目录无新增/修改文件；缺失数据目录报中文错误退出 1 且不创建目录；未知参数输出中文前缀与用法退出 1。 |
| CHANGELOG 版本段落提取（`release.yml` 的 awk 逻辑） | 通过：`0.6.0` 段落提取非空并作为 Release 正文；不存在的版本提取为空。 |
| GitHub Release 流水线整体 | 通过：`v0.6.0` 已在 GitHub 真实发版（commit `69e2a89`，Release workflow #8 运行约 3m00s 成功）——tag 在 main 校验、版本一致性校验、CHANGELOG 段落提取、六平台构建（`--all`）、命名校验、逐平台 zip 内容校验、Release 创建全部通过；Release 正文为 CHANGELOG `0.6.0` 段落，附件为 6 个 `agent-ssh-proxy-<平台>-<架构>.zip`（均 `uploaded`，约 5.51–6.12 MB），`releases/latest` 指向 `v0.6.0`。 |
| `scripts/smoke.mjs` | 34 项检查通过（本次在独立数据目录实例上复跑通过），含 SSE 鉴权、事件流响应头、REST 变更触发事件、`Last-Event-ID` 补发与 `resync`。 |
| 管理台实时更新、重连与 `resync`（真实浏览器，独立数据目录实例） | 通过：REST 写入实时驱动主机、凭据、审计、设置页面更新与删除；设置草稿在外部更新时保持；未登录页面不连接 `/api/events`；服务重启后顶栏显示连接中断、自动重连恢复并经 `resync` 继续接收事件。 |
| Go 服务入口测试 | 通过：回环地址判定、默认数据目录（`os.UserConfigDir` 拼接）、`--data-dir` 覆盖、令牌/主密钥复用、损坏秘密文件不被覆盖；中文帮助（双横线参数名、不出现单横线误展示、`--help`/`-h` 输出到 stdout 且退出码 0）、未知参数中文提示与用法并非零退出、`--version`（输出含 `core.Version`、不产生文件、优先于 `--print-token`）、`--print-token`（精确输出已有令牌且不创建/修改文件、与 `--data-dir` 组合、缺失令牌或数据目录报错且不创建、损坏令牌报错且不覆盖、错误不回显令牌内容）、`explicitAutostartArgs` 忽略退出类参数。 |
| 运行时设置（`GET/PUT /api/settings`） | 通过：真实进程端到端部分更新、范围校验 400 `invalid_settings`、审计旧→新、重启后持久化；浏览器设置页表单交互（保存、回显、越界拦截、恢复默认）已有 8/8 记录；设置页全宽渲染与响应式布局见下文「设置页全宽与响应式验收」。 |
| 登录自启动（Windows 本机真实端到端） | 通过：独立数据目录实例 `PUT /api/autostart {"enabled":true}` → 只读检查 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 的 `AgentSshProxy` 值与渲染命令一致 → 用注册命令实际隐藏窗口拉起服务且 `/healthz` 存活 → 按端口定位 PID 精确清理 → `PUT {"enabled":false}` → 注册表值删除、无残留。 |
| 登录自启动（`go run` 临时二进制） | 通过：`go run` 实例 `GET /api/autostart` 返回 `200`、`supported: true`、`enabled: false`、`mechanism: windows-run-key`；`Enable` 拒绝临时目录可执行文件由 `internal/autostart` 单测覆盖（返回 `ErrTransientExe` 且不写注册）。 |
| 真实注销/重启后的登录自启动 | **未运行**：未执行真实注销或重启后由操作系统触发的登录自启动。 |
| macOS / Linux 真机自启动 | **未运行**：仅在对应 `GOOS` 下做了 `go vet` 与测试编译；真实 LaunchAgent / systemd 用户单元 / XDG autostart 未在真机运行。 |
| 自启动卡片 UI | 未纳入自动化冒烟：卡片已在 Windows 真实浏览器中手动视觉验证（渲染、开关往返、注册表写入与删除）。 |
| 真实 Linux OpenSSH 端到端 | **未运行**：本机 Docker 引擎不可达。 |
| `go test -race` | **未运行**：环境无 cgo/gcc。 |

### HTTP / MCP 冒烟覆盖

`scripts/smoke.mjs` 的 34 项检查覆盖：

- 公开 `/healthz` 与内嵌首页；
- 缺少令牌、错误令牌、跨源 Origin 的拒绝；
- `GET /api/events` 无令牌/错误令牌返回 JSON `401`；
- 事件流响应头（`text/event-stream`、`X-Accel-Buffering: no`）；
- REST 创建凭据/主机触发 `credential.created`/`host.created` 实时事件，凭据事件不回显密码，主机事件载荷与 Host 对象一致；
- `Last-Event-ID: 0` 补发缓冲事件；陈旧或非法 `Last-Event-ID` 返回 `resync` 及新游标；
- settings 报告终端上限 10；
- `GET /api/autostart` 返回 200 且含 `supported`、`enabled`、`mechanism`、`stale`（只读检查，不发送 `PUT`，不改动运行机器的真实注册）；
- hosts、credentials、profiles、terminals、tasks、audit 列表返回数组；
- 主机、密码凭据、Profile 的创建；
- 凭据创建与列表不回显秘密；
- 仅更新凭据元数据、不重交秘密；
- 被 Profile 引用的凭据删除返回 409；
- 不存在的任务返回 404；
- 主机操作产生审计，审计不回显凭据秘密；
- MCP `initialize`、工具清单包含 SSH 操作、`hosts_list` 调用成功。

脚本创建的资源会在结束时删除（并关闭事件流）；审计会保留，因此必须指向独立数据目录的实例。

### 实时事件（SSE）验证

Go 测试覆盖（`internal/events`、`internal/httpapi`、`internal/sshx`、`internal/store`）：

- 事件中心：序号从 1 单调递增与 payload 编码、环形缓冲续传窗口（含 `oldest-1` 边界、已淘汰与领先当前序号游标的 resync）、订阅与并发发布之间不丢不重、慢订阅者不阻塞发布并标记 `lagged`、并发订阅/退订/重复关闭、`Close` 唤醒订阅者与幂等、关闭后发布被丢弃；
- SSE 端点（`httptest.NewServer` 真实 HTTP 流）：无令牌/错误令牌返回 JSON `401`、跨源 Origin 返回 JSON `403`、响应头（`text/event-stream; charset=utf-8`、`Cache-Control: no-cache`、`Connection: keep-alive`、`X-Accel-Buffering: no`）、配置写触发 `host.created`/`credential.created`/`audit.created` 且不回显秘密、`Last-Event-ID` 补发、淘汰/非法/领先游标先发 `resync`、心跳注释帧（测试缩短间隔）、并发订阅与断开后订阅数归零；
- 事件源：指纹确认的 `host.updated`、终端创建/`running`/`idle`/`disconnected`/`terminal.deleted`、任务 `queued`/`running`/`succeeded`/`failed`/`rejected` 与幂等重放不重复广播、输出事件偏移连续且与输出文件逐字节一致（UTF-8 边界不切开字符、超过 32 KiB 切片、达到输出上限后不发虚假增量并携带 `output_truncated`）、`AddAudit` 成功写入后发布 `audit.created`（失败不发布且保持原错误）。

前端验证覆盖：

- 单例 SSE 客户端用 `fetch` + `ReadableStream` 读取 `/api/events`，解析跨块/CRLF/多行数据/心跳注释帧；重连带 `Last-Event-ID` 与指数退避；401 触发会话过期并停止重连；未登录不连接；`resync` 防抖后重新拉取当前页面 REST 快照；
- `scripts/smoke.mjs`（34 项）覆盖 SSE 鉴权 401、事件流响应头、REST 变更触发实时事件与秘密不回显、`Last-Event-ID` 补发、陈旧/非法游标 `resync`；
- 真实浏览器（独立数据目录实例）：REST 写入实时更新主机、凭据、审计与设置页面，删除事件移除条目，设置草稿不被外部事件覆盖；未登录页面不发起 `/api/events`；服务重启期间顶栏显示重连提示、服务恢复后自动重连并继续接收新事件。

说明：`subscriber_lagged` 的真实慢客户端场景由 Go 测试覆盖（有界队列溢出后发 `resync`），浏览器端未单独构造慢消费者复现。

### Calm UI 外观与交互验收（直接操作可见浏览器）

构建后二进制使用独立临时数据目录与 `127.0.0.1:18080` 启动，通过 HTTP API 预置 2 个凭据、3 台主机、3 个连接身份；用真实可见的 Microsoft Edge 窗口打开 `http://127.0.0.1:18080/#token=<令牌>`，直接点击导航、按钮、输入框、主题/动效胶囊与弹窗。

- `#token=` 引导登录后地址变为 `#/overview` 并移除地址栏令牌；默认 `data-theme="dark"`、`data-motion="full"`；暗色背景 `#0b0d11`、面板 `#12161d`。
- 桌面窗口下暗色与亮色各逐页点击 7 个页面（概览、主机、凭据、终端、任务、审计、设置）：`h1`/`.page-header`/`.eyebrow` 数量均为 0，无页面级标题与副标题；顶栏面包屑为当前页面名；页面顶部为紧凑工具条（筛选工具栏与窄屏工具条按需换行）；根元素无整页横向溢出；`.card`/`.panel`/`.stat-strip`/`.data-table` 计算样式 `box-shadow: none` 且无渐变；可见 `.btn-primary` 最多 1 个（审计页无 primary）；状态/计数/指纹均以文字加语义色胶囊显示。
- 主题胶囊点击“亮”后切换为 `data-theme="light"` 并写入 `localStorage['asp.theme']`；亮色背景为 `rgb(244, 246, 248)`、面板白色；7 个页面全部复查无标题/无溢出/无投影。
- 动效胶囊点击后 `data-motion="reduced"`、`localStorage['asp.motion']="reduced"`；再次点击恢复 `full`。
- 侧栏：桌面点击折叠后宽度 188px → 52px、`localStorage['asp.sidebar-collapsed']="1"`，点击展开恢复 188px；900px 视口自动显示 52px 图标栏；390px 视口显示汉堡按钮，打开 220px 抽屉后点击“主机”完成跳转并自动关闭抽屉。
- 弹窗：主机页“添加主机” `.modal-panel` 宽 392px（≤400px）、圆角 18px、模态投影、底栏按钮右对齐，打开时锁定 body 滚动，Esc 关闭后 `.modal-panel` 移除且滚动恢复；凭据页“新建凭据”切换私钥类型后 `textarea.key-area` 存在、含“私钥口令”的 `label.field` 内有 input、占位符保留，Esc 关闭。
- 视口：900×680 下概览、主机、设置、终端无整页横向溢出；390×844 下全部 7 个页面无整页横向溢出（主机卡片内连接身份表格仅在卡片内部横向滚动）。
- 登录页：清除 `sessionStorage['agent-ssh-proxy.token']` 后重新加载 `#/connect`，居中单卡宽 400px、圆角 16px，无 `h1`/`.page-header`/`.eyebrow`、无溢出；填写 `data-testid="login-token"` 并点击 `data-testid="login-submit"` 后返回 `#/overview` 且会话令牌恢复。
- 不存在的任务详情路由 `#/tasks/<不存在ID>`：面包屑为“任务详情”，无 `h1`/`.page-header`/`.eyebrow`、无溢出，显示“任务不存在”空态与“返回任务列表”；仅该路由的任务详情请求返回预期 404。
- 7 个正常页面及登录流程的控制台无错误；验收结束后关闭标签页、停止临时服务并删除临时数据目录，仓库不保留临时脚本或截图。

限制：终端页面以真实空态渲染（没有可连接的 SSH 目标，未生成真实终端与任务数据）；任务页以临时数据目录直接预置的示例终端与任务渲染，非真实 SSH 执行；设置页自启动开关未在本轮直接浏览器验收中操作。

### 设置页全宽与响应式验收（直接操作可见浏览器）

构建后二进制使用独立临时数据目录与 `127.0.0.1:18191` 启动，通过真实可见的 Microsoft Edge 窗口打开 `#token=` 链接完成登录，点击侧栏 `nav-settings` 导航到「设置与接入」，直接操作主题/动效胶囊、输入框、保存按钮与令牌揭示按钮，并用视口切换检查布局；验收结束后关闭标签页、停止临时服务并删除临时数据目录。

- 桌面宽屏（2400×1200）：`settings-view` 计算样式 `max-width: none`、`min-width: 0px`，宽 2170px（`.app-content` 内容区宽 2202px、左右内边距各 16px）；工具栏与各卡片右边缘 2374px 与应用内容区对齐，右侧无大片空白。服务状态/服务设置双栏宽 803px / 1355px，运行时设置三列各约 706px，服务设置只读网格两列各约 676px，底部双栏 1407px / 751px；卡片 `box-shadow: none`；无整页横向溢出、无元素超出内容区，页面无 `h1`/`.page-header`/`.eyebrow`，可见 `.btn-primary` 仅「保存修改」1 个。
- 暗/亮主题：点击主题胶囊切换到亮色后 `data-theme="light"` 并写入 `localStorage['asp.theme']`，亮色背景为 `rgb(244, 246, 248)`；暗/亮主题下宽屏布局、卡片对齐与比例一致。
- 900×680：侧栏为 52px 图标栏，内容区宽 814px，状态/服务设置与底部双栏折为单列（814px），运行时设置保持三列（各约 254px），只读设置保持两列（各约 406px）；页面自然滚动，无整页横向溢出、无元素越界。
- 390×844：窄屏侧栏为抽屉（未展开），所有卡片宽 360px，状态/服务设置、运行时设置、只读设置与底部双栏均折为单列；无整页横向溢出、无元素越界。
- 真实交互：点击「点击显示」后令牌区域从掩码切换为明文、徽标变为「已揭示」、按钮变为「隐藏」；将「空闲回收超时」输入改为 `15` 并点击「保存修改」出现「运行时设置已保存」提示且 `GET /api/settings` 返回 `15`，恢复为 `10` 并保存后 `GET /api/settings` 返回 `10`；动效胶囊点击后 `data-motion="reduced"`、`localStorage['asp.motion']="reduced"`，再次点击恢复 `full`；控制台无错误。

### 任务页分栏预览验收（直接操作可见浏览器）

使用独立临时数据目录实例（`127.0.0.1:18080`）与真实可见的 Microsoft Edge 窗口，任务数据由临时数据目录直接预置的 2 台示例主机、2 个示例终端与 10 条任务渲染（含成功、失败、结果未知与示例输出文件），非真实 SSH 执行。

- 顶部为单行合并筛选工具栏：`.tasks-view > .toolbar` 为 0 个、`.filter-bar` 为 1 个、任务页 `.field-label` 为 0 个；状态/主机/终端/搜索与右侧操作组（「进行中」计数胶囊、「查看最新」、刷新、新建终端）同一行，搜索框限宽 240px，筛选工具栏高 50px（控件 32px + 上下 8px 内边距），右侧操作组宽 242px 靠右；三个下拉框与搜索框的无障碍名称分别为「按状态筛选」「按主机筛选」「按终端筛选」「搜索任务」，含义由默认选项（全部状态/全部主机/全部终端）与搜索占位符表达；页面无 `h1`/`.page-header`/`.eyebrow`，可见 `.btn-primary` 仅为「新建终端」1 个。
- 桌面视口（1912×867）：页面固定视口高度工作区，无整页横向溢出；任务列表卡片 357px、预览区 355px（约 1:1）；预览区内命令面板 673px、输出 1009px（约 40% / 60%，高度均为 355px）；面板与输出区 `box-shadow: none`。
- 默认选中最新一条任务且恰有 1 个 `tr.task-row.selected`；单击另一条任务（如命令 `df -h / /var/log`）后命令面板显示完整命令，底部只显示 `目的：<目的>`（未填写目的时显示「未填写目的」，不再显示主机、终端与退出码），右侧 `OutputViewer` 展示对应输出（`.output-foot` 显示「输出已同步到底。」）。
- 筛选栏交互：通过「按状态筛选」选择「成功」后列表剩 8 行并出现「清除筛选」按钮（26px 高，与 32px 输入控件垂直居中对齐），右侧操作组保持靠右；点击「清除筛选」恢复 10 行、条件清空并回选最新任务，筛选栏保持 50px 高。
- 「查看最新」开关（`.tool-chip`，`aria-pressed`）：默认开启并带 `.active` 强调态；开启时手动点击非最新任务行会关闭开关并保留该手动选择；点击开关重新开启后立即选中最新任务并更新命令、输出与底部目的；直接写入一条进行中任务并点击合并工具栏的刷新后，右侧操作组显示「1 个进行中」胶囊且自动选中该最新任务；搜索 `new-task-11` 后列表只剩 1 行并选中它，点击「清除筛选」恢复列表并回选最新。
- 自动刷新跟随：直接写入 SQLite 新任务并重启独立服务触发 SSE 重连与 `resync`（非真实 SSH 任务事件）。关闭「查看最新」时，新增任务 11 出现在首行而选中与预览保持旧任务；重新开启后立即切到任务 11。开启「查看最新」时，先将任务列表滚到底部，再新增任务 12 并重启重连，自动选中任务 12、任务列表 `scrollTop` 回 0、命令/输出/底部目的全部切换，开关保持开启。
- 主题与视口：暗色与亮色主题切换正常（`data-theme` 切换、布局比例不变）；900×680 下筛选栏换行（高 90px）、操作组靠右，页面自然滚动、列表卡片最大高度 55vh（374px）、预览区为单列、命令面板最大高度 200px、输出区最小高度 320px，无整页横向溢出；390×844 下筛选栏换行（高 168px）、操作组占满整行靠右，无整页横向溢出（任务表格仅在卡片内部横向滚动），命令与输出上下堆叠；输出区「自动滚动」等 `.tool-chip` 胶囊在样式提升到 `base.css` 后外观正常；任务页刷新后控制台无错误。
- 验收后关闭标签页、停止临时服务并删除临时数据目录与截图产物。

### 历史分页与概览统计验收（直接操作可见浏览器）

使用临时数据目录预置 1 台主机、2 个未关闭终端、120 个已关闭终端、133 条任务（含 1 条位于首屏 50 条之外的进行中任务、1 条等待审批、24 小时内 3 条异常及 1 条超过 24 小时的失败任务）和 150 条审计，真实可见浏览器直接操作并检查网络请求、DOM、截图与 console：

- 任务页：首屏 `GET /api/tasks?limit=50` 只返回 50 行，底栏显示「已加载 50 条 · 每页 50 条」与「加载更早任务」；「2 个进行中」胶囊来自 `GET /api/tasks/summary`（包含首屏外的那条进行中任务）；连续点击加载更多为 100 行、133 行，达到末页后按钮消失，选中任务与「查看最新」状态保持；终端名称请求只取 `scope=open&limit=500` 与 `scope=closed&limit=100`，下拉中显示已关闭终端名称与主机；无整页横向溢出。
- 审计页：首屏 100 行与底栏「显示 100 条 · 已加载 100 条 · 每页 100 条」；点击「加载更早审计」发出 `before_id` 请求追加至 150 行，末页后按钮消失。
- 终端页：默认只发出 open 请求（2 个会话语义），不请求已关闭；选中终端后本终端任务首屏 50 条，点击「加载更早任务」追加至 66 条；勾选「显示已关闭」后加载首屏 100 条并显示「已加载 100 个已关闭终端 · 每页 100 个」，点击「加载更早的已关闭终端」追加至 120 个并显示「已全部加载」，面板底部固定栏不遮挡列表滚动。
- 新开 `#/terminals?select=term_closed_120`（不在已关闭首页的旧终端）：调用 `GET /api/terminals/term_closed_120` 后自动勾选「显示已关闭」并选中该终端，列表合并去重为 102→103 项（open 2 + closed 首页 100 + 目标 1），底部仍可继续加载。
- 任务详情：新开 `#/tasks/<id>` 只请求 `GET /api/terminals/{id}`（不再拉取终端列表），正确展示已关闭终端的名称与状态。
- 概览：并行加载 5 个接口，统计条显示活跃终端 2、进行中任务 2（含 1 个等待审批提示）、24h 异常任务 3，近期任务恰为 7 行。
- 限制：本轮浏览器验收使用桌面默认视口与暗色主题，未另测窄屏与亮色下新增底栏的布局；任务事件到达时的 summary 合并刷新未通过构造真实 SSE `task.created`/`task.updated` 事件实测（预置数据为静态记录）。

### 运行时设置验证

对独立数据目录的真实进程验证过：

- `GET /api/settings` 返回实时值（默认 10/10/100）与新增 `task_output_limit_mib` 字段；
- `PUT /api/settings` 部分更新生效并返回完整视图；越界、类型错、空对象均返回 400 `invalid_settings` 且不落库、不写审计；
- 变更写入审计 `settings.updated`（旧值→新值）；
- 重启同数据目录后设置保持；
- Web 设置页表单：保存成功 toast、服务端实时值同步、刷新回显、越界输入前端拦截且不写服务端。

Go 测试另覆盖：settings 表默认行与迁移幂等、`ApplySettings` 后终端上限立即生效（调低后创建被拒）。

### 自启动验证

Windows 本机真实端到端（独立数据目录与独立端口实例，不触碰真实 Run 键的其它值）：

- `PUT /api/autostart {"enabled":true}` 成功；只读查询 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 的 `AgentSshProxy` 值与 API 返回的 `command` 一致，格式为 `powershell.exe -NoProfile -NonInteractive -WindowStyle Hidden -Command "Start-Process -FilePath '...' ... -WindowStyle Hidden"`；
- 以注册命令实际隐藏窗口启动服务，`/healthz` 返回存活；按监听端口找到 PID 精确停止；
- `PUT /api/autostart {"enabled":false}` 后注册表值被删除，无残留进程、无残留临时数据目录；
- 审计记录 `autostart.enabled` / `autostart.disabled` 由单测覆盖（含 `--allow-remote` 持久化警告与失败不写审计）。

Go 测试覆盖：各平台命令渲染确定性、`stale` 判定与重新开启覆盖修复、临时目录可执行文件拒绝注册、Windows 测试注册表键往返（注入独立测试键，不写真实 Run 键）、Linux systemd/XDG 双位置检查与回退、macOS plist 解析与畸形视为未开启；HTTP 层覆盖 GET 形状、无控制器降级、PUT 校验、错误码映射、鉴权与同源。

前端 `npm run build`（含 `vue-tsc --noEmit`）通过。

Windows 本机真实浏览器（Edge）视觉验证：设置页「自启动」卡片正常渲染（机制说明、命令展示、复制按钮）；点击开关开启后复选框变为选中、真实 Run 键写入与 `current_command` 一致；再点击关闭后复选框回到未选中、Run 键值删除，无残留。自启动卡片交互没有自动化回归脚本。

## 可重复执行的命令

### Go 与前端构建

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

### 管理台外观与交互验收（直接操作可见浏览器）

通过真实可见的浏览器窗口完成：

1. 构建临时二进制并启动独立实例：`go build -o <临时目录>/agent-ssh-proxy.exe ./cmd/agent-ssh-proxy`，以 `--data-dir <临时目录>/data --listen 127.0.0.1:18080` 运行，从启动日志取 `#token=`。
2. 通过 HTTP API 预置凭据、主机、连接身份（需要主机/凭据数据时）。
3. 在可见的 Edge/Chromium 窗口打开 `http://127.0.0.1:18080/#token=<令牌>`，直接点击页面导航、主题“暗/亮”与动效胶囊、侧栏折叠、弹窗与表单；逐页确认没有页面级标题/副标题（可在页面标签页的 DevTools 控制台用 `document.querySelectorAll('h1, .page-header, .eyebrow').length` 辅助确认），并调整窗口或使用设备模拟切换 900×680、390×844 检查横向溢出与抽屉导航。
4. 检查登录页时，可清除 `sessionStorage['agent-ssh-proxy.token']` 后重新加载 `#/connect`，再用 `data-testid="login-token"` 与 `data-testid="login-submit"` 重新登录；不存在的任务详情用 `#/tasks/<不存在ID>` 检查空态。
5. 结束后关闭标签页、停止临时服务，并删除临时数据目录与截图产物（不写入仓库）。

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
- **非本机平台未运行**：其他五个平台只做了交叉编译，未在对应系统上启动或测试。自启动在 macOS 与 Linux 上只有交叉编译与测试编译结论，真实 LaunchAgent、systemd 用户单元与 XDG autostart 未在真机验证。
- **登录自启动的真实登录触发未验证**：Windows 上已验证注册值、注册命令能拉起服务与关闭清理，但没有注销/重启后由操作系统触发登录自启动的实测；macOS LaunchAgent 未验证下次登录生效。
- **自启动卡片 UI 未做自动化冒烟**：卡片已在 Windows 真实浏览器中手动视觉验证（渲染、开关往返、注册表写入与删除），其它平台浏览器未验证。
- **真实 SSH fixture 未启动**：Docker 不可用导致的覆盖缺口见上节。
- **容量与分页**：任务/审计/终端历史支持只读游标分页：`GET /api/tasks` 默认 500、最大 1000（`before`）；`GET /api/audit` 默认 100、最大 1000（`before_id`）；`GET /api/terminals` 默认 100、最大 500（`scope=all|open|closed` 与 `before`）；`GET /api/tasks/summary` 提供轻量统计。管理台按首屏页大小显式「加载更多」（任务 50、审计 50/100/200、终端 open 500 / closed 100、本终端任务 50、概览最新 7 条）；文本搜索仅覆盖已加载记录，任务状态/主机/终端筛选与审计主机筛选作为服务端查询参数参与分页、不预取全量；SSE 合并本地上限任务 500 条、审计 1000 条，因上限截断旧记录时同步分页游标并恢复「加载更多」。仍没有全局存储配额、自动清理或归档；MCP `terminals_list` 仍无分页并返回全量；单任务输出上限默认 100 MiB（可配置）。
- **输出上限的生效语义未做行为级验证**：「只对变更后提交的任务生效」由提交时捕获上限的代码路径保证，未用真实 SSH 生成超限输出实测。
- **空闲回收时序无自动化测试**：回收器 20 秒扫描、阈值分钟级，无快取注入手段；心跳/输出不计入活动由代码路径与审查保证。
- **默认数据目录未真机启动验证**：为避免向真实用户配置目录落盘，只用单测断言路径拼接与 `--data-dir` 覆盖；实际启动均显式指定临时目录。
- **真实慢订阅者（`subscriber_lagged`）的浏览器侧场景未单独复现**：Go 测试覆盖有界队列溢出后发送 `resync`；真实浏览器验证覆盖了服务重启后的陈旧游标 `resync` 与自动重连，未用真实慢消费者触发队列溢出。
- **界面验证没有自动化回归脚本**：外观与交互验收通过直接操作真实可见浏览器完成；表单创建/编辑/删除与输出/SSE 竞态没有自动化回归脚本。

验证脚本失败时会输出 HTTP 状态与响应/远端输出；真实 SSH 脚本还受 `SSH_SMOKE_DEADLINE_MS`（默认 300000）全局超时保护。
