<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import {
  ArrowRight,
  BookOpen,
  KeyRound,
  ListChecks,
  Plus,
  RefreshCw,
  Settings2,
  ShieldCheck,
  SquareTerminal,
  TerminalSquare,
} from 'lucide-vue-next'
import StatusBadge from '../components/StatusBadge.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LoadingBlock from '../components/LoadingBlock.vue'
import { api } from '../api/endpoints'
import type { Credential, Host, Task, TaskSummary, Terminal } from '../api/types'
import { errorMessage, toast } from '../lib/toast'
import { isTaskActive } from '../lib/status'
import { shortId, relativeTime, formatDateTime } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'

const hosts = ref<Host[]>([])
const terminals = ref<Terminal[]>([])
const tasks = ref<Task[]>([])
const credentials = ref<Credential[]>([])
const summary = ref<TaskSummary>({ active: 0, awaiting_approval: 0, abnormal_24h: 0 })
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const lastUpdated = ref<Date | null>(null)

const loaded = ref(false)

const RECENT_TASK_LIMIT = 7
const OPEN_TERMINAL_LIMIT = 500

const hostMap = computed(() => new Map(hosts.value.map((h) => [h.id, h])))
const terminalMap = computed(() => new Map(terminals.value.map((t) => [t.id, t])))

const activeTerminals = computed(() =>
  terminals.value.filter((t) => t.status === 'starting' || t.status === 'idle' || t.status === 'running'),
)
const recentTasks = computed(() => sortTasksNewest(tasks.value).slice(0, RECENT_TASK_LIMIT))

const stats = computed(() => [
  {
    label: '主机',
    value: hosts.value.length,
    hint: `${credentials.value.length} 个凭据`,
    to: '/hosts',
    tone: 'neutral',
  },
  {
    label: '活跃终端',
    value: activeTerminals.value.length,
    hint: `${terminals.value.length} 个未关闭终端`,
    to: '/terminals',
    tone: 'ok',
  },
  {
    label: '进行中任务',
    value: summary.value.active,
    hint:
      summary.value.awaiting_approval > 0
        ? `${summary.value.awaiting_approval} 个等待审批`
        : '含排队与执行中',
    to: '/tasks',
    tone: 'accent',
  },
  {
    label: '24h 异常任务',
    value: summary.value.abnormal_24h,
    hint: summary.value.abnormal_24h > 0 ? '点击查看任务记录' : '运行平稳',
    to: '/tasks',
    tone: summary.value.abnormal_24h > 0 ? 'danger' : 'ok',
  },
])

function hostName(id?: string | null): string {
  if (!id) return '—'
  return hostMap.value.get(id)?.name ?? shortId(id)
}

function terminalTitle(id?: string | null): string {
  if (!id) return '—'
  const terminal = terminalMap.value.get(id)
  return terminal ? terminal.title || shortId(terminal.id) : shortId(id)
}

function commandPreview(command: string): string {
  const firstLine = command.split('\n').find((line) => line.trim()) ?? command
  return firstLine.trim()
}

function byCreatedAsc<T extends { id: string; created_at: string }>(a: T, b: T): number {
  const diff = new Date(a.created_at).getTime() - new Date(b.created_at).getTime()
  if (diff !== 0) return diff
  return a.id.localeCompare(b.id)
}

function sortTasksNewest(list: Task[]): Task[] {
  return [...list].sort((a, b) => {
    const diff = new Date(b.created_at).getTime() - new Date(a.created_at).getTime()
    if (diff !== 0) return diff
    return b.id.localeCompare(a.id)
  })
}

function upsertHost(host: Host): void {
  const next = hosts.value.filter((item) => item.id !== host.id)
  next.push(host)
  hosts.value = next.sort(byCreatedAsc)
}

function upsertCredential(credential: Credential): void {
  const next = credentials.value.filter((item) => item.id !== credential.id)
  next.push(credential)
  credentials.value = next.sort(byCreatedAsc)
}

function upsertTerminal(terminal: Terminal): void {
  if (terminal.status === 'closed') {
    terminals.value = terminals.value.filter((item) => item.id !== terminal.id)
    return
  }
  const next = terminals.value.filter((item) => item.id !== terminal.id)
  next.push(terminal)
  terminals.value = next.sort(byCreatedAsc)
}

function upsertTask(task: Task): void {
  const next = tasks.value.filter((item) => item.id !== task.id)
  next.push(task)
  tasks.value = sortTasksNewest(next).slice(0, RECENT_TASK_LIMIT)
}

let summaryRefreshing = false
let summaryPending = false
async function refreshSummary(): Promise<void> {
  if (summaryRefreshing) {
    summaryPending = true
    return
  }
  summaryRefreshing = true
  try {
    do {
      summaryPending = false
      try {
        summary.value = await api.taskSummary()
      } catch {
        /* 保留上次统计值，等待下一次事件或手动刷新。 */
      }
    } while (summaryPending)
  } finally {
    summaryRefreshing = false
  }
}

let eventEpoch = 0
let pendingReload = false
function markEvent(): void {
  eventEpoch += 1
}

async function load(silent = false) {
  if (refreshing.value) {
    pendingReload = true
    return
  }
  refreshing.value = true
  if (!silent) loading.value = true
  loadError.value = ''
  const epochAtStart = eventEpoch
  const results = await Promise.allSettled([
    api.listHosts(),
    api.listTerminals({ scope: 'open', limit: OPEN_TERMINAL_LIMIT }),
    api.listTasks({ limit: RECENT_TASK_LIMIT }),
    api.listCredentials(),
    api.taskSummary(),
  ])
  const [h, t, k, c, s] = results
  if (h.status === 'fulfilled') hosts.value = h.value
  if (t.status === 'fulfilled') terminals.value = t.value
  if (k.status === 'fulfilled') tasks.value = sortTasksNewest(k.value).slice(0, RECENT_TASK_LIMIT)
  if (c.status === 'fulfilled') credentials.value = c.value
  if (s.status === 'fulfilled') summary.value = s.value

  const failures = results.filter((r) => r.status === 'rejected')
  if (failures.length === results.length) {
    const reason = failures[0] as PromiseRejectedResult
    loadError.value = errorMessage(reason.reason)
  } else if (failures.length > 0) {
    toast.warning('部分数据加载失败', '概览展示的数据可能不完整，请稍后刷新。')
  } else {
    loaded.value = true
    lastUpdated.value = new Date()
  }
  loading.value = false
  refreshing.value = false
  if (eventEpoch !== epochAtStart) pendingReload = true
  if (pendingReload) {
    pendingReload = false
    void load(true)
  }
}

useStreamEvent<Host>(['host.created', 'host.updated'], (host) => {
  markEvent()
  upsertHost(host)
})
useStreamEvent<{ id: string }>('host.deleted', (payload) => {
  markEvent()
  hosts.value = hosts.value.filter((host) => host.id !== payload.id)
})
useStreamEvent<Credential>(['credential.created', 'credential.updated'], (credential) => {
  markEvent()
  upsertCredential(credential)
})
useStreamEvent<{ id: string }>('credential.deleted', (payload) => {
  markEvent()
  credentials.value = credentials.value.filter((credential) => credential.id !== payload.id)
})
useStreamEvent<Terminal>(['terminal.created', 'terminal.updated'], (terminal) => {
  markEvent()
  upsertTerminal(terminal)
})
useStreamEvent<{ id: string }>('terminal.deleted', (payload) => {
  markEvent()
  terminals.value = terminals.value.filter((terminal) => terminal.id !== payload.id)
})
useStreamEvent<Task>(['task.created', 'task.updated'], (task) => {
  markEvent()
  upsertTask(task)
  void refreshSummary()
})
useResync(() => {
  void load(true)
})

onMounted(async () => {
  await load()
})

const lastUpdatedLabel = computed(() =>
  lastUpdated.value
    ? lastUpdated.value.toLocaleTimeString('zh-CN', { hour12: false })
    : '',
)
</script>

<template>
  <div class="overview">
    <div class="toolbar overview-toolbar">
      <div class="toolbar-group">
        <span v-if="lastUpdatedLabel" class="updated-hint mono">更新于 {{ lastUpdatedLabel }}</span>
      </div>
      <div class="toolbar-group">
        <button
          type="button"
          class="btn btn-ghost btn-sm"
          aria-label="刷新"
          :disabled="refreshing"
          @click="load(true)"
        >
          <RefreshCw :size="13" :class="{ spin: refreshing }" />
          刷新
        </button>
      </div>
    </div>

    <ErrorNote
      v-if="loadError"
      class="overview-error"
      :message="loadError"
      detail="请确认后端服务可访问，或重新连接访问令牌。"
      retryable
      @retry="load()"
    />

    <div v-else-if="loading" class="card">
      <LoadingBlock label="正在获取运行数据…" />
    </div>

    <template v-else>
      <section class="stat-strip" aria-label="运行概览统计">
        <RouterLink v-for="stat in stats" :key="stat.label" :to="stat.to" class="stat-cell">
          <span class="stat-head">
            <span class="stat-label">{{ stat.label }}</span>
            <span class="stat-dot" :class="`tone-${stat.tone}`" aria-hidden="true" />
          </span>
          <strong class="stat-number">{{ stat.value }}</strong>
          <span class="stat-hint">{{ stat.hint }}</span>
        </RouterLink>
      </section>

      <div class="overview-grid">
        <section class="card recent-panel">
          <div class="panel-header">
            <div class="panel-head-text">
              <h2 class="panel-title"><ListChecks :size="15" /> 近期任务</h2>
              <p class="panel-sub">最近提交的命令任务，按创建时间排序。</p>
            </div>
            <RouterLink to="/tasks" class="btn btn-ghost btn-sm">
              全部任务 <ArrowRight :size="12" />
            </RouterLink>
          </div>

          <div v-if="recentTasks.length === 0" class="recent-empty">
            <EmptyState
              compact
              title="还没有任务记录"
              description="在终端页面对已连接的主机执行命令，任务与输出会出现在这里。"
            >
              <template #icon><TerminalSquare :size="21" /></template>
              <template #action>
                <RouterLink to="/terminals" class="btn btn-primary btn-sm">
                  <SquareTerminal :size="13" /> 前往终端
                </RouterLink>
              </template>
            </EmptyState>
          </div>

          <div v-else class="table-wrap">
            <table class="data-table">
              <thead>
                <tr>
                  <th>命令</th>
                  <th class="col-secondary">主机</th>
                  <th>状态</th>
                  <th class="col-tertiary">提交时间</th>
                  <th aria-label="操作" />
                </tr>
              </thead>
              <tbody>
                <tr v-for="task in recentTasks" :key="task.id">
                  <td class="cmd-cell">
                    <RouterLink :to="`/tasks/${task.id}`" class="cmd-link mono">
                      {{ commandPreview(task.command) }}
                    </RouterLink>
                    <span v-if="task.purpose" class="purpose">{{ task.purpose }}</span>
                  </td>
                  <td class="col-secondary">
                    <span class="host-cell">{{ hostName(task.host_id) }}</span>
                    <span class="term-cell">{{ terminalTitle(task.terminal_id) }}</span>
                  </td>
                  <td><StatusBadge :status="task.status" kind="task" :pulse="isTaskActive(task.status)" /></td>
                  <td class="time-cell col-tertiary">
                    <span>{{ relativeTime(task.created_at) }}</span>
                    <span class="tiny dim nowrap mono">{{ formatDateTime(task.created_at) }}</span>
                  </td>
                  <td class="cell-actions">
                    <RouterLink :to="`/tasks/${task.id}`" class="btn btn-ghost btn-xs">详情</RouterLink>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <div class="side-column">
          <section class="card quick-panel">
            <div class="panel-header">
              <h2 class="panel-title"><ShieldCheck :size="15" /> 快速入口</h2>
            </div>
            <div class="quick-list">
              <RouterLink to="/hosts?new=1" class="quick-item">
                <span class="quick-icon"><Plus :size="15" /></span>
                <span class="quick-text">
                  <strong>添加主机</strong>
                  <small>录入地址，确认指纹后建立连接身份</small>
                </span>
                <ArrowRight :size="13" class="quick-arrow" />
              </RouterLink>
              <RouterLink to="/credentials?new=1" class="quick-item">
                <span class="quick-icon"><KeyRound :size="15" /></span>
                <span class="quick-text">
                  <strong>管理凭据</strong>
                  <small>密码或私钥集中托管，编辑不回显秘密</small>
                </span>
                <ArrowRight :size="13" class="quick-arrow" />
              </RouterLink>
              <RouterLink to="/terminals?new=1" class="quick-item">
                <span class="quick-icon"><SquareTerminal :size="15" /></span>
                <span class="quick-text">
                  <strong>新建终端</strong>
                  <small>测试连接并通过指纹确认后创建会话</small>
                </span>
                <ArrowRight :size="13" class="quick-arrow" />
              </RouterLink>
              <RouterLink to="/settings" class="quick-item">
                <span class="quick-icon"><Settings2 :size="15" /></span>
                <span class="quick-text">
                  <strong>MCP 接入</strong>
                  <small>复制服务地址与鉴权配置到 MCP 客户端</small>
                </span>
                <ArrowRight :size="13" class="quick-arrow" />
              </RouterLink>
            </div>
          </section>

          <section class="card guide-panel">
            <div class="panel-header">
              <h2 class="panel-title"><BookOpen :size="15" /> 上手路径</h2>
            </div>
            <ol class="guide-steps">
              <li>
                <span class="step-num">1</span>
                <div>
                  <strong>添加主机与凭据</strong>
                  <p>主机记录地址，凭据保存密码或私钥；秘密只在提交时传输。</p>
                </div>
              </li>
              <li>
                <span class="step-num">2</span>
                <div>
                  <strong>创建连接身份并测试</strong>
                  <p>在主机页配置用户名与凭据，测试时核对并确认 SSH 主机指纹。</p>
                </div>
              </li>
              <li>
                <span class="step-num">3</span>
                <div>
                  <strong>开启终端并执行命令</strong>
                  <p>命令以异步任务执行，输出只读呈现，全过程进入审计记录。</p>
                </div>
              </li>
            </ol>
            <div class="guide-foot">
              <span class="badge accent">审批扩展预留</span>
              <span>当前版本不提供审批操作。</span>
            </div>
          </section>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.overview {
  min-width: 0;
}

.overview-toolbar {
  min-height: 40px;
  margin-bottom: 10px;
}

.updated-hint {
  font-size: 11px;
  color: var(--text-3);
  font-variant-numeric: tabular-nums;
}

.overview-error {
  margin-bottom: 10px;
}

.stat-strip {
  margin-bottom: 12px;
}

.stat-cell {
  transition: transform var(--dur-1) var(--ease);
}

.stat-cell:active {
  transform: scale(0.995);
}

.stat-head {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.stat-label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-2);
}

.stat-dot {
  width: 5px;
  height: 5px;
  flex: none;
  border-radius: var(--radius-pill);
  background: var(--text-3);
}

.stat-dot.tone-ok {
  background: var(--success);
}

.stat-dot.tone-accent {
  background: var(--accent);
}

.stat-dot.tone-danger {
  background: var(--danger);
}

.stat-cell .stat-number {
  margin: 1px 0;
  color: var(--text-1);
}

.stat-hint {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10.5px;
  color: var(--text-3);
}

.overview-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.65fr) minmax(280px, 0.9fr);
  gap: 12px;
  align-items: start;
}

.recent-panel {
  min-width: 0;
  overflow: hidden;
}

.panel-head-text {
  min-width: 0;
}

.recent-empty {
  padding: 12px;
}

.cmd-cell {
  max-width: 320px;
  min-width: 180px;
}

.cmd-link {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-1);
  font-size: 12px;
}

.cmd-link:hover {
  color: var(--accent);
}

.purpose {
  display: block;
  margin-top: 2px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10.5px;
  color: var(--text-3);
}

.host-cell {
  display: block;
  font-size: 11.5px;
  color: var(--text-2);
}

.term-cell {
  display: block;
  margin-top: 2px;
  font-size: 10px;
  color: var(--text-3);
}

.time-cell {
  white-space: nowrap;
}

.time-cell span {
  display: block;
  font-size: 11px;
}

.time-cell .tiny {
  margin-top: 2px;
}

.side-column {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}

.quick-panel,
.guide-panel {
  overflow: hidden;
}

.quick-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 6px;
}

.quick-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: var(--radius-12);
  color: var(--text-1);
  transition:
    background-color var(--dur-2) var(--ease),
    transform var(--dur-1) var(--ease);
}

.quick-item:hover {
  background: var(--surface-hover);
  color: var(--text-1);
}

.quick-item:active {
  transform: scale(0.99);
}

.quick-icon {
  width: 28px;
  height: 28px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: var(--radius-8);
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid var(--accent-line);
}

.quick-text {
  flex: 1;
  min-width: 0;
}

.quick-text strong {
  display: block;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-1);
}

.quick-text small {
  display: block;
  margin-top: 2px;
  font-size: 10.5px;
  line-height: 1.45;
  color: var(--text-3);
}

.quick-arrow {
  flex: none;
  color: var(--text-3);
  transition: color var(--dur-2) var(--ease);
}

.quick-item:hover .quick-arrow {
  color: var(--accent);
}

.guide-steps {
  list-style: none;
  margin: 0;
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 11px;
}

.guide-steps li {
  display: flex;
  gap: 10px;
}

.step-num {
  width: 20px;
  height: 20px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: var(--radius-6);
  border: 1px solid var(--accent-line);
  background: var(--accent-soft);
  color: var(--accent);
  font-family: var(--font-mono);
  font-size: 10px;
  line-height: 1;
}

.guide-steps strong {
  display: block;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-1);
}

.guide-steps p {
  margin: 3px 0 0;
  font-size: 10.5px;
  line-height: 1.6;
  color: var(--text-3);
}

.guide-foot {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  padding: 9px 14px 12px;
  border-top: 1px solid var(--line-1);
  font-size: 10.5px;
  color: var(--text-3);
}

@media (max-width: 1080px) {
  .overview-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 560px) {
  .side-column {
    gap: 10px;
  }
}
</style>
