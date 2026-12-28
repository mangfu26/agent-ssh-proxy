# 构建、发版与启动参数

> 本文档覆盖构建依赖、脚本、产物命名、发版流程（CI 校验与 Release 流水线）与启动参数。阅读时机：打包、发版或调整启动参数前。数据目录、备份、升级、登录自启动与系统服务见 [deployment-runtime.md](deployment-runtime.md)；远程部署拓扑见 [deployment-remote.md](deployment-remote.md)；安全权衡见 [security.md](security.md)。

## 构建

### 依赖

- Go：最低版本见 [go.mod](../go.mod)（当前 `go 1.27.1`）。
- Node.js：22.12+，**仅用于前端构建和开发**；运行时不需要 Node.js。
- 无需 C 编译器：构建固定 `CGO_ENABLED=0`，SQLite 使用纯 Go 实现。

### 脚本

Windows：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1
```

Linux / macOS：

```bash
bash scripts/build.sh
```

六平台交叉编译（Windows、Linux、macOS × amd64/arm64）：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1 -AllPlatforms
```

```bash
bash scripts/build.sh --all
```

跳过前端构建、复用 `internal/web/dist` 中已有产物：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1 -SkipFrontend
```

```bash
bash scripts/build.sh --skip-frontend
```

指定版本号（写入启动横幅与 `/healthz`，发版流水线使用；示例中的 `<版本>` 为 SemVer 版本号）：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1 -AllPlatforms -SkipFrontend -Version <版本>
```

```bash
bash scripts/build.sh --all --skip-frontend --version <版本>
```

不传 `-Version` / `--version` 时，构建直接使用 `internal/core/types.go` 中的 `core.Version`；传入时在 ldflags `-s -w` 之后追加 `-X agent-ssh-proxy/internal/core.Version=<版本>` 覆盖该值。`core.Version` 必须保持为包级 `var`（linker 的 `-X` 只作用于变量）。

脚本默认先执行 `npm ci` 与 `npm run build`（后者包含 `vue-tsc --noEmit` 类型检查和 Vite 构建），产物写入 `internal/web/dist`，随后由 `go:embed` 打进二进制。Go 构建参数为 `-trimpath -ldflags "-s -w"`，输出到 `dist/<平台>-<架构>/`。

### 产物

**命名契约**：所有平台的二进制文件名固定为 `agent-ssh-proxy`（Windows 为 `agent-ssh-proxy.exe`），不带平台、架构或版本号后缀；平台信息只体现在 `dist/` 下的子目录名中。构建脚本以常量定义该文件名，tag 发版流水线会校验产物文件名，防止命名被意外改动。普通推送与 PR 只跑检查，不产出构建产物；六平台产物与命名校验只在发版流水线执行。

| 目标 | 产物路径 |
|---|---|
| Windows amd64 | `dist/windows-amd64/agent-ssh-proxy.exe` |
| Windows arm64 | `dist/windows-arm64/agent-ssh-proxy.exe` |
| Linux amd64 | `dist/linux-amd64/agent-ssh-proxy` |
| Linux arm64 | `dist/linux-arm64/agent-ssh-proxy` |
| macOS amd64 | `dist/darwin-amd64/agent-ssh-proxy` |
| macOS arm64 | `dist/darwin-arm64/agent-ssh-proxy` |

不带 `--all`/`-AllPlatforms` 时只构建当前主机平台。产物是单个可执行文件，Web 管理台已内嵌。

## 发版流程

发版由 [.github/workflows/release.yml](../.github/workflows/release.yml) 驱动，只响应 `v*` tag 推送；普通分支推送与 PR 只运行检查（见 [development.md](development.md) 的 CI 章节），不产出构建产物。

版本号与 `CHANGELOG.md` 的推进规则（仅 SemVer、由 coding Agent 按代码变更自动推进、`CHANGELOG.md` 平时不维护、推进时由上一版本 tag 到 `HEAD` 的 git log 生成）见 [conventions.md](conventions.md)「版本与发布」。发版前按该流程完成：把 `internal/core/types.go` 的 `core.Version` 改成新版本（不带 `v` 前缀），用同一段 git log 生成 `CHANGELOG.md` 新版本段落并与版本号一并提交到 `main`，再在该提交上打 tag 并推送：

```bash
git tag v<版本>
git push origin v<版本>
```

CI 校验（任一失败都不会创建 Release）：

- tag 指向的提交必须在 `main` 上（`git merge-base --is-ancestor HEAD origin/main`）；
- tag 版本必须形如 `X.Y.Z` 或 `X.Y.Z-<后缀>`；
- tag 版本必须与 `core.Version` 完全一致，否则提示先 bump 再打 tag；
- `CHANGELOG.md` 必须存在以 `## [<版本>]` 开头的段落，并把它提取为 Release 正文（awk 逻辑：遇到下一个 `## [` 结束）。

**构建与测试**：安装 Go（版本取自 `go.mod`）与 Node.js 24，执行 `npm ci`、`npm run build`、`go test ./...`、`go vet ./...`，再用 `bash scripts/build.sh --all --skip-frontend --version <版本>` 交叉编译六平台（版本经 ldflags 注入）。产物文件名校验与本地构建一致：只能是 `agent-ssh-proxy` 或 `agent-ssh-proxy.exe`。

**打包与发布**：把 `dist/<平台>-<架构>/` 逐平台压缩为 `agent-ssh-proxy-<平台>-<架构>.zip`（zip 内保留 `<平台>-<架构>/agent-ssh-proxy[.exe]` 目录结构），然后用 `gh release create` 创建 tag 对应的 GitHub Release：标题为 tag 名，正文为 changelog 段落，附件为六个 zip。

版本号含 `-` 后缀（如 `v1.2.0-rc.1`）时发布为 prerelease（GitHub 标记为预发布，不会成为 `latest`）；否则为正式发布。禁止先打 tag 再生成或修改 `CHANGELOG.md` / 版本号：CHANGELOG 必须包含在 tag 指向的提交内。

**命名例外**：Release 附件 `agent-ssh-proxy-<平台>-<架构>.zip` 是唯一允许文件名携带平台/架构信息的地方，因为附件必须可区分平台。构建产物与其它打包文件仍遵循上面的命名契约，不带平台或版本后缀。

## 启动参数

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--listen` | `127.0.0.1:8080` | HTTP 监听地址（REST、MCP、Web 共用）。 |
| `--data-dir` | 系统标准配置目录下的 `agent-ssh-proxy` | 数据目录，保存数据库、令牌、主密钥和任务输出；显式传入时以该路径为准。 |
| `--allow-remote` | `false` | 允许监听非回环地址。 |
| `--version` | `false` | 打印版本（`agent-ssh-proxy <版本>`，版本来自 `core.Version`）后退出，不启动服务、不创建或修改任何文件。 |
| `--print-token` | `false` | 读取并校验数据目录中已有的 `api_token`，仅把访问令牌（管理员令牌）打印到标准输出后退出；只读，不启动服务、不打开数据库、不创建或修改任何文件。 |
| `--help` | — | 打印中文帮助后退出（`-h` 走同一用法）。 |

帮助信息为简体中文，所有参数统一以双横线展示（`--listen`、`--data-dir`、`--allow-remote`、`--version`、`--print-token`、`--help`）；Go 的 `flag` 包同时接受单横线和双横线写法（`-listen` 与 `--listen` 等价）。`--help` 与 `-h` 输出到标准输出并以退出码 0 结束；未知参数或非法值在标准错误输出错误提示与中文用法，并以非零退出码结束。开启登录自启动时，显式传入的启动参数会写入注册命令（见 [deployment-runtime.md](deployment-runtime.md)「自启动」）。

退出动作（不启动服务）：

- 处理顺序：`--help` 由参数解析最先处理；其余同时给出时 `--version` 优先于 `--print-token`；都未指定时才启动服务。
- `--version` 向标准输出打印单行 `agent-ssh-proxy <版本>` 后退出 0，不创建数据目录、令牌或密钥等任何文件。
- `--print-token` 向标准输出打印一行访问令牌（仅令牌字符串）后退出 0，支持与 `--data-dir` 组合，例如 `agent-ssh-proxy --data-dir ./data --print-token`，可重复执行，服务运行时也可执行（只读）。它只读取并校验数据目录中已有的 `api_token`（长度不少于 32 个字符且不含空白，与启动校验规则相同），不调用创建逻辑、不创建或修改任何文件或目录；数据目录或令牌不存在、或令牌文件损坏（过短、含空白、不可读）时在标准错误输出中文错误并以非零退出码结束，不会创建新令牌，也绝不覆盖损坏文件；错误信息不回显令牌内容。输出的令牌拥有完整管理权限，注意终端历史与日志泄露风险（见 [security.md](security.md)）。

省略 `--data-dir` 时使用 Go `os.UserConfigDir` 返回的系统标准配置目录：

| 平台 | 默认数据目录 |
|---|---|
| Windows | `%AppData%\agent-ssh-proxy` |
| Linux | `~/.config/agent-ssh-proxy`（遵循 `XDG_CONFIG_HOME`） |
| macOS | `~/Library/Application Support/agent-ssh-proxy` |

首次启动自动创建该目录；目录已存在时直接使用。需要把数据放在其它位置（例如部署到 `/var/lib/agent-ssh-proxy` 或沿用已有的 `./data`）时，显式传入 `--data-dir`，或把整个目录迁移到新位置。

实际启动服务时会（`--help`、`--version`、`--print-token` 在此之前已按上节处理并退出）：

1. 校验 `--listen`；主机不是 `127.0.0.1`、`::1`、`localhost` 等回环地址且未传 `--allow-remote` 时拒绝启动。
2. 创建数据目录（已存在则直接使用），权限 `0700`（POSIX 语义；Windows 上见 [security.md](security.md)）。
3. 加载或创建 `api_token` 与 `master.key`。
4. 打开 SQLite 并执行幂等迁移；把残留的活动终端标为 `disconnected`，未完成任务标为 `unknown`。
5. 启动终端管理器与 HTTP 服务，打印版本、监听地址、管理台链接（含 `#token=`）、MCP 地址和数据目录。
6. 收到 Ctrl-C / SIGTERM 后优雅关闭 HTTP，并断开所有终端。

示例：

```powershell
.\dist\windows-amd64\agent-ssh-proxy.exe --listen 127.0.0.1:8080 --data-dir .\data
```

```bash
chmod +x ./dist/linux-amd64/agent-ssh-proxy
./dist/linux-amd64/agent-ssh-proxy --listen 127.0.0.1:8080 --data-dir ./data
```

## 运行期与远程部署文档

- 数据目录文件清单、备份、升级、运行时依赖、登录自启动（机制/注册位置/命令与 stale/平台注意/与系统服务关系）、以系统服务运行（示例）与首次使用顺序：见 [deployment-runtime.md](deployment-runtime.md)。
- 远程部署拓扑 A–D（仅本机、SSH 隧道、HTTPS 反向代理、直接监听非回环）：见 [deployment-remote.md](deployment-remote.md)。
