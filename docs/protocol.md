# SSH 持续 Shell 帧协议

> 本文档覆盖远端持续 Shell 上的标记帧格式、启动握手、任务命令构造、帧解析、任务状态机、输出游标与中断语义。阅读时机：改动 `internal/sshx`、排查任务卡住/结果未知、调整输出读取行为前。

实现位置：`internal/sshx/frames.go`（解析器与标记常量）、`internal/sshx/terminal.go`（启动/任务命令、输出泵、状态收敛）、`internal/sshx/manager.go`（任务生命周期、输出读取）。HTTP 与 MCP 的形状见 [api.md](api.md)。

## 前提与连接形态

- 每个终端建立一条 SSH 连接，打开一个 `session`，申请远端 PTY（`xterm-256color`，40 行 × 120 列），远端 PTY 的回显被关闭（`ECHO: 0`）。
- 会话中启动一条持续存在的 Shell（`session.Shell()`），之后所有任务都写入这条 Shell 的标准输入。
- SSH 只提供字节流，不报告流内每条命令的退出码，也不会自动区分命令输出与提示符。协议必须在同一字节流中自行标记任务边界。
- 支持 `sh`、`bash`、`zsh` 等 POSIX 兼容 Shell；不支持依赖非 POSIX 语法的 Shell，也不支持 Windows 远端 Shell。
- 远端 Shell 的标准错误在 PTY 下与标准输出合流；客户端侧 `session.Stderr` 被丢弃。

## 标记格式

协议使用 ASCII 控制字符作为标记前缀，后接随机令牌：

| 名称 | 字节/文本 | 说明 |
|---|---|---|
| 帧哨兵 | `0x1D 0x0A`（GS + LF） | 每个标记行之前打印。用于把标记行与 Shell 可能加在同一行上的噪声（例如 `set -x` 的 `+ ` 前缀）分开。 |
| 帧魔数 | `0x1E` + `AGENTX ` | 标记行的固定开头（RS 控制字符加标签）。 |
| 令牌 | 16 字节随机数的十六进制串 | 每次启动握手或每个任务重新生成；普通命令输出无法预测。 |
| BEGIN 行 | `\x1eAGENTX <token> BEGIN\n` | 进入任务输出区。 |
| END 行 | `\x1eAGENTX <token> END <rc> <pid> <shell_pid>\n` | 结束任务输出区并报告退出码与身份。 |

完整的标记行形态：

```text
\x1d\n\x1eAGENTX <token> BEGIN\n
\x1d\n\x1eAGENTX <token> END <rc> <pid> <shell_pid>\n
```

`rc` 是 `$?`；`pid` 是打印标记时的 `$$`；`shell_pid` 是启动握手记录的 Shell 变量 `__agentx_shell_pid`。`BEGIN` 行没有附加字段；解析器只把尾部 `BEGIN` 认作开始标记。

标记只在当前令牌匹配时生效。普通输出中出现 `\x1eAGENTX other BEGIN` 不会被误判为标记。

## 启动握手

终端连接并打开 Shell 后，客户端写入一条启动命令（为便于阅读分行展示，实际写入为单行）：

```sh
stty -echo 2>/dev/null; PS1=''; PS2=''; PROMPT_COMMAND=''; unset PROMPT_COMMAND 2>/dev/null; PROMPT=''; RPROMPT=''; __agentx_shell_pid=$$; printf '\035\n\036AGENTX <token> BEGIN\n'; printf '\035\n\036AGENTX <token> END 0 %s %s\n' "$$" "$__agentx_shell_pid"
```

效果：

1. 关闭远端回显，清空常见提示符变量，避免提示符混入输出。
2. 把当前 Shell 的 PID 记录到 Shell 变量 `__agentx_shell_pid`（不导出，替换 Shell 后会丢失）。
3. 打印 BEGIN 标记与 END 标记，END 的 `rc` 固定为 0。

启动成功条件：收到 END 行，且 `pid` 非空、`shell_pid` 与 `pid` 相等。成功后终端进入 `idle`。

失败条件：

- 20 秒内没有收到结束标记 → `shell_unsupported`（502），提示只支持 sh/bash/zsh 兼容 Shell。
- 收到 END 但身份为空或不一致 → `shell_unsupported`（502）。
- 启动期间连接关闭、取消或写入失败 → `shell_failed`（502）或 `ssh_session_failed`（502）。
- 打开 session/PTY/Shell 失败 → 分别为 `ssh_session_failed`、`pty_failed`、`shell_failed`（均 502）。

终端只有在启动握手成功后才写入数据库；失败不会留下终端记录。

## 任务命令构造

每个任务写入一条**单一 Shell 语法单元**的命令行（以下仅为可读性分行，实际写入为单行）：

```sh
printf '\035\n\036AGENTX <token> BEGIN\n'; eval '<已单引号转义的 command>' </dev/null; __agentx_rc=$?; printf '\035\n\036AGENTX <token> END %s %s %s\n' "$__agentx_rc" "$$" "$__agentx_shell_pid"
```

关键点：

- **单一语法单元**：命令、`eval`、取 `$?` 和打印 END 全部在同一条物理行上。Shell 会先读完并解析整行，再开始执行；因此命令即使读取标准输入，也无法吞掉后面的 `rc`/END 语句。
- **`eval` 保留会话状态**：命令在持续 Shell 中执行，`cd`、`export`、Shell 函数等会保留到后续任务。
- **`eval` 的 stdin 来自 `/dev/null`**：任务不是交互式的，`read`、`cat` 等命令立即得到 EOF，不会永久阻塞，也不会窃取协议输入。
- **单引号转义**：命令被包裹在单引号中，内部单引号按 `'\''` 转义。命令中的换行符仍在引号内，属于同一个语法单元。
- 任务命令的令牌每个任务重新生成；写入前解析器切换到新令牌和新输出接收器。
- 如果命令导致 Shell 退出（例如 `exit`）或连接断开，可能收不到 END；此时任务按 unknown 处理。

## PID 双重校验

协议同时校验两个 PID 值：

| 值 | 来源 | 作用 |
|---|---|---|
| `pid` | 标记打印时的 `$$` | 证明打印标记的进程就是当前 Shell。 |
| `shell_pid` | Shell 变量 `__agentx_shell_pid` | 启动握手时记录。`exec bash` 等替换 Shell 的操作可能保留 PID，但会丢失这个未导出的 Shell 变量。 |

任务 END 必须满足：`pid` 非空、`shell_pid` 非空、两者都等于启动握手记录的 PID。任一不满足，任务记为 `unknown`，错误信息记录期望值与实际值。

启动握手只要求 `pid` 非空且 `shell_pid == pid`；启动阶段不比较数据库中的 PID（此时还没有记录）。

## 帧解析器

`frameParser` 接收任意大小的 PTY 输出块，定位标记行并把标记之间的字节交给输出接收器。它必须处理跨块标记、CRLF、前缀噪声和恶意/异常输入。

### 匹配与分块

- 解析器在滚动缓冲区中搜索 `帧魔数 + 当前令牌`，而不是按行首匹配；因此标记即使被拆成多个读块也能识别。
- 标记行可以带有前缀（如 `+ `）或行尾 CRLF；标记后的尾部字段会 `TrimSpace` 后再判断 `BEGIN`/`END`。
- 同一块中可以有多个标记；解析器循环处理直到没有完整标记。

### 输出边界

- BEGIN 之前的输出全部丢弃；BEGIN 之后、END 之前才写入任务输出文件。
- 标记行之前若有帧哨兵，哨兵之前的输出属于真实命令输出；哨兵本身与标记之间的字节（Shell 噪声）丢弃。
- 若没有哨兵，只输出标记前最后一个换行符之前的内容；最后一个换行符之后的残余被视为标记行前缀并丢弃。标记行尚未收全时，未终止的尾行会暂时保留，等后续块再判断。
- 协议哨兵本身不会作为输出写入，包括远端 PTY 把 LF 转成 CRLF 的情况（`0x1D 0x0D 0x0A` 也能识别）。
- END 之后解析器清空输出接收器，后续输出在下一个任务开始前丢弃。

### 有界缓冲

| 常量 | 值 | 作用 |
|---|---|---|
| `maxBuffered` | 32 KiB | BEGIN 之后无换行的数据最多回退保留这么多；超过后从最旧字节开始强制输出，保证缓冲区有界。 |
| `maxMarkerLine` | 64 KiB | 从疑似标记前缀到换行的最大长度；超过仍未换行则判定不是标记，丢弃一个前缀字节后继续搜索。 |

- BEGIN 之前只保留“可能被拆开的标记前缀”所需的少量尾部字节，更早的启动横幅直接丢弃。
- 无换行的连续输出不会无限增长解析器内存；这一点由测试覆盖到数十 KiB 以上。
- `Feed` 必须由单一协程调用（SSH 输出泵）；`SetToken`/`Reset` 可从其他协程调用。
- 畸形 END（如 `END bogus 9`）仍会结束当前帧，但退出码记为 `-1`，上层把任务判为 `unknown`。

## 任务状态机

任务状态定义在 `internal/core/types.go`，实际流转如下：

| 状态 | 进入时机 | 后续 |
|---|---|---|
| `queued` | 任务行创建后、策略求值前 | 允许时立即转为 `running`；拒绝/挂起见下。 |
| `evaluating` | 已定义但当前实现不持久化（策略同步求值） | — |
| `awaiting_approval` | 策略返回 `Pending` | 当前版本没有审批或恢复接口，任务停在此状态；服务重启后按未完成任务转为 `unknown`。 |
| `running` | 命令写入远端 Shell 后 | 收到有效 END 转为 `succeeded`/`failed`；否则可能转 `unknown`/`cancelled`。 |
| `succeeded` | END 的 `rc == 0` 且 PID 校验通过 | 终态。 |
| `failed` | END 的 `rc != 0` 且 PID 校验通过；策略求值出错；输出文件创建失败 | 终态；END 路径保存退出码，后两种进入方式 `exit_code` 为空且没有 END 帧。 |
| `rejected` | 策略返回 `Deny` | 终态，不写远端；写审计事件。 |
| `unknown` | 未收到 END、END 畸形、PID 不匹配、连接断开或服务重启 | 终态；结果不可确认，必须检查远端实际状态。 |
| `cancelled` | 终端关闭时仍有当前任务 | 终态；不伪造远端退出码。 |
| `expired` | 已定义但当前实现不产生 | — |

补充规则：

- END 的 `rc` 为负（解析失败）→ `unknown`，错误为“完成标记未报告退出状态”。
- END 的 PID 与启动记录不一致 → `unknown`，错误包含期望和实际的 `pid`/`shell_pid`。
- 连接断开时输出泵先处理已到达的全部帧，再报告断开；已经收到 END 的任务不会被改写为 unknown。
- 服务重启时，`queued`、`evaluating`、`awaiting_approval`、`running` 统一转为 `unknown`，错误为“server restarted before the task completed”。
- 命令写入失败时任务转 `unknown`，API 返回 `terminal_not_connected`。
- 策略求值返回错误时任务转 `failed`，错误为“policy evaluation failed: …”，命令不写入远端，没有 END 帧，`exit_code` 为空。
- 输出文件创建失败时任务转 `failed`，错误为“cannot create output file: …”，API 返回 `500 output_file_failed`；命令不写入远端，没有 END 帧，`exit_code` 为空。

任务创建与幂等：

- `request_id` 为空时不去重。
- `request_id` 非空时，负载哈希由 `terminal_id`、`command`、`purpose`、`actor_id`、`agent_id` 以 NUL 分隔计算 SHA-256。
- 相同 `request_id` 且哈希一致：返回已有任务，不重复执行（HTTP 200）。
- 相同 `request_id` 但哈希不同：`request_conflict`（409）。

## 输出存储与字节游标

- 每个任务行的输出路径固定为数据目录下的 `output/<task-id>.log`，文件权限 `0600`；任务在创建时就记录该路径，与任务是否执行无关（`rejected`、`awaiting_approval`、`failed` 同样记录）。
- 输出文件只在策略允许执行、命令即将写入远端时创建；未执行的任务只有路径、没有文件。
- 单任务默认上限 100 MiB（104,857,600 字节）。达到上限后：
  - 只保留上限内的字节；
  - 后续输出继续被排空但不写入文件；
  - 任务行置 `output_truncated=true`，并写审计事件 `task.output_truncated`；
  - 任务仍可正常结束，END 仍会被解析。
- 读取按**字节偏移**分页，不按字符：
  - 内部读取函数把负 `offset` 按 0 处理；HTTP 读取接口在调用读取前拒绝负值，返回 `400 invalid_offset`；MCP 的 `commands_output` 不做该校验，负 `offset` 同样按 0 处理；
  - 内部读取函数对 `limit <= 0` 使用默认 65536 字节，`limit > 1 MiB` 截到 1 MiB；HTTP 读取接口把非正的 `limit` 判为 `400 invalid_limit`，超过 1 MiB 时截到 1 MiB；
  - `offset` 超过文件大小时按文件末尾处理；
  - 如果本页没有读到文件末尾，会去掉末尾不完整的 UTF-8 序列，保证 JSON 中的 `data` 不含半个字符；若单个 rune 大于整页则无法保证；
  - `next_offset = offset + 本页实际返回字节数`；
  - `has_more = next_offset < 当前文件大小`。
- `has_more: false` 只表示当前读到了文件末尾；任务仍在运行时后续可能继续产生输出。
- 任务未执行、输出文件不存在时，返回空 `data`、`next_offset=0`、`has_more=false`。
- 输出文件不会因任务完成、终端关闭或配置删除而自动清理。

## 中断语义

- 中断任务向该终端的远端 PTY 写入一个 Ctrl-C 字节（`0x03`）。
- 只允许中断该终端当前的运行任务；否则返回 `task_not_running`（409）。终端不在内存中时返回 `terminal_not_connected`。
- 写入失败返回 `interrupt_failed`（409）。
- 中断请求成功只表示字节已写入；任务状态不会立即改变。远端 Shell 通常以非零退出码结束（常见为 130），从而得到 `failed`；命令捕获/忽略 SIGINT 时也可能以 0 结束。
- 终端随后可以继续接受新任务；中断不会重建 Shell。

## 超时与连接维护

| 参数 | 默认值 | 位置/行为 |
|---|---|---|
| SSH 拨号超时 | 15 秒 | 建连、握手与认证。 |
| 启动超时 | 20 秒 | 打开 session/PTY/Shell 以及等待启动帧。 |
| API 触发的 SSH 操作上限 | 90 秒 | 创建终端与测试连接；关闭终端使用 15 秒。 |
| 心跳间隔 | 30 秒 | `keepalive@openssh.com`；失败即关闭连接；心跳不刷新终端活动时间。 |
| 空闲扫描间隔 | 20 秒 | 关闭 `idle` 超过空闲阈值的终端。 |
| 空闲阈值 | 默认 10 分钟，可在设置中配置 | 依据终端最后活动时间；活动时间由控制操作（创建终端、提交任务、中断任务）与任务完成刷新，心跳与远端输出不计入。 |

API 的等待超时或客户端断开不等于远端命令停止；任务结果仍以帧协议和后续状态查询为准。见 [api.md](api.md)。
