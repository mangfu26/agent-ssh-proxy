# 运行期：数据目录、自启动与系统服务

> 本文档覆盖数据目录、备份、升级、运行时依赖、登录自启动、以系统服务运行与首次使用顺序。构建、发版与启动参数（含分平台默认数据目录）见 [deployment.md](deployment.md)，远程部署拓扑见 [deployment-remote.md](deployment-remote.md)，安全边界见 [security.md](security.md)。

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

- 数据目录位置由 `--data-dir` 决定；省略时使用 [deployment.md](deployment.md)「启动参数」中的分平台默认路径。备份、迁移后让 `--data-dir` 指向恢复出来的目录即可。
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

## 自启动

在 Web 管理台「设置与接入」的「自启动」卡片或通过 `PUT /api/autostart`（契约见 [api-config-hosts.md](api-config-hosts.md)）可开启/关闭**当前用户登录时自动启动**。不需要管理员权限；注册由操作系统保存，数据库不保存相关字段，操作系统注册是唯一事实来源。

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

确保 `/var/lib/agent-ssh-proxy` 仅由 `agent-ssh` 可读写。远程访问通过反向代理或 SSH 隧道完成（见 [deployment-remote.md](deployment-remote.md)）。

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
