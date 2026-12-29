# 当前验证状态

> 本文档记录仓库当前的验证结论、覆盖范围与已知未覆盖项。阅读时机：评估质量、确认某项能力是否被验证前。可重复执行的验证命令、浏览器验收步骤与真实 SSH 验证设施见 [verification-procedures.md](verification-procedures.md)。这里只描述当前状态，不记录变更历史。

## 验证环境

- Windows amd64，Go 1.27.1，Node.js 24.18.0，npm 11.18.0。
- 构建脚本固定 `CGO_ENABLED=0`。
- 界面外观与交互验收通过直接操作真实可见的 Microsoft Edge 浏览器窗口完成（临时构建二进制、独立临时数据目录的服务实例与独立标签页）。管理台验证使用 `127.0.0.1:18080` 实例，通过 HTTP API 与 SQLite 预置数据：3 台主机、2 个凭据、3 个连接身份、2 个未关闭终端与 105 个已关闭终端、63 条任务（含 running / queued / awaiting_approval / unknown / failed / succeeded / cancelled，部分带示例输出文件）与 130 条审计；非真实 SSH 执行。验证期间服务重启一次，部分终端/任务状态由服务端恢复为 `disconnected` / `unknown`（服务端真实恢复行为，布局与交互验证仍有效）。验证结束后关闭标签页、停止临时服务并删除临时数据目录。主机页（卡片网格与连接身份浮层）与凭据页（卡片网格与工具条类型筛选）在独立临时实例上另以真实可见 Edge 窗口复核（3 台主机、2 个凭据、3 个连接身份，另临时补充/删除连接身份与主机用于滚动、SSE 与删除关闭场景），见下文。

## 当前状态

| 检查 | 状态 |
|---|---|
| `go test ./... -count=1` | 通过（`cmd`、`autostart`、`events`、`httpapi`、`mcpserver`、`secret`、`sshx`、`store`）。 |
| `go vet ./...` | 无诊断。 |
| 事件中心、SSE 端点与管理台实时接入（`internal/events`、`GET /api/events`、`web/src/api/events.ts`） | Go 测试通过：序号/环形缓冲续传/慢订阅 lagged/resync/关闭唤醒、SSE 鉴权与同源/响应头/配置事件/`Last-Event-ID` 补发与 resync/心跳/并发断开退订、终端任务输出审计事件源。前端通过 `fetch` + `ReadableStream` 接入单例 SSE，页面不使用周期轮询；HTTP 冒烟（34 项）在独立数据目录实例上复跑通过；真实浏览器实时/重连检查沿用既有通过记录（SSE 客户端与订阅模块未改动）。 |
| 跨平台 `go vet` 与 `internal/autostart` 测试编译（`GOOS=linux`、`GOOS=darwin`） | 通过：两个目标平台 `go vet ./...` 无诊断，`go test -c ./internal/autostart` 编译成功。 |
| `go build ./...` 与前端 `npm run build`（含 `vue-tsc --noEmit`） | 通过：`cd web && npm run build`（`vue-tsc --noEmit` + Vite 构建）成功并更新 `internal/web/dist`；`go test ./... -count=1` 编译并测试全部包通过，`go vet ./...` 无诊断。 |
| 游标分页与任务统计（`internal/store/pagination_test.go`、`internal/httpapi/pagination_test.go`） | `go test ./... -count=1` 通过：任务/审计/终端分页与 `limit` 默认值/截断/错误码（`invalid_limit`、`invalid_cursor`、`invalid_scope`）、`before`/`before_id` 只取更旧记录、终端 `scope`、`SummarizeTasks` 与 `GET /api/tasks/summary`、`GET /api/terminals/{id}`。 |
| 历史分页、加载更多与筛选（真实可见浏览器，独立数据目录实例） | 通过（任务 / 审计 / 终端部分）：任务首屏 50 条，在 63 条预置数据下点击「加载更早任务」追加至 63 条后按钮消失；任务状态列头筛选得 7 行并可清除；审计 100→130 条，主机列头筛选得 32 行；终端勾选「显示已关闭」为 102 项（2 open + 100 closed），加载更多至 105 项并显示「已全部加载」。凭据页工具条类型筛选与搜索的过滤、清除已在真实浏览器验证（见下文「管理台 Calm UI 与交互验收」）。 |
| Calm UI 外观与交互验收（直接操作可见浏览器，独立实例） | 通过：概览、任务、终端、审计、设置、任务详情与登录页无 `h1`/`.page-header`/`.eyebrow`、无页面级标题与副标题；暗色与亮色主题的背景/面板/强调色令牌已核对；面板无投影、每页可见 `.btn-primary` ≤1、弹窗规格与 Esc 关闭、骨架与输出骨架条、列头筛选、登录页与任务详情空态正常；900×680、720×560（任务页）与 390×844 视口无整页横向溢出。主机页（卡片网格 + 连接身份浮层）与凭据页（卡片网格 + 工具条类型筛选）已在真实可见 Edge 窗口中复核，详见下文「管理台 Calm UI 与交互验收」与「响应式与容器查询验收」。 |
| 自定义下拉选择器（直接操作可见浏览器，独立实例） | 通过（`AppSelect` 组件与已覆盖页面）：原生 `<select>` 全部替换为 `AppSelect`（`web/src` 模板无 `<select>`/`<option>`/`<optgroup>`；本次源码、构建与运行页面复核均无原生 select，`select` 数为 0）；表头列筛选、审计表脚「每页条数」、连接身份弹窗「凭据」、新建终端「连接身份」（按主机分组）与凭据工具条类型筛选均渲染自定义 `role="listbox"` 弹层（Teleport 到 body、`position: fixed`、`z-index: 100`、`--shadow-float`、暗/亮令牌正确）；选项强调色选中态 + Check、键盘 ArrowUp/Down/Home/End/Enter/Space/Escape/Tab、内部滚动、Esc 不连带关闭模态、筛选与分页行为（含数值型 `limit`）正常；凭据工具条类型筛选在真实浏览器验证了打开、选项与清除。详见下文「下拉选择器验收」。 |
| 设置页全宽与响应式布局（直接操作可见浏览器，独立实例） | 通过：1912×867 下 `.settings-view` 宽 1682px、全宽卡片 621/1049/1682px 且无 `max-width`；状态/服务设置、运行时、只读与底部区域列数正确；容器查询在 900×680 与 390×844 下按断点折叠（390×844 全部单列）且无横向溢出；令牌揭示与运行时保存/校验/恢复通过；详见下文「管理台 Calm UI 与交互验收」。 |
| 任务页分栏预览与列头筛选（直接操作可见浏览器，独立实例） | 通过：桌面列表卡与预览区约 1:1（380/379px），预览内命令与输出约 2:3（673/1009px），命令面板底部只显示目的；筛选位于主机/终端/状态列头（3 个 `ColumnFilter`），顶部仅跨列搜索与操作组；键盘 Enter 选中第二行切换预览并关闭「查看最新」；容器 ≤760px 下页面自然滚动、命令/输出上下堆叠；详见下文「管理台 Calm UI 与交互验收」。 |
| `go test ./internal/sshx ./internal/store -count=3` | 三轮通过，无 flake。 |
| 六平台交叉编译（windows/linux/darwin × amd64/arm64） | 通过：`v0.7.0` 发版流水线在 GitHub 上实际完成六平台构建，产物为 `dist/<平台>-<架构>/agent-ssh-proxy[.exe]`（`--all`）。 |
| 产物命名校验（release 流水线步骤的本地等价逻辑） | 通过：正确命名接受；平台后缀、版本号后缀、空产物均拒绝。该步骤只在 tag 发版流水线执行，已在 GitHub 实际运行通过。 |
| 版本注入（`-ldflags -X agent-ssh-proxy/internal/core.Version=...`） | 通过：注入构建的启动横幅显示测试版本值；不注入时启动横幅与 `/healthz` 显示 `core.Version` 的当前值。`--version` 直接读取 `core.Version` 输出 `agent-ssh-proxy <版本>`。 |
| 命令行只读动作（临时构建二进制实测，不覆盖 `dist/` 产物） | 通过：`--help` 与 `-h` 在 stdout 输出中文双横线用法并退出 0；`--version` 输出 `agent-ssh-proxy <版本>` 退出 0 且不创建 `--data-dir`；`--print-token --data-dir <已有令牌目录>` 仅输出令牌一行、退出 0 且目录无新增/修改文件；缺失数据目录报中文错误退出 1 且不创建目录；未知参数输出中文前缀与用法退出 1。 |
| CHANGELOG 版本段落提取（`release.yml` 的 awk 逻辑） | 通过：`0.7.0` 段落提取非空并作为 `v0.7.0` Release 正文；不存在的版本提取为空。 |
| GitHub Release 流水线整体 | 通过：`v0.7.0` 已在 GitHub 真实发版（tag `v0.7.0`，提交 `f2791af`，Release workflow run `52220072663` 约 3m02s 成功）——tag 在 main 校验、版本一致性校验（`core.Version` = tag 版本）、CHANGELOG 段落提取、六平台构建（`--all`）、命名校验、逐平台 zip、Release 创建全部通过；Release 正文为 CHANGELOG `0.7.0` 段落，附件为 6 个 `agent-ssh-proxy-<平台>-<架构>.zip`（均 `uploaded`，约 5.52–6.13 MB），`releases/latest` 指向 `v0.7.0`。 |
| `scripts/smoke.mjs` | 34/34 项检查通过（独立数据目录实例，端口 18081），含 SSE 鉴权、事件流响应头、REST 变更触发事件、`Last-Event-ID` 补发与 `resync`、CRUD、引用约束、审计与 MCP。 |
| 管理台实时更新、重连与 `resync`（真实浏览器，独立数据目录实例） | 通过：REST 写入实时驱动主机、凭据、审计、设置页面更新与删除；设置草稿在外部更新时保持；未登录页面不连接 `/api/events`；服务重启后顶栏显示连接中断、自动重连恢复并经 `resync` 继续接收事件。 |
| Go 服务入口测试 | 通过：回环地址判定、默认数据目录（`os.UserConfigDir` 拼接）、`--data-dir` 覆盖、令牌/主密钥复用、损坏秘密文件不被覆盖；中文帮助（双横线参数名、不出现单横线误展示、`--help`/`-h` 输出到 stdout 且退出码 0）、未知参数中文提示与用法并非零退出、`--version`（输出含 `core.Version`、不产生文件、优先于 `--print-token`）、`--print-token`（精确输出已有令牌且不创建/修改文件、与 `--data-dir` 组合、缺失令牌或数据目录报错且不创建、损坏令牌报错且不覆盖、错误不回显令牌内容）、`explicitAutostartArgs` 忽略退出类参数。 |
| 运行时设置（`GET/PUT /api/settings`） | 通过：真实进程端到端部分更新、范围校验 400 `invalid_settings`、审计旧→新、重启后持久化；浏览器设置页表单交互（保存 15 → API `idle_timeout_minutes=15`、输入 0 行内报错且不落库、恢复 10 保存）与全宽布局见下文「管理台 Calm UI 与交互验收」。 |
| 登录自启动（Windows 本机真实端到端） | 通过：独立数据目录实例 `PUT /api/autostart {"enabled":true}` → 只读检查 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 的 `AgentSshProxy` 值与渲染命令一致 → 用注册命令实际隐藏窗口拉起服务且 `/healthz` 存活 → 按端口定位 PID 精确清理 → `PUT {"enabled":false}` → 注册表值删除、无残留。 |
| 登录自启动（`go run` 临时二进制） | 通过：`go run` 实例 `GET /api/autostart` 返回 `200`、`supported: true`、`enabled: false`、`mechanism: windows-run-key`；`Enable` 拒绝临时目录可执行文件由 `internal/autostart` 单测覆盖（返回 `ErrTransientExe` 且不写注册）。 |
| 真实注销/重启后的登录自启动 | **未运行**：未执行真实注销或重启后由操作系统触发的登录自启动。 |
| macOS / Linux 真机自启动 | **未运行**：仅在对应 `GOOS` 下做了 `go vet` 与测试编译；真实 LaunchAgent / systemd 用户单元 / XDG autostart 未在真机运行。 |
| 自启动卡片 UI | 未纳入自动化冒烟：卡片已在 Windows 真实浏览器中手动视觉验证（渲染、开关往返、注册表写入与删除）；重构后复核卡片渲染、机制说明与命令可复制（未切换真实 Run 键），见下文「管理台 Calm UI 与交互验收」。 |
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

脚本创建的资源会在结束时删除（并关闭事件流）；审计会保留，因此必须指向独立数据目录的实例。执行命令见 [verification-procedures.md](verification-procedures.md)。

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

### 管理台 Calm UI 与交互验收（直接操作可见浏览器）

使用临时构建二进制、独立临时数据目录与 `127.0.0.1:18080` 实例，真实可见的 Microsoft Edge 窗口打开 `#token=` 链接登录；通过 HTTP API 与 SQLite 预置 3 台主机、2 个凭据、3 个连接身份、2 个未关闭终端与 105 个已关闭终端、63 条任务（含 running / queued / awaiting_approval / unknown / failed / succeeded / cancelled，部分带示例输出文件）与 130 条审计；非真实 SSH 执行。验证期间服务重启一次，部分终端/任务状态由服务端恢复为 `disconnected` / `unknown`（真实恢复行为，布局与交互验证仍有效）。验收结束后关闭标签页、停止临时服务并删除临时数据目录。

- 主题与令牌：暗色 `data-theme="dark"` 背景 `rgb(11, 13, 17)`、面板 `rgb(18, 22, 29)`、`--accent #e3a65b`；亮色背景 `rgb(244, 246, 248)`、面板白色、`--accent #a96618`；顶栏主题胶囊可切换并写入 `localStorage['asp.theme']`；动效胶囊切换 `data-motion` 并持久化（既有记录保持）。全页无 `h1`/`.page-header`/`.eyebrow`；页面内面板、表格、统计条计算样式 `box-shadow: none`；可见 `.btn-primary` 每页 ≤1（审计页与概览页 0；设置「保存修改」、任务「新建终端」、凭据「新建凭据」、主机「添加主机」、终端「新建终端」、登录「连接并进入控制台」、任务详情空态「返回任务列表」各 1）。
- 侧栏与顶栏：侧栏品牌只显示琥珀终端图标与名称「Agent SSH Proxy」，没有副标题行；底部只保留审计/令牌说明，不重复显示在线状态（连接状态只在顶栏状态胶囊显示）；收起/展开按钮位于顶栏左侧，点击后侧栏宽度、网格列宽与内部文字/说明以 160ms `--ease` 过渡在 188px ↔ 52px 间切换（`transition` 计算样式已核对），`aria-label`/`title` 在「折叠导航 / 展开导航」间切换并写入 `localStorage['asp.sidebar-collapsed']`（1912×867 实测）。
- 弹窗：凭据页「新建凭据」`.modal-panel` 宽 400px（≤400px）、圆角 18px、`role="dialog"`、`aria-labelledby` 解析到标题「新建凭据」、打开时锁定 body 滚动、焦点进入弹窗；切换私钥类型后存在 `textarea.key-area`、含「私钥口令」的 `label.field` 内有 input、占位符「-----BEGIN OPENSSH PRIVATE KEY-----」与名称占位符「例如：生产机 root 密码」存在；Esc 后弹窗从 DOM 移除并解锁滚动。终端「关闭终端」确认弹窗宽约 359px、圆角 18px，按钮为「取消」ghost 与「关闭终端」`.btn-danger-solid`。Toast 自动消失 2600ms（代码与交互确认）。
- 任务页：顶部无 `.tasks-bar select`，筛选位于表头 3 个 `ColumnFilter`（`按主机筛选`、`按终端筛选`、`按状态筛选`，可访问名称保留），8 列全部可见、表头吸顶、首屏 50 行，表脚显示「已加载 50 条 · 每页 50 条」与「加载更早任务」；点击加载更多后为 63 行且按钮消失；状态列头选择 `failed` 后为 7 行并出现「清除筛选」、列表 `aria-busy="true"`，清除后恢复 50 行；主机列头筛选后为 1 行，终端选项由合并的 103 个收窄为 52 个（仅该主机与全部）；任务行 `tr.task-row` 带 `tabindex="0"` 与 `aria-selected`，键盘 Enter 选中第二行后命令预览切到 `df -h / /var/log` 且「查看最新」`aria-pressed="false"`；列表卡 380px、预览区 379px（约 1:1），预览内命令 673px、输出 1009px（约 2:3），命令文本、目的「目的：每日备份」与输出脚「输出已同步到底。」正常。筛选加载时 `aria-busy="true"`，`OutputViewer` 在输出加载中显示 7 条 `.skeleton-line` 骨架条，随后内容加载完成。
- 审计页：顶部只有搜索（`aria-label="搜索审计"`）、条件显示的「清除筛选」、只读 `pill muted` 与刷新，无工具条下拉；「主机」列头为 `ColumnFilter`（`按主机筛选`）；按主机筛选后为 32 行、出现「清除筛选」且表脚更新；每页条数选择位于表脚右侧（`aria-label="每页条数"`，默认 100），点击「加载更早审计」由 100 行增至 130 行且按钮消失；表格内部双向滚动（900 与 390 宽度下横向滚动发生在表格内部）、表头吸顶；类型胶囊：普通事件 muted、成功 ok、失败 danger、等待审批 accent；表脚显示「显示 100 条 · 已加载 100 条」与「每页 100 条」「加载更早审计」。
- 凭据页：通过（真实可见 Edge 窗口，1912×914 / 1000×800 / 720×560 / 390×844 / 380×800）：1912 下 `.cred-list` 3 列（卡片 556px、间距 12px、无横向溢出），1000 下 2 列（384px），720 / 390 下 1 列（508 / 370px）；2 张凭据卡渲染名称、EyeOff +「秘密已隐藏」、类型胶囊（密码 muted / 私钥 solid）、shortId(12) + 复制、相对/绝对时间与编辑/删除按钮，卡片内无横向溢出；初始骨架观察到 6 张同形卡片按同一网格排列。工具条类型筛选为 `AppSelect` compact（`aria-label="按类型筛选"`，全部类型 / 密码 / 私钥）：选择「私钥」剩 1 张并出现「清除筛选」，清除后恢复 2 张与「全部类型」；搜索无结果显示紧凑空态与「清除筛选」，点击后恢复；工具栏 720 降到 L3（隐藏计数、刷新收为图标），390 降到 L4（换行、操作组独占一行靠右），380（内容宽 360px）L4 下类型筛选保持可见且工具栏 `scrollWidth === clientWidth`、无整页横向溢出；编辑弹窗标题「编辑凭据」、删除确认标题「删除凭据」、`?new=1` 打开「新建凭据」并清除查询；暗色下卡片背景 `rgb(18, 22, 29)`、下拉弹层 `rgb(23, 28, 36)`、强调色 `#e3a65b`，亮色背景 `rgb(244, 246, 248)`；安全提示文案保留，无 `h1`/`.page-header`/`.eyebrow`、运行页面 `select` 数为 0、唯一 `.btn-primary` 为「新建凭据」、控制台无错误。
- 主机页：通过（真实可见 Edge 窗口，1912×914 / 1000×800 / 720×560 / 390×844）：1912 下 `.host-list` 3 列（卡片 556px、等高 183px、间距 12px、无横向溢出），1000 下 2 列（384px），720 / 390 下 1 列（498 / 370px），卡片、头部与正文均无内部横向溢出；3 张主机卡保留指纹 `pill ok` / `pill muted`、指纹行（含复制）、备注、创建时间与「编辑」「删除」，头部右上角「N 个身份」按钮 `aria-haspopup="dialog"`、`aria-expanded` 切换、打开时 `aria-controls="host-profiles-dialog"`；点击后 Teleport 到 `BODY` 的 `role="dialog"` 面板（`aria-label="连接身份"`、`tabindex="-1"`）`position: fixed`、`z-index: 100`、宽 440px、圆角 16px、`--shadow-float`，暗色表面 `rgb(23, 28, 36)` / 亮色 `rgb(247, 249, 251)`，打开时焦点进入面板并可 Tab 到「添加身份」；标题「连接身份 · N」与每条记录（名称、shortId、用户名、凭据名 + 类型、初始化胶囊 / `-`、创建时间、测试/终端/编辑/删除）完整，空身份主机显示原文案与「添加连接身份」（凭据非空时按条件不显示「创建凭据」）；点击外部、Esc（`stopPropagation` 并回焦触发器）、窗口 resize、页面滚动（忽略面板内部滚动）、路由切换与主机被删除（SSE）均关闭并清理面板；添加身份/编辑/删除弹出对应弹窗时面板已移除，测试操作先关闭面板随后出现失败 Toast；面板内容随 SSE 新建 7 条连接身份实时更新（标题 2 → 7），内容超出时 `max-height: 440px`、面板主体 `overflow-y: auto`（客户端 396 / 滚动高 982）且不横向溢出；720×560 滚动到底部打开第三个主机时面板翻转到触发器上方（间隔 6px、max-height 约 374px）且不超出视口；390×844 面板宽 374px、左右保留 8px 边距；工具栏 390 降到 L3（计数隐藏、刷新为图标），无整页横向溢出；无 `h1`/`.page-header`/`.eyebrow`、`select` 数为 0、唯一 `.btn-primary` 为「添加主机」、控制台无错误。主机骨架卡 3 张与网格联动由构建与类型检查覆盖（本地响应快未单独截获）。
- 终端页：1920×867 下双栏，会话列表 `position: sticky; top: 14px`（相对 `.app-content`），页面滚动后保持吸顶；点击「显示已关闭」后为 102 项（2 open + 100 closed），表脚显示「已加载 100 个已关闭终端 · 每页 100 个」与加载更多；点击加载更早后为 105 项并显示「已全部加载」；选中终端后工作区标题、状态、元信息、命令表单、本终端任务与输出正常；断线与未知提示精简显示；任务行为 `div.task-row`（`role="button"`、`tabindex="0"`，键盘属性检查通过）；任务切换加载时输出骨架条可见。
- 设置页：1912×867 下 `.settings-view` 宽 1682px，全宽卡片无 `max-width`，卡片宽 621 / 1049 / 1682px，`status` 2 列、`runtime` 3 列、`readonly` 2 列、`bottom` 2 列，无整页横向溢出；徽标：在线 ok、只读默认、可保存 muted、未开启 muted、`/mcp` muted、默认隐藏默认；点击「点击显示」后令牌区域显示明文、`.token-value` 非掩码、徽标变「已揭示」、按钮变「隐藏」，再次点击恢复掩码；「空闲回收超时」改为 `15` 保存后 API 返回 `idle_timeout_minutes=15` 且按钮恢复禁用，改为 `0` 保存时行内显示「空闲回收超时必须是 1–10080 之间的整数。」并出现 Toast「运行时设置未保存请先修正标红的输入值。」且不落库，改回 `10` 保存后 API 恢复 `10`；自启动卡片渲染「未开启」、Windows 机制说明与可复制的将注册命令（未切换真实 Run 键）。
- 任务详情页：有效任务页无页面标题，工具栏按钮（返回任务列表、ID、状态、复制任务 ID、刷新）正常，`detail-grid` 双列为 1025 / 645px，输出面板与页脚正常，`outputPre` 显示内容；失败任务（`#/tasks/task_demo_003`）显示失败状态横幅、错误提示与输出，无多余主按钮。不存在的任务 `#/tasks/does-not-exist` 显示紧凑「任务不存在」行内空态（高约 63px）与主按钮「返回任务列表」，无整页溢出；390px 宽度下工具栏降级为图标按钮（复制/刷新）且 ID 与状态可辨。
- 登录页：新标签页打开 `#/connect`（无 `sessionStorage`）显示居中卡片 400×407px、圆角 16px、无投影、跟随主题背景；文案简洁，`data-testid` 存在，占位符「粘贴 Bearer 令牌」；错误令牌提交后显示「访问令牌无效，请检查后重试。」，输入框加 `.input-error`（边框 `rgb(200, 80, 72)`）并设 `aria-invalid="true"`；正确令牌提交后跳转 `#/overview` 并写入 `sessionStorage`。

### 下拉选择器验收（直接操作可见浏览器）

在独立临时数据目录实例（3 台主机、2 个凭据、3 个连接身份、8 条审计）的真实可见 Chromium 窗口（约 604×894 与 920px 宽、暗/亮主题、动效标准/降低）中验证：

- `web/src` 模板无 `<select>`/`<option>`/`<optgroup>`，运行页面 DOM 中 `select` 数为 0（既有验收；本次构建前再次扫描 `web/src` 仍无原生 select）；`base.css` 无 select 专用样式与 `--select-chevron*` 令牌；`AppModal` 焦点陷阱选择器已不含 `select`。
- 审计「主机」列头 `ColumnFilter`（`aria-label="按主机筛选"`）弹层 `role="listbox"`，含「全部主机」与 `name · address` 选项；选择后剩余 2 行、列头强调态显示当前主机、出现「清除筛选」；键盘 ArrowDown 打开并移动活动项、Escape 关闭且不改筛选；弹层 Teleport 到 body，604px 视口下右缘自动左移不溢出。
- 审计表脚「每页条数」（`compact` 胶囊，`aria-label="每页条数"`）弹层含 50/100/200 并带选中 Check；选 50 后请求 `GET /api/audit?limit=50&host_id=...`（数值型），清除筛选回到 100 并请求 `limit=100`；暗/亮主题弹层表面分别为 `rgb(23, 28, 36)` / `rgb(247, 249, 251)`，选中项为强调色 soft 底与强调色文字。
- 「添加连接身份」弹窗「凭据」下拉：弹层 `z-index: 100` 高于模态遮罩 90、位于 `.modal-panel` 范围内不被裁剪；选项为 `名称 · 密码/私钥`，切换后「使用凭据」摘要同步；Esc 仅关下拉、再按 Esc 关模态，Tab 关闭下拉并继续焦点顺序。
- 「新建终端」弹窗「连接身份」下拉按主机分组（`role="group"` + 主机名标题）；切换到「运维账号 · ops」后目标预览更新为 `192.168.0.118:22 ops@OKM-远程协助`。
- 任务页 `ColumnFilter`（`按主机筛选` / `按状态筛选`）弹层选项与列头位置正常，状态 11 项在 `max-height: 280px` 内滚动，End/Home 活动项滚入可视区，控制台无错误。
- 动效降低（`html[data-motion="reduced"]`）下 `--dur-2` 为 `1ms`，弹层过渡随令牌即时完成。

### 响应式与容器查询验收（直接操作可见浏览器）

- 900×680：侧栏为 52px 图标栏，顶栏保持 L0；概览统计条 4 列（内容宽 802px > 720px）、概览主/侧栏单列；任务页工作区高度 600px / 可用 632px，无整页横向或纵向溢出，表格在容器内横向滚动（`scrollWidth 1060` / `clientWidth 813`），列表卡高 266px，预览内命令与输出并列约 2:3；设置页 `settings-view` 宽 814px，状态/服务设置与底部单列、运行时 3 列、只读 2 列，无整页溢出。
- 720×560：任务页容器宽 668px（≤760px）进入窄模式：页面自然滚动，表格 `max-height: 55vh`，命令与输出上下堆叠，无整页横向溢出。
- 390×844：概览、任务、审计、终端、设置、任务详情与登录页无整页横向溢出（文档/根元素横向溢出为 0）；侧栏为固定在屏外的 220px 抽屉（未展开，rect right -4.4px），顶栏汉堡菜单按钮可见（grid）；顶栏降到 L2（隐藏面包屑根、版本号与安全文字，保留菜单、当前页名、服务在线状态、盾牌、暗/亮与动效图标，无溢出）；概览统计条 2×2、主/侧栏单列；任务页工具栏降到 L3（搜索 140px、「查看最新」与刷新为图标、唯一 primary 为「新建终端」），表格 `1060px` 在 `349px` 容器内横向滚动，命令/输出上下堆叠（输出高 320px）；审计页工具栏 L1、面板 `max-height: 55vh`、表格 `920px` 内部横向滚动；终端页单列、列表取消 sticky、`.ws-meta-grid` 2 列、命令输入不溢出；设置页所有网格单列、卡片宽 360px；任务详情页工具栏 L2、详情单列、元数据与时间线纵向；登录页与任务详情空态无溢出；凭据页与主机页为 1 列卡片网格（内容宽 370px、卡片 370px、无整页横向溢出），凭据工具栏 L4 换行且类型筛选保持可见，主机工具栏 L3（计数隐藏、刷新为图标）。
- 窄容器防撑宽：任务、审计两个表格页的内层页面容器保持 `width: 100%`，在窄容器中不产生整页横向溢出；凭据页与主机页为自然高度卡片网格（不再使用固定高度表格面板），380×800（内容宽 360px）下凭据工具栏 L4 不溢出、类型筛选保持可见；顶栏与工具条按实测宽度输出 `data-level`，主机页工具条在 360px 内容宽度下不重叠（`useFitLadder` 同时检测直接子分组的可见溢出与越界）。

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

## 已知限制

- **`-race` 未运行**：环境无 cgo/gcc。并发正确性目前依赖重复测试、条件更新与代码审查，不等于 race detector 结论。
- **真实 OpenSSH 的 PTY 行为未实测**：本地测试使用进程内 SSH 服务器 + Git Bash/系统 Shell；解析器已覆盖 `\r\n` 哨兵形态，但未在真实 Linux sshd 上跑完整端到端。
- **非本机平台未运行**：其他五个平台只做了交叉编译，未在对应系统上启动或测试。自启动在 macOS 与 Linux 上只有交叉编译与测试编译结论，真实 LaunchAgent、systemd 用户单元与 XDG autostart 未在真机验证。
- **登录自启动的真实登录触发未验证**：Windows 上已验证注册值、注册命令能拉起服务与关闭清理，但没有注销/重启后由操作系统触发登录自启动的实测；macOS LaunchAgent 未验证下次登录生效。
- **自启动卡片 UI 未做自动化冒烟**：卡片已在 Windows 真实浏览器中手动视觉验证（渲染、开关往返、注册表写入与删除）；重构后的复核验证卡片渲染、机制说明与命令复制，未切换真实 Windows Run 键；其它平台浏览器未验证。
- **真实 SSH fixture 未启动**：Docker 不可用导致的覆盖缺口见 [verification-procedures.md](verification-procedures.md)「真实 SSH 验证设施」。管理台浏览器验收使用临时 SQLite 预置的终端、任务、审计与输出数据，不是真实 SSH 执行；验证期间服务重启一次，部分终端/任务状态由服务端恢复为 `disconnected` / `unknown`。
- **骨架屏覆盖**：表格/页面骨架通过 `aria-busy`、类型检查、OutputViewer 骨架条与凭据页 6 张同形骨架卡实测；本地 API 响应快，未对每个页面在慢网络下逐页截图捕获整页骨架（主机页 3 张骨架卡仅由类型检查与代码确认）。
- **浏览器视口覆盖**：900×680 覆盖概览、任务与设置；720×560 覆盖任务页及主机/凭据卡片网格；390×844 覆盖概览、任务、审计、终端、设置、任务详情、登录页、主机页与凭据页；另有 1000×800 与 720×560 覆盖主机/凭据卡片网格列数与主机浮层翻转、380×800 覆盖凭据工具栏 360px 内容宽度。其余视口组合未逐一验证。
- **动效减弱模式**：切换与持久化沿用既有记录，仅在设置页与代码层确认，未逐页截图复测各页面的减弱动效表现。
- **容量与分页**：任务/审计/终端历史支持只读游标分页：`GET /api/tasks` 默认 500、最大 1000（`before`）；`GET /api/audit` 默认 100、最大 1000（`before_id`）；`GET /api/terminals` 默认 100、最大 500（`scope=all|open|closed` 与 `before`）；`GET /api/tasks/summary` 提供轻量统计。管理台按首屏页大小显式「加载更多」（任务 50、审计 50/100/200、终端 open 500 / closed 100、本终端任务 50、概览最新 7 条）；文本搜索与凭据类型筛选仅覆盖已加载记录（凭据不分页），任务状态/主机/终端筛选与审计主机筛选作为服务端查询参数参与分页、不预取全量；SSE 合并本地上限任务 500 条、审计 1000 条，因上限截断旧记录时同步分页游标并恢复「加载更多」。仍没有全局存储配额、自动清理或归档；MCP `terminals_list` 仍无分页并返回全量；单任务输出上限默认 100 MiB（可配置）。
- **输出上限的生效语义未做行为级验证**：「只对变更后提交的任务生效」由提交时捕获上限的代码路径保证，未用真实 SSH 生成超限输出实测。
- **空闲回收时序无自动化测试**：回收器 20 秒扫描、阈值分钟级，无快取注入手段；心跳/输出不计入活动由代码路径与审查保证。
- **默认数据目录未真机启动验证**：为避免向真实用户配置目录落盘，只用单测断言路径拼接与 `--data-dir` 覆盖；实际启动均显式指定临时目录。
- **真实慢订阅者（`subscriber_lagged`）的浏览器侧场景未单独复现**：Go 测试覆盖有界队列溢出后发送 `resync`；真实浏览器验证覆盖了服务重启后的陈旧游标 `resync` 与自动重连，未用真实慢消费者触发队列溢出。
- **界面验证没有自动化回归脚本**：外观与交互验收通过直接操作真实可见浏览器完成；表单创建/编辑/删除与输出/SSE 竞态没有自动化回归脚本。
