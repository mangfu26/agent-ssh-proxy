import type { TaskStatus, TerminalStatus } from '../api/types'

export type Tone = 'neutral' | 'info' | 'ok' | 'warn' | 'danger' | 'running' | 'muted'

interface StatusMeta {
  label: string
  tone: Tone
  description?: string
}

export const taskStatusMeta: Record<TaskStatus, StatusMeta> = {
  queued: { label: '排队中', tone: 'info', description: '任务已提交，等待终端执行。' },
  evaluating: { label: '评估中', tone: 'info', description: '任务正在评估。' },
  awaiting_approval: { label: '等待审批', tone: 'warn', description: '审批为扩展预留能力，当前控制台不提供审批操作。' },
  running: { label: '执行中', tone: 'running', description: '命令正在终端中执行。' },
  succeeded: { label: '成功', tone: 'ok' },
  failed: { label: '失败', tone: 'danger' },
  rejected: { label: '已拒绝', tone: 'danger' },
  cancelled: { label: '已取消', tone: 'muted' },
  expired: { label: '已过期', tone: 'muted' },
  unknown: { label: '结果未知', tone: 'warn', description: '服务无法确认任务结果，请先检查实际状态，避免盲目重复操作。' },
}

export const terminalStatusMeta: Record<TerminalStatus, StatusMeta> = {
  starting: { label: '启动中', tone: 'info' },
  idle: { label: '空闲', tone: 'ok' },
  running: { label: '执行中', tone: 'running' },
  disconnected: { label: '已断开', tone: 'danger' },
  closed: { label: '已关闭', tone: 'muted' },
}

export const activeTaskStatuses: TaskStatus[] = ['queued', 'evaluating', 'awaiting_approval', 'running']
export const activeTerminalStatuses: TerminalStatus[] = ['starting', 'running']

export function isTaskActive(status: TaskStatus | undefined): boolean {
  return status ? activeTaskStatuses.includes(status) : false
}

export function isTerminalActive(status: TerminalStatus | undefined): boolean {
  return status ? activeTerminalStatuses.includes(status) : false
}

export const taskStatusOptions: { value: TaskStatus; label: string }[] = (
  Object.keys(taskStatusMeta) as TaskStatus[]
).map((value) => ({ value, label: taskStatusMeta[value].label }))

export function auditTypeLabel(type: string): string {
  const map: Record<string, string> = {
    'host.created': '主机创建',
    'host.updated': '主机更新',
    'host.deleted': '主机删除',
    'host.trusted': '主机指纹信任',
    'profile.created': '连接身份创建',
    'profile.updated': '连接身份更新',
    'profile.deleted': '连接身份删除',
    'profile.tested': '连接测试通过',
    'profile.test_failed': '连接测试失败',
    'credential.created': '凭据创建',
    'credential.updated': '凭据更新',
    'credential.deleted': '凭据删除',
    'terminal.opened': '终端创建',
    'terminal.closed': '终端关闭',
    'terminal.disconnected': '终端断开',
    'terminal.connection_failed': '终端连接失败',
    'terminal.idle_timeout': '终端空闲回收',
    'task.started': '任务开始',
    'task.succeeded': '任务成功',
    'task.failed': '任务失败',
    'task.rejected': '任务拒绝',
    'task.cancelled': '任务取消',
    'task.expired': '任务过期',
    'task.unknown': '任务结果未知',
    'task.awaiting_approval': '任务等待审批',
    'task.interrupted': '任务中断',
    'task.init_failed': '初始化脚本失败',
    'task.output_truncated': '输出截断',
  }
  return map[type] ?? type
}
