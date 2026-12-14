# 构建、部署与数据目录

> 本文档覆盖构建脚本、平台产物、启动参数、数据目录文件、备份迁移和远程部署拓扑。阅读时机：打包、上线、迁移、配置远程访问或恢复数据前。安全权衡见 [security.md](security.md)。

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

脚本默认先执行 `npm ci` 与 `npm run build`（后者包含 `vue-tsc --noEmit` 类型检查和 Vite 构建），产物写入 `internal/web/dist`，随后由 `go:embed` 打进二进制。Go 构建参数为 `-trimpath -ldflags "-s -w"`，输出到 `dist/<平台>-<架构>/`。

### 产物

**命名契约**：所有平台的二进制文件名固定为 `agent-ssh-proxy`（Windows 为 `agent-ssh-proxy.exe`），不带平台、架构或版本号后缀；平台信息只体现在 `dist/` 下的子目录名中。构建脚本以常量定义该文件名，CI 会校验产物文件名，防止命名被意外改动。

| 目标 | 产物路径 |
|---|---|
| Windows amd64 | `dist/windows-amd64/agent-ssh-proxy.exe` |
| Windows arm64 | `dist/windows-arm64/agent-ssh-proxy.exe` |
| Linux amd64 | `dist/linux-amd64/agent-ssh-proxy` |
| Linux arm64 | `dist/linux-arm64/agent-ssh-proxy` |
| macOS amd64 | `dist/darwin-amd64/agent-ssh-proxy` |
| macOS arm64 | `dist/darwin-arm64/agent-ssh-proxy` |

不带 `--all`/`-AllPlatforms` 时只构建当前主机平台。产物是单个可执行文件，Web 管理台已内嵌。

## 启动参数

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--listen` | `127.0.0.1:8080` | HTTP 监听地址（REST、MCP、Web 共用）。 |
| `--data-dir` | `./data` | 数据目录，保存数据库、令牌、主密钥和任务输出。 |
| `--allow-remote` | `false` | 允许监听非回环地址。 |

Go 的 `flag` 包同时接受单横线和双横线写法（`-listen` 与 `--listen` 等价）。

启动时会：

1. 校验 `--listen`；主机不是 `127.0.0.1`、`::1`、`localhost` 等回环地址且未传 `--allow-remote` 时拒绝启动。
2. 以 `0700` 创建数据目录。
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
data/
├─ api_token                 # 64 个十六进制字符的访问令牌，0600
├─ master.key                # 32 字节主密钥的十六进制文本，0600
├─ agent-ssh-proxy.db        # SQLite 主库
├─ agent-ssh-proxy.db-wal    # 运行时 WAL
├─ agent-ssh-proxy.db-shm    # 运行时共享内存索引
└─ output/
   └─ <task-id>.log          # 单任务原始输出，0600
```

- 没有额外的配置文件；运行参数只来自命令行。
- `api_token` 与 `master.key` 首次启动自动生成，绝不静默覆盖损坏文件。
- 数据库已存在但 `master.key` 缺失时，服务拒绝启动。
- 任务输出与审计不会自动清理；单任务输出上限 100 MiB，任务列表默认只返回最近 500 条。

### 备份

备份必须包含**整个数据目录**，尤其是 `master.key`：

1. 停止服务（推荐，保证 SQLite 与 WAL 一致）。
2. 复制整个数据目录到安全位置。
3. 恢复时把目录放回目标位置，保持权限，并通过 `--data-dir` 指向它。

只复制 `agent-ssh-proxy.db` 而遗漏 `master.key`，会导致凭据无法解密。主密钥丢失没有恢复手段。迁移到新机器时，整个目录与运行账户权限应一起迁移。

### 升级

替换可执行文件并保留原数据目录即可。启动时数据库迁移只创建缺失的表和索引，不会删除已有数据。升级前仍建议完整备份。

## 运行时依赖

- 单个二进制，无 Go、Node.js、系统 OpenSSH、外部数据库或前端 CDN 依赖。
- 只需要：一个监听端口、数据目录写权限，以及到目标主机的出站 TCP（SSH，默认 22）。
- SQLite 使用 `modernc.org/sqlite`（纯 Go），不需要 cgo 或系统 SQLite 库。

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
- 转发 `Authorization` 头。
- 不缓存 API 响应。

Nginx 片段：

```nginx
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
6. 打开终端提交命令，或从「设置与接入」复制 MCP 配置。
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
