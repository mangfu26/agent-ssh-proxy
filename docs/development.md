# 开发指南

> 本文档覆盖目录结构、本地开发、CI、前端设计系统（Calm UI）、前端数据流约定，以及“代码改动 → 应同步哪个文档”的映射。阅读时机：动手改代码、改前端或补测试前。编码/测试/提交/版本约定见 [conventions.md](conventions.md)，验证命令见 [verification-procedures.md](verification-procedures.md)。

## 目录结构

```text
cmd/agent-ssh-proxy/     可执行程序入口与启动装配；main_test.go
internal/autostart/      当前用户登录自启动注册（Windows Run 键、macOS LaunchAgent、Linux systemd 用户单元 / XDG autostart）
internal/core/           领域类型、状态常量、APIError、版本（core.Version）与时间格式
internal/events/         进程内事件中心：单调序号、环形缓冲、非阻塞订阅与 lagged/resync
internal/httpapi/        REST 路由、SSE 事件流、鉴权、同源检查、JSON、静态资源、审计
internal/mcpserver/      MCP Streamable HTTP 服务与 9 个工具
internal/secret/         AES-256-GCM 凭据加解密
internal/sshx/           SSH 拨号、帧协议、终端、任务管理器、输出读取、终端/任务/输出事件
internal/store/          SQLite 表结构、查询、幂等与重启恢复、审计事件发布
internal/web/            go:embed 的前端构建产物访问层
web/                     Vue 3 + TypeScript + Vite 管理台源码
  src/api/               HTTP 客户端、端点封装、类型、SSE 实时事件流客户端
  src/lib/               登录态、SSE 订阅组合式函数、健康监测、主题与动效偏好、响应式阶梯（fit.ts）、格式化与状态映射
  src/views/             概览、主机、凭据、终端、任务、任务详情、审计、设置、登录页面
  src/components/        外壳（顶栏、侧栏、模态、Toast）、共享控件（SegmentedControl、ColumnFilter、AppSelect、骨架 LoadingBlock、EmptyState）、对话框与输出查看等组件
  src/styles/            base.css：Calm UI 设计令牌、全局原语、唯一页面级滚动容器与表格/骨架/工具条阶梯基础样式
scripts/                 构建脚本与两个冒烟脚本（smoke.mjs、ssh-smoke.mjs）
tests/ssh/               真实 SSH 端到端测试用 OpenSSH 容器 fixture
docs/                    设计与契约文档（入口与文件清单见 AGENTS.md 的文档地图）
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

完整二进制构建使用 `scripts/build.ps1` / `scripts/build.sh`，参数（含 `--all`、`--skip-frontend`、`--version`）见 [deployment.md](deployment.md)；`-Version` / `--version` 会用 ldflags 注入版本号，默认使用 `core.Version`。测试与检查命令见 [conventions.md](conventions.md)「测试」与 [verification-procedures.md](verification-procedures.md)。

### CI

`.github/workflows/check.yml` 在 Windows、Ubuntu、macOS 三个 runner 上执行检查：`npm ci`、`npm run build`（前端类型检查与编译验证）、`go test ./...`、`go vet ./...`。普通分支推送、PR 和手动触发只跑这些检查，不产出构建产物，也不上传 artifact。Go 版本从 `go.mod` 读取，Node 固定 24。

`.github/workflows/release.yml` 只响应 `v*` tag 推送，完成版本/CHANGELOG 校验、检查、六平台构建、产物命名校验、zip 打包与 GitHub Release 创建；完整步骤与 prerelease 语义见 [deployment.md](deployment.md)「发版流程」。

## 前端数据流约定

- 令牌存 `sessionStorage`（键 `agent-ssh-proxy.token`），401 触发重新登录；请求封装在 `web/src/api/client.ts`，不要在组件里直接拼 Authorization。
- 实时更新使用 `web/src/api/events.ts` 的单例 SSE 客户端：`fetch` + `ReadableStream` 读取 `GET /api/events`，令牌与 `Last-Event-ID` 放请求头，不使用原生 `EventSource`、不把令牌放进 URL；断线指数退避重连，401 触发会话过期并停止重连。`web/src/lib/realtime.ts` 随登录态启停连接，暴露连接状态与最后事件 id，`useStreamEvent` / `useResync` 负责组件级订阅与自动清理。
- 页面首屏与手动刷新走 REST，增量按事件载荷合并；收到 `resync` 或重连后发现缺口时重新拉取相关 REST 快照。禁止周期轮询；大输出分页预算耗尽时由 `task.output`、`task.updated` 或自续读队列继续，不恢复定时器。顶栏的运行态在线提示由 SSE 连接状态驱动，`/healthz` 只在启动和重连成功时调用。
- 历史列表使用只读游标分页：首屏页大小为任务 50 条、审计 50/100/200 条（默认 100）、终端 open 最多 500 条与 closed 100 条、终端本终端任务 50 条、概览近期任务 7 条；返回条数达到页大小即可能还有更旧记录（`hasMore`）。存在更旧记录时由卡片/面板底部的显式「加载更多」按钮用 `before` / `before_id` 请求更旧页并追加去重排序；加载中禁用按钮并显示 spinner，失败 toast 且保留列表与 `hasMore`，不使用无限滚动。首屏、筛选变化、手动刷新与 `resync` 重置到第一页；主动加载更多不截断已有结果。
- SSE 合并受本地内存上限保护（任务列表与单终端任务 500 条、审计 1000 条），达到上限丢弃已加载旧记录时把 `hasMore` 置回 true 以允许重新加载；终端事件只把未关闭或已加载范围内的终端合并进分页集合（未加载的旧 closed 不加入）。
- 任务页工具栏「进行中」计数胶囊与概览统计卡使用 `GET /api/tasks/summary`（`active`、`awaiting_approval`、`abnormal_24h`）；任务页 summary 未加载或请求失败时计数回退为按已加载任务本地统计，任务事件到达时合并式刷新 summary（in-flight 去重，不轮询）；概览近期任务只保留最新 7 条。
- 终端页 open 与 closed 分开加载，只有勾选「显示已关闭」才请求已关闭首页；单终端定位走 `GET /api/terminals/{id}` 后按需合并选中，不回退拉全量。
- 任务页与审计页的文本搜索、凭据页的类型筛选仅过滤已加载记录；任务页的状态/主机/终端筛选与审计页的主机筛选由服务端参数参与分页查询，入口为表头列筛选控件；凭据页类型筛选位于工具条（`AppSelect` compact）。

## 前端设计系统（Calm UI）

- 视觉遵循 Calm UI：圆润胶囊几何、单一强调色、平面发丝线层次、紧凑密度、克制动效；不使用渐变、发光或玻璃拟态（仅模态遮罩保留背景模糊）。
- 设计令牌与全局原语集中在 `web/src/styles/base.css`，组件内禁止硬编码颜色、圆角、时长与投影魔法值（令牌定义与功能性 spinner/skeleton 除外）。暗色为默认，亮色由 `html[data-theme="light"]` 覆盖同一组语义令牌：暗色强调色 `--accent #e3a65b`（hover `#efb672`、ink `#211607`、soft `rgba(227,166,91,.13)`、line `rgba(227,166,91,.34)`），亮色 `--accent #a96618`（hover `#8f5510`、ink `#ffffff`、soft `rgba(190,112,22,.11)`、line `rgba(190,112,22,.32)`）；亮色 `--danger #c85048`（soft `.10`、line `.28`、hover `#b2413a`）。favicon 为深色底 `#0b0d11` 上的琥珀描边终端图标。
- `web/src/lib/theme.ts` 管理 `data-theme`（`dark` / `light`）与 `data-motion`（`full` / `reduced`），偏好持久化到 localStorage（`asp.theme`、`asp.motion`）；默认暗色，`prefers-reduced-motion: reduce` 时默认降低动效。`html[data-motion="reduced"]` 将过渡时长压到 1ms 并停用/减速循环动画。`web/index.html` 内联脚本在首帧前应用主题与动效，`meta[name="theme-color"]` 随主题更新。
- 外壳与滚动：`.app-shell` 固定 `height: 100dvh; overflow: hidden`，`.app-main` 为纵向 flex，顶栏固定其上方；`.app-content` 是唯一页面级纵向滚动容器（`flex: 1; min-height: 0; overflow-y: auto`），内边距为桌面 `14px 16px 24px`、≤900px `12px 12px 20px`、≤620px `10px 10px 20px`。页面工作区用 `flex: 1; min-height: 0` 填满剩余高度，不按顶栏高度做固定扣减。侧栏在 >900px 可折叠为 52px 图标栏（持久化 `asp.sidebar-collapsed`），621–900px 自动图标栏，≤620px 为屏外抽屉 + 顶栏汉堡按钮（不是顶部横向导航）；侧栏品牌只显示琥珀终端图标与名称「Agent SSH Proxy」（无副标题），底部只保留审计/令牌说明而不重复展示在线状态（连接状态只在顶栏状态胶囊显示）；收起/展开按钮位于顶栏左侧（>900px 显示，≤900px 隐藏），切换时侧栏宽度、网格列宽与内部标签/说明同步以 160ms `--ease` 过渡收起或展开（减弱动效下即时）；`nav-*` testid、`nav-*` 可访问名称与抽屉逻辑保持。
- 骨架与空态：`.skeleton` / `.skeleton-line` 为呼吸骨架（`prefers-reduced-motion: reduce` 或减弱动效下为静态）；`LoadingBlock.vue` 是默认 5 行、固定 32px 行高的共享骨架（`role="status"`、sr-only 文案、`aria-busy`），各页面多使用与最终布局同形的局部骨架并标记 `aria-busy`。`EmptyState.vue` 为紧凑行内空态：34px 图标 + 标题 + 一句话说明 + 操作，`surface-2` 底 + 发丝线，不撑满容器高度；保留 `compact` 紧凑属性。
- 响应式阶梯：`web/src/lib/fit.ts` 的 `useFitLadder(elRef, { maxLevel })` 按元素实测宽度决定 `data-level="0..maxLevel"`（0 为最完整，末级为兜底）。它从 0 级起在同一帧内同步测量 `scrollWidth > clientWidth`，并检查直接子分组的可见溢出与越界，逐级递增直到容纳；通过 ResizeObserver、MutationObserver（忽略自身 `data-level` 变化）、`nextTick` 与字体就绪重测。各级形态由 CSS `[data-level="N"]` 定义，用于顶栏与页面工具条；固定 `@media` / `@container` 断点只用于外壳与页面布局，不用于工具条控件阶梯。
- `SegmentedControl.vue` 为胶囊分段控件，带绝对定位滑块指示器（160ms `transform` / `width` 过渡）、`role="group"` 与 `aria-pressed`，顶栏暗/亮切换使用它。`ColumnFilter.vue` 为表头列筛选控件：微标签 + chevron，激活时以强调色显示圆点、文字与底色并附当前选项；使用 `AppSelect` 的 `bare` 变体渲染自定义下拉弹层（`role="listbox"`、`aria-label` 保留、首项「全部…」、支持键盘操作），`@click.stop` 避免触发行点击；props 为 `v-model`、`options`、`label`、`ariaLabel`、`allLabel`。
- 下拉选择器：`AppSelect.vue` 统一替代原生 `<select>`，弹层经 `<Teleport to="body">` + `position: fixed` 渲染（`z-index: 100`，位于模态遮罩 90 之上、Toast 120 之下，不被滚动容器裁剪）；`--surface-2` 底 + 发丝线边框 + `--shadow-float`，下方空间不足时翻转到上方、水平方向保留 ≥8px 视口边距且宽度不小于触发器；`variant` 为 `field`（表单字段，32px）、`compact`（胶囊，26px）、`bare`（透明触发器，经 `trigger` 插槽传入自定义内容）；`options` 支持 `disabled` 与连续 `group` 分组（`role="group"` + `aria-labelledby`）。ARIA：触发器 `aria-haspopup="listbox"` / `aria-expanded` / `aria-activedescendant`（`aria-label` 或 `aria-labelledby`），弹层 `role="listbox"`，选项 `role="option"` / `aria-selected` / `aria-disabled`；键保持焦点在触发器上：ArrowUp/Down/Home/End 移动活动项（跳过禁用项）、Enter/Space 选中并关闭（`preventDefault()`）、Escape 关闭并 `stopPropagation()` 不连带关闭父模态框、Tab 关闭并放行焦点，另支持字符 typeahead；点击外部、窗口 resize、页面滚动与选项变化时关闭，打开时 `scrollIntoView({ block: 'nearest' })` 让活动项可见。表单下拉（ProfileDialog 凭据、TerminalCreateDialog 连接身份）、凭据工具条类型筛选与审计表脚「每页条数」使用它；禁止在管理台使用原生 `<select>` 弹层。
- 顶栏固定形态：左侧为导航收起/展开按钮（>900px 显示，`aria-label` 为「折叠导航 / 展开导航」，≤900px 隐藏）与面包屑；右侧为连接状态胶囊（圆点 + 状态文字 + 版本，状态色 success / danger / accent）、安全状态胶囊（盾牌 +「令牌已启用」）、主题双项胶囊（暗 / 亮）、动效 ghost 小胶囊（`Waves` 图标 +「动效 · 标准/降低」）；使用 `useFitLadder(maxLevel: 4)`：L0 完整；L1 收紧间距并隐藏「动效 · 」前缀；L2 安全胶囊收为 24px 盾牌图标，隐藏面包屑根与版本号；L3 连接状态收为保留 `title` / `aria-label` 的圆点胶囊，动效收为图标胶囊；L4 隐藏面包屑。≤620px 显示顶栏汉堡按钮（不显示收起/展开按钮）。
- **页面不设页面级标题、副标题或 eyebrow**：当前页面名称只由顶栏面包屑显示；区块标题使用面板标题（`.panel-title`，15px/700）或 `.section-title`。新增页面必须遵循，不要重新引入页面头组件。
- 数据表与列表通用约定：所有列保持可见（不存在隐藏列的样式类）；内容稳定列固定宽度、弹性列设最小宽度，总宽不足时只在 `.table-wrap` 内横向滚动并使表头吸顶；页面内面板、表格、统计条一律无投影，行高约 34–38px；表脚固定在表格滚动区之外，左侧只显示真实已加载信息（不伪造总数），右侧放每页大小或「加载更多」；空内容占位统一使用 `-`（不使用 `—`）；筛选与加载变化时使用 `aria-busy` 与骨架，空态紧凑且不撑高；`ColumnFilter` 激活时以强调色给出指示。
- 任务页：顶部工具条只保留跨列搜索（限宽 240、`aria-label="搜索任务"`、占位符「命令、目的或任务 ID…」）、条件显示的「清除筛选」与右侧操作组（「进行中」计数胶囊仅 active > 0 时显示、「查看最新」`.tool-chip` 开关、刷新与新建终端唯一 primary）；工具条不设筛选下拉。筛选全部位于表头 `ColumnFilter`：主机（`ariaLabel="按主机筛选"`）、终端（`ariaLabel="按终端筛选"`）、状态（`ariaLabel="按状态筛选"`）。列顺序为命令 / 目的（弹性 ≥220）→ 主机（132）→ 终端（150）→ 状态（120）→ 退出码（72）→ 执行者 → 创建时间 → 操作，8 列均可见；表格 `min-width: 1060px`、`table-layout: fixed`，`thead th` 吸顶并以底边发丝线分隔。`.tasks-bar` 使用 `useFitLadder(maxLevel: 4)`：搜索宽度 240→200→160→140，L2 刷新收为图标，L3 隐藏进行中计数并把「查看最新」收为图标，L4 换行且操作组独占一行靠右。任务行 `tr.task-row` 带 `tabindex="0"` 与 `aria-selected`，Enter/Space 选中（行内按钮/链接阻止冒泡），单击切换预览，「详情」进入详情页。桌面采用填满视口的 1:1 列表/预览工作区（列表卡与预览区各约一半高度，预览按约 2:3 分命令与输出，复用 `OutputViewer` 的 `fill` 模式；命令面板底部只显示目的，未填写显示「未填写目的」）；容器 ≤760px 转为自然高度页面滚动，表格 `max-height: 55vh`，列表与预览上下堆叠，预览内命令与输出也上下堆叠（命令 `max-height: 200px`、输出 `min-height: 320px`）。初始/筛选加载保留工具条、表头（含列筛选）与页脚，tbody 为 8 行固定行高骨架 + 预览区骨架；刷新保留旧内容并显示按钮 spinner 与 `aria-busy`；空态（无任务或筛选无结果）紧凑置于卡片内。「查看最新」默认开启：筛选结果中最新的任务发生变化时自动选中第一行并将任务列表滚回顶部；开启时手动选择非最新任务会关闭开关并保留该选择，关闭状态下仅当当前选中被筛选掉时回退选中最新，重新开启立即选中最新；关闭或手动选择不改动列表滚动。首屏 50 条，表脚显示「已加载 N 条 · 每页 50 条」，存在更旧任务时提供「加载更早任务」；筛选变化与刷新重置第一页并回到最新，搜索只覆盖已加载记录，终端选项由 open 终端与已加载已关闭终端合并并按主机收窄；并行读取 `GET /api/tasks/summary`，任务 SSE 事件到达时合并式刷新（in-flight 去重，不轮询），「进行中」胶囊使用 summary 全局 `active`，未加载或失败时回退按已加载任务统计。内层 `.tasks-page` 设 `width: 100%`，窄容器不被 flex 撑宽。
- 审计页：工具条只保留搜索（限宽 240、`aria-label="搜索审计"`、占位符「消息、操作者或类型…」）、条件显示的「清除筛选」（重置主机、搜索与每页条数 100）、只读计数 `pill muted` 与刷新；主机筛选位于「主机」列头 `ColumnFilter`（`ariaLabel="按主机筛选"`、未选时「全部主机」，选项为 `name · address`）；每页条数选择使用 `AppSelect`（`compact` 变体，`aria-label="每页条数"`，50 / 100 / 200，默认 100）位于表脚右侧与「加载更早审计」同组，`watch([hostFilter, limit])` 触发带 `aria-busy`/骨架的重新加载。列顺序为时间、类型、消息（弹性 ≥240）、主机（列头筛选）、关联、操作者；表格 `min-width: 920px`，在面板内双向滚动、表头吸顶；容器 ≤760px 时为自然高度且表格 `max-height: 55vh`。类型胶囊语义：普通事件为中性色，成功/信任/测试通过为 `ok`，失败/错误/拒绝/截断为 `danger`，等待审批/未知为强调色（warn 语义）。表脚左侧显示「显示 N 条 · 已加载 M 条」与审批预留提示，右侧为加载更多与每页条数。`.audit-bar` 使用 `useFitLadder(maxLevel: 4)`（搜索收窄、刷新收图标、L3 隐藏只读计数、L4 换行），`.audit-page` 设 `width: 100%`。
- 凭据页：工具条为搜索（限宽 280、`aria-label="搜索凭据"`、占位符「搜索凭据名称…」）、类型筛选（`AppSelect` `compact`，`aria-label="按类型筛选"`，全部类型 / 密码 / 私钥）、条件显示的「清除筛选」（同时重置搜索与类型）、计数 `pill muted`（N 个密码 / N 个私钥）、刷新（图标 + 文本，保留 `aria-label="刷新"`）与新建凭据唯一 primary；搜索与类型筛选共同过滤已加载凭据（凭据 API 一次读取全部，无分页）。`.credentials-bar` 使用 `useFitLadder(maxLevel: 4)`：L1 搜索收窄、L2 刷新收为图标、L3 隐藏计数胶囊、L4 换行且操作组靠右，类型筛选始终可见且 360px 内容宽度不溢出。卡片网格 `.cred-list` 按容器宽度 1 列、`@container (min-width: 760px)` 2 列、`(min-width: 1200px)` 3 列；卡片为 `.card`，含图标（LockKeyhole / FileKey2）、名称、EyeOff +「秘密已隐藏」、类型胶囊（密码 muted / 私钥 solid）、shortId(12) mono + 复制、创建时间（相对时间 + 绝对时间 mono）、编辑 ghost 与删除 danger（提交中禁用并显示 spinner）。初始/刷新骨架为 6 张同形卡片并保留 `aria-busy` 与 sr-only `role="status"`；空态紧凑（无凭据，或筛选无结果并可清除）。安全提示为「秘密不会回显。编辑时留空即保留原值，切换类型需提供新秘密。」。保留 `?new=1` 自动打开新建、SSE 合并、删除确认与编辑同步；`.credentials-view` 为自然高度页面流与容器查询根，不再使用表格面板。
- 主机页：工具条为搜索、计数胶囊 `pill muted`、刷新与添加主机 primary，使用 `useFitLadder(maxLevel: 4)`（L2 隐藏连接身份计数并把刷新收为图标，L3 隐藏主机计数，L4 换行）。主机卡片网格 `.host-list` / `.host-skeleton` 按容器宽度 1 列、`@container (min-width: 760px)` 2 列、`(min-width: 1200px)` 3 列，间距 12px，骨架 3 张同形卡；卡片头部含图标、名称、address:port、右上角「N 个身份」按钮（KeyRound + 计数 + ChevronDown，`aria-haspopup="dialog"` / `aria-expanded` / `aria-controls`）、指纹状态 `pill ok`（指纹已记录）或 `pill muted`（指纹未验证）与「编辑」「删除」按钮；卡片正文为指纹行（含复制）、备注与创建时间。卡片内不再展开 profiles 表格，连接身份在锚定该按钮的 Teleport 浮层中展示（见「浮层约定」）；`@container (max-width: 760px)` 下正文左内边距收为 14px；空态紧凑。
- 概览页：根 `container-type: inline-size`，工具条 `.overview-toolbar` 使用 `useFitLadder(maxLevel: 3)`（L2 刷新收为图标，L3 隐藏更新时间并换行）；加载态为同形骨架（工具条保留真实控件，统计条 4 个骨架格，近期任务表头 + 7 行骨架，侧栏快速入口/上手路径骨架）并配合 `aria-busy` 与 `<Transition name="switch">` 淡入上移。统计条 4 列，容器 ≤720px 为 2×2；主/侧栏网格 ≤980px 单列，≤560px 收紧侧栏间距。近期任务表保留所有列（命令弹性 ≥220、主机 140、状态 104、时间 144、操作 62，`min-width: 680px`），容器内横向滚动、表头吸顶；`guide-foot` 徽标使用 `badge muted`，快速入口/上手路径说明各为一句。保留 5 路并行加载（`listHosts`、open 终端 500、近期任务 7、`listCredentials`、`taskSummary`）、summary 合并刷新、部分失败 Toast 与 SSE 合并；统计卡数值来自 `/api/tasks/summary`，活跃终端按 open 终端中 starting/idle/running 计数，近期任务只展示最新 7 条。
- 终端页：根 `container-type: inline-size`，工具条 `.terminals-toolbar` 使用 `useFitLadder(maxLevel: 3)`（L2 刷新收为图标，L3 换行）。桌面为左侧会话列表 + 右侧工作区双栏：列表 `position: sticky; top: 14px`（相对 `.app-content` 滚动容器）并保持 `max-height: calc(100dvh - var(--topbar-h) - 32px)`，内部滚动；≤900px 折为单列（列表取消 sticky、`max-height: none`、限高 260px 内部滚动），≤760px `.ws-meta-grid` 4 列变 2 列、任务行换行。首屏只加载 open 终端（最多 500 条）；勾选「显示已关闭」追加已关闭首页 100 条并显示已加载数量与「加载更早的已关闭终端」；本终端任务首屏 50 条与「加载更早任务」保留。任务行使用 `<div class="task-row" role="button" tabindex="0">`（Enter/Space 选择，内部详情链接阻止冒泡），选中态为 `accent-soft` 背景 + 命令文字强调色，hover 只切换 `surface-hover`；初始加载为双栏同形骨架。保留 `?select=` / `?new=1`、SSE、断线/未知提示与关闭确认对话框。
- 设置页：全宽布局，根 `container-type: inline-size`；`@container (max-width: 860px)` 下状态/服务设置与底部双栏折单列，`(max-width: 660px)` 下运行时三列折单列，`(max-width: 560px)` 下只读设置两列折单列。初始整页同形骨架（自启动卡片内 2 行骨架）与 `<Transition name="switch">`。工具栏保留刷新按钮；卡片徽标语义：在线 `ok`、只读默认、可保存与 `/mcp` 为 `muted`、自启动已开启 `ok`、注册已过期 `err`、不支持与未开启为 `muted`（默认），令牌揭示保留 `warn`。文案压缩为一句重点（面板副标题、字段 hint、启动/安全说明、退出说明）。保留所有字段标签、`aria-label` 与按钮文案（点击显示/隐藏、保存修改、刷新、清除令牌并退出、重新开启以修复）、`AUTOSTART_MECHANISM_LABELS`、关键警告、令牌掩码/揭示、运行时校验（整数且 1–10080 / 1–100 / 1–1024）、保存、SSE 与草稿保护、退出确认。
- 任务详情页：根 `container-type: inline-size`，工具条 `.detail-toolbar` 使用 `useFitLadder(maxLevel: 4)`（L2 复制/刷新/中断收为图标，L3 隐藏 ID 胶囊，L4 换行）；初始/切换为同形骨架（状态横幅 + 双列卡片 + 输出面板）与 `<Transition name="switch">`；`@container (max-width: 900px)` 下详情网格单列且 timeline 纵向，`(max-width: 600px)` 下元数据行纵向。输出面板副标题为「界面清洗 ANSI 控制符；下载保留原始字节，单次最多 64 MB。」，结果横幅默认说明为「任务已结束，可下载原始输出（单次最多 64 MB）。」；未知/审批提示保持精简；保留 SSE / resync、中断确认、`OutputViewer` 属性、复制/下载/页脚。不存在的任务显示紧凑行内空态（高约 63px，主按钮「返回任务列表」）。
- 登录页：居中单卡宽 400px、圆角 16px、无投影，卡片内标题为「连接服务」，无页面级标题；表单说明为「使用管理员提供的访问令牌登录。」，令牌来源 3 条各一句，底部安全与运行信息合并为一行（可信渠道、默认 `127.0.0.1:8080`、无外部 CDN）。错误时输入框加 `.input-error`（danger 边框）并设 `aria-invalid`，保留 `.field-error`、`role="alert"`、12px 按钮 spinner、提交禁用防重复、`data-testid`、占位符「粘贴 Bearer 令牌」、`aria-label="访问令牌"`、Enter 提交、`next` 安全校验与 `connectWithToken`。
- 输出查看器 `OutputViewer.vue`：输出加载中在正文内显示 7 条交错宽度 `.skeleton-line` 骨架条（高约 14px），容器标记 `aria-busy` 并提供 sr-only「正在读取输出…」，骨架切换为内容时 160ms 淡入上移；保留 `.output-pre`、`.output-foot` 与 600K 文案、输出游标/增量/续读/下载逻辑以及工具条胶囊按钮。
- 浮层约定：确认与表单弹窗统一使用 `AppModal`（`.modal-panel`，宽 ≤400px、圆角 18px、`size="sm"` 为 360px；正文内部滚动；底栏按钮右对齐，破坏性确认使用 `.btn-danger-solid`）。`AppModal` 支持 `busy`（默认 false）：busy 时阻断 Esc 与遮罩关闭、禁用关闭按钮并标记 `aria-busy`；`aria-labelledby` 指向标题 id。四个表单弹窗（Host / Profile / Credential / TerminalCreate）在提交中传 `:busy="pending"` 并禁用取消/关闭路径；`DialogHost` 的确认/指纹弹窗不使用 busy。短暂结果用右下角 Toast（`--shadow-float`），自动消失 2600ms（进入 240ms、离开 160ms）；持续提示用 `.notice` 横幅（`info` / `warn` / `danger`）。投影只保留 `--shadow-float` 与 `--shadow-modal` 两档，页面内面板、表格、统计条一律无投影。
- 浮层约定 · 连接身份浮层：主机卡片头部「N 个身份」按钮通过 `aria-haspopup="dialog"` / `aria-expanded` / `aria-controls` 触发，面板经 `<Teleport to="body">` + `position: fixed` 锚定在按钮下方（`z-index: 100`，高于模态遮罩 90、低于 Toast 120；`--surface-2` 底、`--line-2` 发丝线、`--radius-16`、`--shadow-float`），宽约 420–460px 且不小于触发器、水平保留 ≥8px 视口边距，下方空间不足翻转到上方，`max-height` 约 440px 且不超出视口，内部纵向滚动；面板 `role="dialog"`、`aria-label="连接身份"`、`tabindex="-1"`，打开时焦点进入面板；头部为「连接身份 · N」与「添加身份」，每条连接身份保留名称、shortId、用户名、凭据名 + 类型、初始化脚本胶囊 / `-`、创建时间与「测试」「终端」「编辑」「删除」操作。点击外部（document `pointerdown` capture）、Esc（`stopPropagation()` 并回焦触发器）、窗口 resize 与页面滚动（忽略浮层内部滚动）关闭；主机被删除、路由变化或组件卸载时清理；触发测试/终端/编辑/删除/添加身份前先关闭浮层；SSE 更新连接身份时内容实时更新。
- 滚动条统一为细胶囊滑块，按 `@supports selector(::-webkit-scrollbar)` 对双引擎分流实现，不隐藏。字体优先本地 Manrope / IBM Plex Mono 并回退系统字体，不引第三方 CDN、不新增前端依赖。浏览器原生控件外观统一清除：全局隐藏 `input::-ms-reveal` / `input::-ms-clear`（密码框自定义眼睛按钮负责显隐）、数字输入步进按钮、搜索框清除控件与自动填充底色异常；`CredentialDialog` 的 `input[type=file]` 保持 `display: none`，checkbox/switch 使用 `base.css` 自定义样式。
- 界面结构与可访问性约定，改动 UI 时避免无故变更以下选择器、占位符与可访问名称：`nav-*` testid、`page-content`、`login-token`、`login-submit`、`.host-card` 头部「N 个身份」「编辑」「删除」与连接身份浮层内「添加身份」「测试」「终端」「编辑」「删除」按钮可访问名、列头筛选（任务与审计：`按状态筛选`、`按主机筛选`、`按终端筛选`）、凭据工具条类型筛选（`按类型筛选`）、搜索与每页选择（`搜索任务`、`搜索审计`、`搜索凭据`、`每页条数`）、表单占位符（如“生产机 root 密码”“输入 SSH 登录密码”“留空保持不变”“例如：生产 Web 节点”“10.0.0.12 或 example.internal”“22”“例如：部署账号”“root”“粘贴 Bearer 令牌”）；`.modal-panel` 关闭后从 DOM 移除、`.output-pre` / `.output-foot`（含 600K 文案）、`textarea.key-area`、`label.field` 含“私钥口令”文本且内部有 input。

## 代码改动 → 文档同步映射

规则源是 [AGENTS.md](../AGENTS.md)。改动代码后按下表检查；表中未覆盖的改动，先补映射再改文档。

| 改动位置/内容 | 应同步的文档 |
|---|---|
| `cmd/agent-ssh-proxy/main.go`：启动参数、中文帮助、只读退出动作（`--version`/`--print-token`）、默认值、启动/关闭流程、数据目录文件、自启动注册参数收集 | [deployment.md](deployment.md)；令牌/密钥行为同步 [security.md](security.md)；面向用户的启动参数同步 [README.md](../README.md) |
| `cmd/agent-ssh-proxy/main_test.go`：入口与启动参数测试覆盖 | [conventions.md](conventions.md)「测试」、[verification.md](verification.md) |
| `internal/autostart/*`：自启动机制、注册位置、命令渲染、`stale` 判定、错误语义 | [deployment-runtime.md](deployment-runtime.md)、[api-config-hosts.md](api-config-hosts.md)、[architecture.md](architecture.md)、[security.md](security.md) |
| `internal/core/types.go`：实体字段、终端/任务状态、错误类型、版本 | [architecture.md](architecture.md)、[api.md](api.md)、[protocol.md](protocol.md)、[conventions.md](conventions.md)「版本与发布」 |
| `internal/events/*`：事件中心序号、环形缓冲、非阻塞广播、lagged/resync、关闭语义 | [api-events-mcp.md](api-events-mcp.md)、[architecture.md](architecture.md)、[security.md](security.md)、[development.md](development.md) |
| `internal/store/store.go`：表结构、索引、删除约束、重启恢复、任务幂等、审计写入后发布 `audit.created` | [architecture.md](architecture.md)、[protocol.md](protocol.md)、[api.md](api.md) |
| `internal/httpapi/*`：路由、请求/响应、状态码、鉴权、同源、静态资源、SSE 事件流与配置事件源 | [api.md](api.md) 及对应 API 子文档；鉴权/同源/秘密/事件流同步 [security.md](security.md)、[architecture.md](architecture.md)、[api-events-mcp.md](api-events-mcp.md) |
| `internal/mcpserver/server.go`：工具名、输入输出、错误体、服务端指令 | [api-events-mcp.md](api-events-mcp.md) |
| `internal/sshx/frames.go`、`terminal.go`、`manager.go`：帧格式、握手、PID 校验、解析缓冲、任务状态、输出游标、中断、终端/任务/输出事件源 | [protocol.md](protocol.md)；语义概览同步 [architecture.md](architecture.md)；事件清单同步 [api-events-mcp.md](api-events-mcp.md)；接口同步 [api-profiles-terminals.md](api-profiles-terminals.md)、[api-tasks-audit.md](api-tasks-audit.md) |
| `internal/sshx/dial.go`：认证方式、主机指纹回调、拨号错误 | [security.md](security.md)；错误码同步 [api.md](api.md) |
| `internal/secret/box.go`：加密算法、密钥长度、存储格式 | [security.md](security.md) |
| `web/`：页面、交互、共享组件与设计令牌、响应式阶梯、SSE 实时客户端与订阅、构建配置、开发代理 | [development.md](development.md)；影响接口契约时同步 [api.md](api.md) 及子文档；前端实时数据流同步 [architecture.md](architecture.md)；界面验收结论同步 [verification.md](verification.md) |
| `scripts/build.*`、`web/vite.config.ts`、`internal/web/assets.go`：构建流程、平台、嵌入、版本注入 | [deployment.md](deployment.md)、[development.md](development.md) |
| `CHANGELOG.md`：发版说明段落与版本推进流程 | [conventions.md](conventions.md)「版本与发布」、[deployment.md](deployment.md)「发版流程」 |
| `.gitattributes`、`.gitignore`：换行符与忽略规则 | [conventions.md](conventions.md)「已知的坑」、[development.md](development.md) |
| `.opencode/`、`opencode.json`：Agent 角色与模型配置 | [development.md](development.md) |
| `scripts/smoke.mjs`、`ssh-smoke.mjs`、`tests/ssh/`、`.github/workflows/` | [verification.md](verification.md)、[verification-procedures.md](verification-procedures.md)、[deployment.md](deployment.md) |
| 新增/调整文档文件或索引 | [AGENTS.md](../AGENTS.md)、[README.md](../README.md) |

文档要求：中文优先；术语保留原文时就近加中文说明；只描述当前状态，禁止 ADR 或变更历史；文档之间用相对链接互链，避免重复内容。发现文档与代码冲突时按 AGENTS.md 的模板上报，不要静默修改任一方。
