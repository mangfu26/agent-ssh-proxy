# Agent SSH Proxy

为 AI Agent 提供 SSH 运维能力的跨平台 Go 服务，内置中文 Web 管理台。程序使用 SSH 库直接连接 Linux 主机，运行时不需要 Node.js、Go 或系统 OpenSSH。

## 第一版功能

- **主机与连接身份**：一个主机可配置多个远端用户，凭据可以跨主机复用。
- **两种认证**：用户名＋密码、用户名＋私钥；支持带解密口令的私钥。
- **服务器指纹确认**：首次连接或主机密钥变更时，在 Web 中显式确认。
- **有状态终端**：远端 PTY 与持续 Shell，保留 `cd`、`export` 等会话状态；每主机默认最多 10 个活动终端，可在设置中调整。
- **异步命令任务**：提交、状态查询、增量输出、前台任务中断、请求幂等。
- **审计**：记录配置操作、连接、命令、输出与结果；敏感凭据不通过 API 回显。
- **中文 Web 管理台**：概览、主机、凭据、终端、任务、审计和接入配置。
- **MCP**：Agent 通过 Streamable HTTP 接入，复用同一执行内核。
- **审批扩展点**：执行策略接口预留允许、拒绝、等待；默认允许执行。

## 启动

构建产物位于 `dist/<平台>-<架构>/`，二进制文件名固定为 `agent-ssh-proxy`（Windows 为 `agent-ssh-proxy.exe`），不带平台或版本号后缀。已发布版本从仓库的 GitHub Releases 页面下载按平台打包的 `agent-ssh-proxy-<平台>-<架构>.zip`。

Windows：

```powershell
.\dist\windows-amd64\agent-ssh-proxy.exe --listen 127.0.0.1:8080 --data-dir .\data
```

Linux：

```bash
chmod +x ./dist/linux-amd64/agent-ssh-proxy
./dist/linux-amd64/agent-ssh-proxy --listen 127.0.0.1:8080 --data-dir ./data
```

macOS Apple Silicon：

```bash
chmod +x ./dist/darwin-arm64/agent-ssh-proxy
./dist/darwin-arm64/agent-ssh-proxy --listen 127.0.0.1:8080 --data-dir ./data
```

打开启动日志中的管理链接。首次启动自动创建访问令牌和凭据加密主密钥，管理链接的 `#token=...` 用于初始化浏览器会话。Web 不依赖第三方 CDN。

### 首次使用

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

## 运行边界

- 第一版面向 Linux 上的 POSIX 风格 Shell（如 sh、bash、zsh）；不提供全屏交互程序的人类接管。
- 密码用于 SSH 登录。第一版没有交互式 sudo 密码输入流程；需要提权的自动化命令应使用服务器已配置好的非交互方式，例如 `sudo -n ...`。
- 默认加载远端用户 Shell 的启动环境；自定义连接初始化脚本可用于进入工作目录等操作。
- SSH 断连或程序重启不会假装恢复原 Shell。无法确认结果的任务记为 `unknown`；远端进程是否继续运行取决于服务器及命令行为。
- 一次等待超时不等于远端命令已经停止；中断请求也需要通过后续任务状态确认结果。
- 原始输出保留在服务数据目录，Web 展示时可清理 ANSI 控制序列。命令与输出可能包含业务数据。
- 单任务输出默认最多保留 100 MiB，达到上限后继续排空远端输出并记录截断；当前版本尚无全局存储配额或自动清理历史的管理功能。
- 任务列表默认返回最近 500 条。历史仍保存在数据库中，第一版管理台尚无历史分页。
- 终端上限按已配置的主机 ID 计数，默认 10 个，可在设置中调整；重复配置同一地址属于不同主机条目。
- 审批接口是扩展点，第一版没有完整的人类审批工作流。
- 本版不读取 `~/.ssh/config`，不依赖系统 SSH Agent，也不提供跳板机配置。

## 数据与部署

默认数据目录为系统标准配置目录下的 `agent-ssh-proxy`（Go `os.UserConfigDir`），可用 `--data-dir` 指向其它位置。SQLite 保存配置、运行时设置、任务和审计索引；任务输出落盘；凭据使用 AES-GCM 加密。分平台默认路径与迁移要求见 [docs/deployment.md](docs/deployment.md)。

**备份与迁移时应保留整个数据目录，包括加密主密钥。** 主密钥丢失后无法解密已有凭据。本地加密主要避免凭据明文出现在数据库中，数据目录及其密钥仍应由运行服务的账户保护。

访问令牌位于数据目录的 `api_token`，加密主密钥位于 `master.key`。发现损坏的令牌或密钥时，程序会报错停止，不会自动覆盖。已有数据库缺失主密钥时也会停止，避免生成无法解密原凭据的新密钥。请勿让多个服务进程共用同一个数据目录。

默认仅监听 `127.0.0.1`。部署为统一入口时，需要显式配置 `--allow-remote`，并通过 HTTPS 反向代理对外提供服务。当前是单管理员令牌模型，尚未实现多用户权限隔离；请求中的 `actor_id`、`agent_id` 用于来源标记，不是独立的用户认证。

## 从源码构建

需要 Go（最低版本见 `go.mod`）和 Node.js 22.12+，Node.js **只用于前端开发与构建**。

Windows：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1
```

Linux / macOS：

```bash
bash scripts/build.sh
```

构建六种平台产物（Windows、Linux、macOS，各 amd64 / arm64）：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1 -AllPlatforms
```

```bash
bash scripts/build.sh --all
```

脚本先构建 Vue，再通过 `go:embed` 嵌入二进制，使用 `CGO_ENABLED=0`。`-SkipFrontend` / `--skip-frontend` 复用已有前端产物；`-Version` / `--version` 可覆盖版本号（默认使用 `internal/core/types.go` 中的 `core.Version`）。发版说明见 [docs/deployment.md](docs/deployment.md)。

### 本地开发

后端：

```bash
go run ./cmd/agent-ssh-proxy --data-dir ./data
```

前端（另开终端）：

```bash
cd web
npm ci
npm run dev
```

Vite 将 API 请求代理到 `127.0.0.1:8080`。使用后端启动日志中的令牌登录前端开发页面。

### 检查

```bash
go test ./...
go vet ./...
```

```bash
cd web
npm run build
```

跨平台编译通过不等于在所有操作系统和真实 SSH 服务器上完成运行验证。测试结果及当前限制见 [docs/verification.md](docs/verification.md)。

HTTP 接口说明见 [docs/api.md](docs/api.md)，真实 Linux SSH 验证设施见 [tests/ssh/README.md](tests/ssh/README.md)。

## 目录结构

```text
cmd/agent-ssh-proxy/   可执行程序入口
internal/             Go 服务内核、持久化与 SSH 实现
internal/web/         嵌入式前端资源
web/                  Vue 3 + TypeScript 源码
scripts/              跨平台构建脚本
docs/                 接口与验证说明
```
