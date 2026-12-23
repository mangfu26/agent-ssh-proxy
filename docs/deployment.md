# 构建、部署与数据目录

> 本文档覆盖构建脚本、平台产物、发版流程、启动参数、数据目录文件、备份迁移和远程部署拓扑。阅读时机：打包、发版、上线、迁移、配置远程访问或恢复数据前。安全权衡见 [security.md](security.md)。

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

指定版本号（写入启动横幅与 `/healthz`，发版流水线使用）：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1 -AllPlatforms -SkipFrontend -Version 0.6.0
```

```bash
bash scripts/build.sh --all --skip-frontend --version 0.6.0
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

1. **bump 版本并写发版说明**：把 `internal/core/types.go` 的 `core.Version` 改成新版本（不带 `v` 前缀），并在 [CHANGELOG.md](../CHANGELOG.md) 增加 `## [<版本>] - <日期>` 段落。
2. **合入 main**：把上述改动提交并合入 `main`。
3. **打 tag 并推送**：tag 名为 `v<版本>`（如 `v0.6.0`），指向 `main` 上包含该版本改动的提交：

   ```bash
   git tag v0.6.0
   git push origin v0.6.0
   ```

4. **CI 校验**（任一失败都不会创建 Release）：
   - tag 指向的提交必须在 `main` 上（`git merge-base --is-ancestor HEAD origin/main`）；
   - tag 版本必须形如 `X.Y.Z` 或 `X.Y.Z-<后缀>`；
   - tag 版本必须与 `core.Version` 完全一致，否则提示先 bump 再打 tag；
   - `CHANGELOG.md` 必须存在以 `## [<版本>]` 开头的段落，并把它提取为 Release 正文。
5. **构建与测试**：安装 Go（版本取自 `go.mod`）与 Node.js 24，执行 `npm ci`、`npm run build`、`go test ./...`、`go vet ./...`，再用 `bash scripts/build.sh --all --skip-frontend --version <版本>` 交叉编译六平台（版本经 ldflags 注入）。产物文件名校验与本地构建一致：只能是 `agent-ssh-proxy` 或 `agent-ssh-proxy.exe`。
6. **打包与发布**：把 `dist/<平台>-<架构>/` 逐平台压缩为 `agent-ssh-proxy-<平台>-<架构>.zip`（zip 内保留 `<平台>-<架构>/agent-ssh-proxy[.exe]` 目录结构），然后用 `gh release create` 创建 tag 对应的 GitHub Release：标题为 tag 名，正文为 changelog 段落，附件为六个 zip。

版本号含 `-` 后缀（如 `v0.5.0-rc.1`）时发布为 prerelease（GitHub 标记为预发布，不会成为 `latest`）；否则为正式发布。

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

帮助信息为简体中文，所有参数统一以双横线展示（`--listen`、`--data-dir`、`--allow-remote`、`--version`、`--print-token`、`--help`）；Go 的 `flag` 包同时接受单横线和双横线写法（`-listen` 与 `--listen` 等价）。`--help` 与 `-h` 输出到标准输出并以退出码 0 结束；未知参数或非法值在标准错误输出错误提示与中文用法，并以非零退出码结束。开启登录自启动时，显式传入的启动参数会写入注册命令（见下文「自启动」）。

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

## 数据目录

```text
agent-ssh-proxy/             # 默认数据目录，或 --data-dir 指定的目录
├─ api_token                 # 64 个十六进制字符的访问令牌，0600
├─ master.key                # 32 字节主密钥的十六进制文本，0600
├─ agent-ssh-proxy.db        # SQLite 主库
├─ agent-ssh-proxy.db-wal    # 运行时 WAL
├─ agent-ssh-proxy.db-shm    # 运行时共享内存索引
└─ output/
   └─ <task-id>.log          # 单任务原始输出，0600
```

- 数据目录位置由 `--data-dir` 决定；省略时使用上文的分平台默认路径。备份、迁移后让 `--data-dir` 指向恢复出来的目录即可。
- 没有额外的配置文件；运行参数只来自命令行，运行时设置保存在数据库中。
- `api_token` 与 `master.key` 首次启动自动生成，绝不静默覆盖损坏文件。
- 数据库已存在但 `master.key` 缺失时，服务拒绝启动。
- 任务输出与审计不会自动清理；单任务输出上限默认 100 MiB，可在设置中调整；任务列表默认只返回最近 500 条。

### 备份

备份必须包含**整个数据目录**，尤其是 `master.key`：

1. 停止服务（推荐，保证 SQLite 与 WAL 一致）。
2. 复制整个数据目录到安全位置。
3. 恢复时把目录放回目标位置，保持权限，并通过 `--data-dir` 指向它。

只复制 `agent-ssh-proxy.db` 而遗漏 `master.key`，会导致凭据无法解密。主密钥丢失没有恢复手段。迁移到新机器时，整个目录与运行账户权限应一起迁移。

### 升级

替换可执行文件并保留原数据目录即可。默认数据目录位置不随升级改变，继续使用原有 `--data-dir`（或保持默认路径）就能读到旧数据。启动时数据库迁移只创建缺失的表和索引，不会删除已有数据。升级前仍建议完整备份。

## 运行时依赖

- 单个二进制，无 Go、Node.js、系统 OpenSSH、外部数据库或前端 CDN 依赖。
- 只需要：一个监听端口、数据目录写权限，以及到目标主机的出站 TCP（SSH，默认 22）。
- SQLite 使用 `modernc.org/sqlite`（纯 Go），不需要 cgo 或系统 SQLite 库。
- 条件性依赖（仅开启登录自启动时相关）：Windows 依赖系统自带的 PowerShell（`powershell.exe`）执行注册命令；Linux 的 systemd 用户服务机制依赖 `systemctl --user` 可用，不可用时回退到 XDG autostart 桌面项，不调用外部命令；macOS 不调用外部命令。未开启自启动时这些依赖都不需要。详见下文「自启动」。

## 远程部署拓扑

服务本身不终止 TLS。浏览器与 MCP 客户端都携带 Bearer 令牌，远程链路必须由外部设施保护。

### 拓扑 A：仅本机（默认）

服务监听 `127.0.0.1`，管理台与 MCP 只在本机访问。适合单机运维和个人使用；无需 `--allow-remote`。

### 拓扑 B：SSH 隧道

服务仍监听回环地址，通过 SSH 本地转发访问：

```bash
ssh -N -L 8080:127.0.0.1:8080 user@server
```

随后在本机打开 `http://127.0.0.1:8080`。不需要开放额外端口，也不需要 `--allow-remote`。

### 拓扑 C：HTTPS 反向代理

由同机的 Nginx/Caddy 等代理终止 TLS，上游指向 `127.0.0.1:8080`；服务保持回环监听，不需要 `--allow-remote`。

代理必须：

- 保留原始 `Host`（例如 Nginx `proxy_set_header Host $http_host;`，保留非默认端口）。服务用 `Host` 与浏览器 `Origin` 做同源比较；把 `Host` 改成 `127.0.0.1:8080` 会导致 `403 origin_forbidden`。
- 转发 `Authorization` 与 `Last-Event-ID` 请求头（代理默认透传，不要剥离）。
- 不缓存 API 响应。
- 对 `GET /api/events`（SSE 长连接）关闭响应缓冲与压缩，并设置足够长的读超时：事件帧必须在下发时立即到达浏览器，缓冲或压缩会攒批延迟甚至长时间不下发。服务端响应已带 `X-Accel-Buffering: no`，仍建议为 `/api/events` 单独配置 `proxy_buffering off` 与 `gzip off`；读超时应明显大于 15 秒心跳间隔（例如 1 小时或更长）。
- Caddy 等默认逐帧流式转发的代理可直接使用；请避免为 `/api/events` 启用会缓冲的编码/压缩，并确认空闲超时不会在 15 秒心跳前断开连接。

Nginx 片段：

```nginx
location = /api/events {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_http_version 1.1;
    proxy_set_header Connection "";
    proxy_buffering off;
    proxy_cache off;
    gzip off;
    proxy_read_timeout 3600s;
}

location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 120s;
}
```

服务同时接受 `http`/`https` 的 Origin scheme，因此 HTTPS 代理转到 HTTP 上游不需要额外开关。若代理与服务不在同一台机器，可让服务监听内网地址并加 `--allow-remote`，再用防火墙只允许代理访问。

### 拓扑 D：直接监听非回环地址（不推荐）

```bash
./agent-ssh-proxy --listen 0.0.0.0:8080 --allow-remote
```

此时令牌、命令与输出均以明文经过网络；只应在完全隔离、可信的网络中使用。即使有同源检查，也不能替代 TLS 与网络隔离。

## 自启动

在 Web 管理台「设置与接入」的「自启动」卡片或通过 `PUT /api/autostart`（契约见 [api.md](api.md)）可开启/关闭**当前用户登录时自动启动**。不需要管理员权限；注册由操作系统保存，数据库不保存相关字段，操作系统注册是唯一事实来源。

### 机制与注册位置

| 平台 | `mechanism` | 注册位置 | 说明 |
|---|---|---|---|
| Windows | `windows-run-key` | 注册表 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 的字符串值 `AgentSshProxy` | 值为 `powershell.exe -NoProfile -NonInteractive -WindowStyle Hidden -Command "Start-Process -FilePath '...' -ArgumentList ... -WindowStyle Hidden"`，以隐藏窗口启动；不调用计划任务或系统服务。 |
| macOS | `macos-launch-agent` | `~/Library/LaunchAgents/com.agent-ssh-proxy.plist` | LaunchAgent（登录代理）属性列表，`ProgramArguments` 为可执行文件绝对路径与参数，`RunAtLoad` 为 `true`。不调用 `launchctl`，下次登录生效。 |
| Linux | `linux-systemd-user` | `~/.config/systemd/user/agent-ssh-proxy.service`（遵循 `XDG_CONFIG_HOME`） | 用户服务单元（systemd user unit），`Restart=on-failure`、`RestartSec=3`、`WantedBy=default.target`；开启时执行 `systemctl --user daemon-reload` 与 `enable`。`systemctl --user show-environment` 探测成功（5 秒超时）才使用此机制。 |
| Linux | `linux-xdg-autostart` | `~/.config/autostart/agent-ssh-proxy.desktop` | XDG autostart（桌面环境自动启动项）；`systemctl --user` 不可达时的回退机制，仅桌面登录时触发。 |

Linux 的 `GET /api/autostart` 会同时检查 systemd 用户单元与 XDG 桌面项：systemd 可用且单元存在并处于 `enabled` 时报告 `linux-systemd-user`；否则若桌面项存在则报告 `linux-xdg-autostart`；关闭时两处注册都删除。

### 注册命令与 stale

注册命令 = 当前二进制的绝对路径（解析符号链接）+ 启动时**显式传入**的参数，固定顺序为 `--listen`、`--data-dir`、`--allow-remote`：

- 未显式传入的参数不会写入注册，登录时按默认值生效；相对路径的 `--data-dir` 会被转换为绝对路径。
- `--allow-remote` 只在显式传入且为真时写入；一旦写入，每次登录都会以该参数监听非回环地址，开启时审计事件会追加警告。
- `--version`、`--print-token`、`--help` 属于退出动作，不会写入注册命令。
- 访问令牌与主密钥不进注册命令，仍从数据目录读取。
- 可执行文件位于系统临时目录（`os.TempDir()`，例如 `go run` 生成的临时二进制）时拒绝开启（`autostart_transient_executable`），避免登录时命令已消失。

已开启后，如果移动了二进制或改变了启动参数，已注册命令与当前渲染结果不一致，状态返回 `stale: true`；重新开启（Web 上「重新开启以修复」或 `PUT {"enabled":true}`）会覆盖旧注册。关闭只删除上述注册位置中的条目/文件，不影响数据目录。

### 平台注意事项

- **Windows**：登录时由注册表 Run 项调用 PowerShell 以隐藏窗口启动，登录瞬间可能极短暂地闪现控制台窗口。Run 键 + PowerShell 隐藏启动属于常见持久化模式，个别杀毒软件可能以启发式规则关注或拦截；若被拦截，可在安全软件中放行，或改用「以系统服务运行」等外部方式。修改当前用户 Run 键不需要管理员权限。
- **macOS**：只写入 LaunchAgent 文件，不调用 `launchctl`；开启/关闭在下次登录时生效。首次在新路径的二进制上开启后，请在下次登录确认运行状态。
- **Linux**：systemd 用户服务随用户会话启动；没有登录会话的服务器需额外执行 `loginctl enable-linger <用户名>` 才能开机即启动（可能需管理员权限），设置页在 `linux-systemd-user` 机制下会显示该提示。systemd 不可用时的 XDG autostart 需要图形桌面环境登录才会触发。

### 与「以系统服务运行」的关系

「自启动」是当前用户登录级的便捷开关，适合个人工作站或长期登录的账户，不提升权限。需要开机即运行、独立账户、系统级重启策略或无需用户登录时，应按下文「以系统服务运行（示例）」手动配置系统级 systemd 服务，且不要同时开启登录自启动，避免同一数据目录被两个进程同时使用。

## 以系统服务运行（示例）

Linux 上可用 systemd 管理，保持回环监听并使用专用账户：

```ini
[Unit]
Description=Agent SSH Proxy
After=network-online.target

[Service]
User=agent-ssh
Group=agent-ssh
ExecStart=/usr/local/bin/agent-ssh-proxy --listen 127.0.0.1:8080 --data-dir /var/lib/agent-ssh-proxy
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
```

确保 `/var/lib/agent-ssh-proxy` 仅由 `agent-ssh` 可读写。远程访问通过反向代理或 SSH 隧道完成。

## 首次使用顺序

1. 启动服务，打开日志中的 `#token=` 管理链接。
2. 添加凭据（密码或私钥）。
3. 添加主机（地址、端口）。
4. 为主机添加连接身份（用户名、凭据）。
5. 测试连接，核对并确认服务器指纹。
6. 打开终端提交命令，或从「设置与接入」复制 MCP 配置、调整空闲超时、终端上限与单任务输出上限，并按需开启登录自启动。
7. 在任务与审计页面查看结果和记录。

MCP 客户端配置示例：

```json
{
  "mcpServers": {
    "agent-ssh-proxy": {
      "url": "http://127.0.0.1:8080/mcp",
      "headers": {
        "Authorization": "Bearer <服务访问令牌>"
      }
    }
  }
}
```
