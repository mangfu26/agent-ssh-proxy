# 真实 SSH 端到端测试设施

这里提供一个可重复的本地 SSH 容器 fixture，以及配套的黑盒脚本
`scripts/ssh-smoke.mjs`。脚本通过 HTTP API 驱动服务，验证真实 Linux 远端
PTY 上的状态保持、退出码、中断、双认证、指纹确认和终端数量限制，而不是只跑
模拟层测试。

当前记录：**Docker 引擎在本机不可达（Docker Desktop 管道不存在），fixture 与
脚本尚未真实 build/run。** 文案按可执行步骤编写，待 Docker 可用后在 Linux
容器上补做运行验证。

## 边界与安全

- 只用于测试：容器账户 `agenttest` 的密码是 fixture 专用值，私钥也是每次启动
  新生成的临时密钥。
- 不读取、不复制用户的 `%USERPROFILE%\.ssh` 或 `~/.ssh`。
- 端口只绑定回环地址（`127.0.0.1`），默认映射到主机 `12222`。
- 容器名必须使用 `agent-ssh-proxy-test-` 前缀，避免影响用户已有容器。
- 测试服务必须使用独立的 `--data-dir`；脚本会删除自己创建的终端、连接身份、
  主机和凭据，但**不删除审计与任务输出**。

## 构建 fixture

```bash
docker build -t agent-ssh-proxy-test-ssh tests/ssh
```

## 运行 fixture

先准备一个仅用于本次测试的密码（不要复用任何真实密码）。PowerShell：

```powershell
$pw = -join ((48..57) + (97..102) | Get-Random -Count 20 | ForEach-Object { [char]$_ })
docker run -d --name agent-ssh-proxy-test-ssh --rm `
  -e "SSH_TEST_PASSWORD=$pw" `
  -p 127.0.0.1:12222:22 `
  agent-ssh-proxy-test-ssh
```

bash:

```bash
pw=$(openssl rand -hex 16)
docker run -d --name agent-ssh-proxy-test-ssh --rm \
  -e "SSH_TEST_PASSWORD=$pw" \
  -p 127.0.0.1:12222:22 \
  agent-ssh-proxy-test-ssh
```

若主机 `12222` 已被占用，改用随机端口并查询实际映射：

```bash
docker run -d --name agent-ssh-proxy-test-ssh --rm \
  -e "SSH_TEST_PASSWORD=$pw" -p 127.0.0.1::22 agent-ssh-proxy-test-ssh
docker port agent-ssh-proxy-test-ssh 22   # 形如 127.0.0.1:49153
```

等待 `fixture ready` 日志后，把 fixture 生成的客户端私钥复制到本机（仅这一个
文件，路径固定）：

```bash
docker cp agent-ssh-proxy-test-ssh:/fixture/agent-ssh-proxy-test-key tests/ssh/fixture-key
```

`tests/ssh/.gitignore` 已忽略该文件。

## 启动隔离的测试服务

fixture 之外还需要一个使用独立数据目录的服务实例（端口示例 18080）：

```bash
go run ./cmd/agent-ssh-proxy --listen 127.0.0.1:18080 --data-dir ./tests/ssh/data
```

启动日志会给出访问令牌，记为 `ASP_TOKEN`。不要对正在使用的生产数据目录运行
本脚本。

## 运行黑盒脚本

脚本只用 Node 原生 `fetch`，无项目依赖（Node 22.12+）：

PowerShell：

```powershell
$env:ASP_URL = 'http://127.0.0.1:18080'
$env:ASP_TOKEN = '<测试服务令牌>'
$env:SSH_TEST_HOST = '127.0.0.1'
$env:SSH_TEST_PORT = '12222'
$env:SSH_TEST_USER = 'agenttest'
$env:SSH_TEST_PASSWORD = $pw
$env:SSH_TEST_KEY_FILE = 'tests/ssh/fixture-key'
node .\scripts\ssh-smoke.mjs
```

bash 同理。可选 `SSH_SMOKE_DEADLINE_MS`（默认 300000）控制整个脚本的硬超时。
脚本按顺序执行：

1. 密码与私钥两种认证的 `POST /api/profiles/{id}/test`；
2. 首次 409 `host_key_untrusted` + 指纹，错误指纹不可通过，正确指纹成功；
3. 错误密码无法连接；
4. 同一终端 `cd /tmp` + `export` 后，下一任务 `pwd`/`printf` 验证状态保持（含中文输出）；
5. `false` 得到非零退出码（不使用 `exit`）；
6. 同 `request_id` 重复提交复用同一任务且不重复执行；
7. `sleep 5` 运行中同终端再次提交得到 409；
8. `sleep 30` 中断后任务以非零结果真实结束，终端可继续使用；
9. 第二个终端不共享环境变量；
10. 执行 `exit` 后任务记为 `unknown`、服务仍存活，随后可关闭该终端；
11. 10 个终端后第 11 个被拒绝；
12. 关闭终端并删除连接身份、主机、凭据（审计保留）。

失败时脚本会输出 HTTP 状态与响应/真实远端输出，便于定位。

## 清理

```bash
docker rm -f agent-ssh-proxy-test-ssh
rm -f tests/ssh/fixture-key tests/ssh/fixture-key.pub
```

测试服务的数据目录按需保留（审计与任务输出），确认不再需要后再删除。若使用
`--rm`，容器停止即自动删除；未使用 `--rm` 时上面的 `docker rm -f` 生效。
