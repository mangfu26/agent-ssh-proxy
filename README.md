# Agent SSH Proxy

为 AI Agent 提供 SSH 运维能力的跨平台单二进制服务，内置中文 Web 管理台。程序直接连接 Linux 主机，运行时不需要 Go、Node.js 或系统 OpenSSH。

## 功能特性

- **主机与连接身份**：一个主机可配置多个远端用户，凭据可以跨主机复用。
- **两种认证**：用户名＋密码、用户名＋私钥；支持带解密口令的私钥。
- **服务器指纹确认**：首次连接或主机密钥变更时，在 Web 中显式确认。
- **有状态终端**：远端 PTY（pseudo-terminal，伪终端）与持续 Shell，保留 `cd`、`export` 等会话状态；每主机默认最多 10 个活动终端，可在设置中调整。
- **异步命令任务**：提交、状态查询、增量输出、前台任务中断、请求幂等。
- **审计**：记录配置操作、连接、命令、输出与结果；敏感凭据不通过 API 回显。
- **中文 Web 管理台**：概览、主机、凭据、终端、任务、审计和接入配置。
- **MCP 接入**：Agent 通过 Streamable HTTP 接入，复用同一执行内核。MCP（Model Context Protocol，模型上下文协议）是 Agent 调用外部工具的通用协议。
- **审批扩展点**：执行策略接口预留允许、拒绝、等待；默认允许执行。
- **登录自启动**：可在「设置与接入」一键开启当前用户登录时自动启动（Windows Run 键、macOS LaunchAgent、Linux systemd 用户服务或 XDG autostart），无需管理员权限，详见 [docs/deployment-runtime.md](docs/deployment-runtime.md)。

## 下载与启动

### 1. 下载

打开 GitHub Releases 页面下载对应平台的 zip 附件：

<https://github.com/mangfu26/agent-ssh-proxy/releases>

每个版本提供六个附件，命名为 `agent-ssh-proxy-<平台>-<架构>.zip`：

| 平台 | 架构 | 附件 |
|---|---|---|
| Windows | x64 / amd64 | `agent-ssh-proxy-windows-amd64.zip` |
| Windows | arm64 | `agent-ssh-proxy-windows-arm64.zip` |
| Linux | x64 / amd64 | `agent-ssh-proxy-linux-amd64.zip` |
| Linux | arm64 | `agent-ssh-proxy-linux-arm64.zip` |
| macOS | Intel（amd64） | `agent-ssh-proxy-darwin-amd64.zip` |
| macOS | Apple Silicon（arm64） | `agent-ssh-proxy-darwin-arm64.zip` |

不确定架构时：Windows 常见电脑选 `windows-amd64`；macOS 的 M 系列芯片选 `darwin-arm64`，Intel 机型选 `darwin-amd64`；Linux 服务器可用 `uname -m` 查看（`x86_64` 选 amd64，`aarch64` 选 arm64）。

### 2. 解压

把 zip 解压到任意目录。压缩包内保留 `<平台>-<架构>/` 子目录，解压后得到单个可执行文件 `agent-ssh-proxy`（Windows 为 `agent-ssh-proxy.exe`），Web 管理台已内嵌，无需其它文件。

### 3. 运行

在解压后的上级目录执行对应命令（不使用 `--data-dir` 时数据放在系统默认配置目录）：

Windows（PowerShell 或命令提示符）：

```powershell
.\windows-amd64\agent-ssh-proxy.exe
```

Linux：

```bash
chmod +x ./linux-amd64/agent-ssh-proxy
./linux-amd64/agent-ssh-proxy
```

macOS Apple Silicon（Intel 机型路径为 `./darwin-amd64/agent-ssh-proxy`）：

```bash
chmod +x ./darwin-arm64/agent-ssh-proxy
./darwin-arm64/agent-ssh-proxy
```

按实际解压出的子目录名替换路径。可选启动参数：

- `--listen`：HTTP 监听地址，默认 `127.0.0.1:8080`（Web 管理台、REST 与 MCP 共用）。
- `--data-dir`：数据目录，指定后数据保存到该目录，例如 `--data-dir ./data`。
- `--allow-remote`：默认 `false`；仅在监听非回环地址时才需要开启。
- `--print-token`：把数据目录中已有的访问令牌（管理员令牌）打印到标准输出后退出，不启动服务、不创建或修改任何文件；可与 `--data-dir` 组合，例如 `agent-ssh-proxy --data-dir ./data --print-token`。
- `--version`：打印版本后退出，不创建任何文件。
- `--help`：打印中文帮助后退出；所有参数统一以双横线展示（解析时也兼容单横线写法）。

省略 `--data-dir` 时的默认数据目录：

| 平台 | 默认数据目录 |
|---|---|
| Windows | `%AppData%\agent-ssh-proxy` |
| Linux | `~/.config/agent-ssh-proxy`（遵循 `XDG_CONFIG_HOME`） |
| macOS | `~/Library/Application Support/agent-ssh-proxy` |

启动后终端日志会打印管理台链接，其中带 `#token=` 的令牌用于初始化浏览器会话，直接用浏览器打开该链接即可，无需手工输入令牌。首次启动会自动创建访问令牌和凭据加密主密钥，Web 不依赖第三方 CDN。按 `Ctrl-C`（或发送 `SIGTERM`）可优雅停止服务。

首次启动之后要再次查看访问令牌，可执行 `--print-token`（数据目录非默认时同时传 `--data-dir`），例如 `.\windows-amd64\agent-ssh-proxy.exe --data-dir .\data --print-token`。它只读取并校验已有的 `api_token` 文件，不启动服务、不创建或修改任何文件，服务运行时也可执行；令牌不存在或文件损坏时报错退出且不会覆盖文件。该令牌拥有完整管理权限，注意不要写入共享终端历史或日志。

**升级**：下载新版 zip，用新的可执行文件替换旧的，保留原数据目录即可，数据库迁移不会删除已有数据。升级前建议先备份整个数据目录。更多细节见 [docs/deployment-runtime.md](docs/deployment-runtime.md)。

## 首次使用

1. 在「凭据」添加密码或导入 SSH 私钥。
2. 在「主机」添加服务器地址与端口。
3. 为主机添加「连接身份」，选择用户名与凭据。
4. 测试连接，核对并确认服务器指纹。
5. 打开终端，提交命令，或在「设置与接入」复制 MCP 配置供 Agent 使用，并调整空闲超时、终端上限和单任务输出上限。
6. 在「任务」查看输出与结果，在「审计」查询操作记录。

例如连续提交以下任务，可以验证终端状态保持：

```bash
cd /tmp
export AGENT_DEMO=hello
```

```bash
pwd
printf '%s\n' "$AGENT_DEMO"
```

## MCP 接入

服务地址默认是 `http://127.0.0.1:8080/mcp`，使用：

```http
Authorization: Bearer <服务访问令牌>
```

支持 HTTP MCP 的客户端通常可以使用类似配置；具体字段以客户端要求为准：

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

提供的工具：

| 工具 | 用途 |
|---|---|
| `hosts_list` | 列出已配置主机 |
| `profiles_list` | 列出连接身份 |
| `terminals_list` | 查询终端 |
| `terminals_open` | 打开终端 |
| `terminals_close` | 关闭终端 |
| `commands_run` | 提交异步命令 |
| `commands_status` | 查询任务状态和退出码 |
| `commands_output` | 按字节游标增量读取输出 |
| `commands_interrupt` | 请求中断前台任务 |

推荐给 Agent 的操作约定：

> 先查询主机和连接身份，再打开终端。每个终端同一时间只执行一个任务，需并发时创建不同终端。命令提交后使用任务 ID 查询结果；输出从 offset=0 开始，之后使用 next_offset 继续读取。重试提交同一请求时复用 request_id。unknown 表示无法确认远端结果，应检查实际状态，不要直接重复部署。完成后关闭不再使用的终端。

## 使用限制

- 当前版本面向 Linux 上的 POSIX 风格 Shell（如 sh、bash、zsh）；不提供全屏交互程序的人类接管。
- 密码用于 SSH 登录。当前版本没有交互式 sudo 密码输入流程；需要提权的自动化命令应使用服务器已配置好的非交互方式，例如 `sudo -n ...`。
- 默认加载远端用户 Shell 的启动环境；自定义连接初始化脚本可用于进入工作目录等操作。
- SSH 断连或程序重启不会假装恢复原 Shell。无法确认结果的任务记为 `unknown`；远端进程是否继续运行取决于服务器及命令行为。
- 一次等待超时不等于远端命令已经停止；中断请求也需要通过后续任务状态确认结果。
- 原始输出保留在服务数据目录，Web 展示时可清理 ANSI 控制序列。命令与输出可能包含业务数据。
- 单任务输出默认最多保留 100 MiB，达到上限后继续排空远端输出并记录截断；当前版本尚无全局存储配额或自动清理历史的管理功能。
- 任务、终端与审计历史支持游标分页（管理台按首屏页大小通过「加载更多」显式翻页）；`GET /api/tasks` 默认返回最近 500 条（最大 1000），历史仍保存在数据库中，当前版本没有全局存储配额或自动清理历史的管理功能。
- 终端上限按已配置的主机 ID 计数，默认 10 个，可在设置中调整；重复配置同一地址属于不同主机条目。
- 审批接口是扩展点，当前版本没有完整的人类审批工作流。
- 当前版本不读取 `~/.ssh/config`，不依赖系统 SSH Agent，也不提供跳板机配置。

## 数据与备份

默认数据目录为上文「下载与启动」所列的分平台系统配置目录，数据也可以放在 `--data-dir` 指定的任意目录。数据目录中包含访问令牌（`api_token`）、加密主密钥（`master.key`）、SQLite 数据库和任务输出文件；凭据使用 AES-GCM 加密，本地加密主要避免凭据明文出现在数据库中，数据目录及其密钥仍应由运行服务的账户保护。

**备份与迁移时必须保留整个数据目录，包括加密主密钥 `master.key`。** 只复制数据库而遗漏主密钥会导致已有凭据无法解密，主密钥丢失后没有恢复手段。

发现损坏的 `api_token` 或 `master.key` 时，程序会报错停止，不会自动覆盖；已有数据库缺失主密钥时也会停止，避免生成无法解密原凭据的新密钥。请勿让多个服务进程共用同一个数据目录。当前是单管理员令牌模型，尚未实现多用户权限隔离；请求中的 `actor_id`、`agent_id` 用于来源标记，不是独立的用户认证。数据目录结构、备份与迁移步骤见 [docs/deployment-runtime.md](docs/deployment-runtime.md)，安全模型见 [docs/security.md](docs/security.md)。

## 远程访问与长期运行

默认仅监听 `127.0.0.1`，管理台与 MCP 只在本机访问。需要远程访问时，推荐保持回环监听并通过 SSH 本地转发（`ssh -N -L 8080:127.0.0.1:8080 user@server`）访问，或由同机的 HTTPS 反向代理终止 TLS 后转发到 `127.0.0.1:8080`；服务本身不终止 TLS，直接监听非回环地址时必须显式配置 `--allow-remote` 并由 TLS 或可信网络保护。Linux 上可用 systemd 作为系统服务长期运行；个人工作站可在设置页开启当前用户登录自启动。SSH 隧道与反向代理配置见 [docs/deployment-remote.md](docs/deployment-remote.md)，自启动与 systemd 示例见 [docs/deployment-runtime.md](docs/deployment-runtime.md)。

## 参与开发

开发环境搭建、目录结构与前端设计系统见 [docs/development.md](docs/development.md)；编码、测试、提交与版本发布约定见 [docs/conventions.md](docs/conventions.md)；可重复的验证命令见 [docs/verification-procedures.md](docs/verification-procedures.md)；源码构建脚本、六平台产物与发版流程见 [docs/deployment.md](docs/deployment.md)。接口契约见 [docs/api.md](docs/api.md)，当前验证状态与已知限制见 [docs/verification.md](docs/verification.md)。
