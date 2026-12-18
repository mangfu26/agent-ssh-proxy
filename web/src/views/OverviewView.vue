<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  BookOpen,
  KeyRound,
  ListChecks,
  Plus,
  RefreshCw,
  Server,
  Settings2,
  ShieldCheck,
  SquareTerminal,
  TerminalSquare,
} from 'lucide-vue-next'
import PageHeader from '../components/PageHeader.vue'
import StatusBadge from '../components/StatusBadge.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LoadingBlock from '../components/LoadingBlock.vue'
import { api } from '../api/endpoints'
import type { Credential, Host, Task, Terminal } from '../api/types'
import { errorMessage, toast } from '../lib/toast'
import { isTaskActive } from '../lib/status'
import { shortId, relativeTime, formatDateTime } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'

const hosts = ref<Host[]>([])
const terminals = ref<Terminal[]>([])
const tasks = ref<Task[]>([])
const credentials = ref<Credential[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const lastUpdated = ref<Date | null>(null)

const loaded = ref(false)

const hostMap = computed(() => new Map(hosts.value.map((h) => [h.id, h])))
const terminalMap = computed(() => new Map(terminals.value.map((t) => [t.id, t])))

const activeTerminals = computed(() =>
  terminals.value.filter((t) => t.status === 'starting' || t.status === 'idle' || t.status === 'running'),
)
const runningTasks = computed(() => tasks.value.filter((t) => isTaskActive(t.status)))
const recentTasks = computed(() =>
  [...tasks.value]
    .sort((a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime())
    .slice(0, 7),
)
const abnormalTasks = computed(() => {
  const cutoff = Date.now() - 24 * 3600 * 1000
  return tasks.value.filter(
    (t) =>
      ['failed', 'rejected', 'unknown'].includes(t.status) &&
      new Date(t.created_at).getTime() >= cutoff,
  ).length
})
const pendingApproval = computed(
  () => tasks.value.filter((t) => t.status === 'awaiting_approval').length,
)

const stats = computed(() => [
  {
    label: '主机',
    value: hosts.value.length,
    hint: `${credentials.value.length} 个凭据`,
    icon: Server,
    to: '/hosts',
    tone: 'cyan',
  },
  {
    label: '活跃终端',
    value: activeTerminals.value.length,
    hint: `${terminals.value.length} 个终端记录`,
    icon: SquareTerminal,
    to: '/terminals',
    tone: 'teal',
  },
  {
    label: '进行中任务',
    value: runningTasks.value.length,
    hint: pendingApproval.value > 0 ? `${pendingApproval.value} 个等待审批` : '含排队与执行中',
    icon: Activity,
    to: '/tasks',
    tone: 'blue',
  },
  {
    label: '24h 异常任务',
    value: abnormalTasks.value,
    hint: abnormalTasks.value > 0 ? '点击查看任务记录' : '运行平稳',
    icon: AlertTriangle,
    to: '/tasks',
    tone: abnormalTasks.value > 0 ? 'warn' : 'ok',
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
  const next = terminals.value.filter((item) => item.id !== terminal.id)
  next.push(terminal)
  terminals.value = next.sort(byCreatedAsc)
}

function upsertTask(task: Task): void {
  const next = tasks.value.filter((item) => item.id !== task.id)
  next.push(task)
  tasks.value = sortTasksNewest(next).slice(0, 500)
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
    api.listTerminals(),
    api.listTasks(),
    api.listCredentials(),
  ])
  const [h, t, k, c] = results
  if (h.status === 'fulfilled') hosts.value = h.value
  if (t.status === 'fulfilled') terminals.value = t.value
  if (k.status === 'fulfilled') tasks.value = k.value
  if (c.status === 'fulfilled') credentials.value = c.value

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
  terminals.value = terminals.value.map((terminal) =>
    terminal.id === payload.id ? { ...terminal, status: 'closed' as const } : terminal,
  )
})
useStreamEvent<Task>(['task.created', 'task.updated'], (task) => {
  markEvent()
  upsertTask(task)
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
    <PageHeader
      eyebrow="Operations"
      title="运行概览"
      description="主机、终端与任务的最新态势。所有数字均来自服务端实时 API。"
    >
      <template #actions>
        <span v-if="lastUpdatedLabel" class="refresh-hint">更新于 {{ lastUpdatedLabel }}</span>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="refreshing" @click="load(true)">
          <RefreshCw :size="13" :class="{ spin: refreshing }" />
          刷新
        </button>
      </template>
    </PageHeader>

    <ErrorNote
      v-if="loadError"
      :message="loadError"
      detail="请确认后端服务可访问，或重新连接访问令牌。"
      retryable
      @retry="load()"
    />

    <div v-else-if="loading" class="card">
      <LoadingBlock label="正在获取运行数据…" />
    </div>

    <template v-else>
      <section class="stat-grid">
        <RouterLink v-for="stat in stats" :key="stat.label" :to="stat.to" class="stat-card card" :class="`tone-${stat.tone}`">
          <div class="stat-top">
            <span class="stat-label">{{ stat.label }}</span>
            <span class="stat-icon"><component :is="stat.icon" :size="15" /></span>
          </div>
          <strong class="stat-number">{{ stat.value }}</strong>
          <span class="stat-hint">{{ stat.hint }}</span>
          <span class="stat-link">查看 <ArrowRight :size="11" /></span>
        </RouterLink>
      </section>

      <div class="overview-grid">
        <section class="card recent-panel">
          <div class="panel-header">
            <div>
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
                  <th>主机</th>
                  <th>状态</th>
                  <th>提交时间</th>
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
                  <td>
                    <span class="host-cell">{{ hostName(task.host_id) }}</span>
                    <span class="term-cell">{{ terminalTitle(task.terminal_id) }}</span>
                  </td>
                  <td><StatusBadge :status="task.status" kind="task" :pulse="isTaskActive(task.status)" /></td>
                  <td class="time-cell">
                    <span>{{ relativeTime(task.created_at) }}</span>
                    <span class="tiny dim nowrap">{{ formatDateTime(task.created_at) }}</span>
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
.refresh-hint {
  font-size: 10.5px;
  color: var(--faint);
  font-variant-numeric: tabular-nums;
}

.stat-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 13px;
  margin-bottom: 16px;
}

.stat-card {
  position: relative;
  display: flex;
  flex-direction: column;
  padding: 15px 16px 13px;
  text-decoration: none;
  color: var(--text);
  transition: border-color 0.15s ease, transform 0.15s ease, box-shadow 0.15s ease;
  overflow: hidden;
}
.stat-card::after {
  content: '';
  position: absolute;
  right: -30px;
  top: -30px;
  width: 100px;
  height: 100px;
  border-radius: 50%;
  background: radial-gradient(circle, rgba(34, 211, 238, 0.12), transparent 70%);
  pointer-events: none;
}
.stat-card:hover {
  transform: translateY(-2px);
  border-color: var(--line-strong);
  box-shadow: 0 22px 40px -30px rgba(0, 0, 0, 1);
}

.stat-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
}
.stat-label {
  font-size: 11.5px;
  color: var(--muted);
  font-weight: 600;
}
.stat-icon {
  width: 27px;
  height: 27px;
  display: grid;
  place-items: center;
  border-radius: 8px;
  background: rgba(34, 211, 238, 0.08);
  color: var(--accent);
  border: 1px solid rgba(34, 211, 238, 0.14);
}

.stat-hint {
  display: block;
  margin-top: 4px;
  font-size: 10.5px;
  color: var(--faint);
}
.stat-link {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  margin-top: 11px;
  font-size: 10px;
  color: var(--faint);
  opacity: 0;
  transition: opacity 0.14s ease;
}
.stat-card:hover .stat-link {
  opacity: 1;
  color: var(--accent);
}

.tone-warn .stat-icon {
  color: var(--warn);
  border-color: rgba(251, 191, 36, 0.18);
  background: rgba(251, 191, 36, 0.07);
}
.tone-ok .stat-icon {
  color: var(--ok);
  border-color: rgba(52, 211, 153, 0.18);
  background: rgba(52, 211, 153, 0.07);
}
.tone-blue .stat-icon {
  color: #7dd3fc;
  border-color: rgba(56, 189, 248, 0.18);
  background: rgba(56, 189, 248, 0.08);
}

.overview-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.65fr) minmax(290px, 0.9fr);
  gap: 16px;
  align-items: start;
}

.recent-panel {
  min-width: 0;
}
.recent-empty {
  padding: 16px;
}

.cmd-cell {
  max-width: 320px;
  min-width: 180px;
}
.cmd-link {
  display: block;
  color: var(--text);
  font-size: 11.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cmd-link:hover {
  color: var(--accent);
}
.purpose {
  display: block;
  margin-top: 3px;
  font-size: 10.5px;
  color: var(--faint);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.host-cell {
  display: block;
  font-size: 11.5px;
}
.term-cell {
  display: block;
  margin-top: 2px;
  font-size: 10px;
  color: var(--faint);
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
  gap: 16px;
}

.quick-list {
  padding: 7px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.quick-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 10px;
  border-radius: 8px;
  color: var(--text);
  transition: background 0.13s ease;
}
.quick-item:hover {
  background: rgba(34, 211, 238, 0.055);
}
.quick-icon {
  width: 29px;
  height: 29px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  border-radius: 8px;
  color: var(--accent);
  background: rgba(34, 211, 238, 0.07);
  border: 1px solid rgba(34, 211, 238, 0.13);
}
.quick-text {
  flex: 1;
  min-width: 0;
}
.quick-text strong {
  display: block;
  font-size: 12px;
  font-weight: 600;
}
.quick-text small {
  display: block;
  margin-top: 2px;
  color: var(--faint);
  font-size: 10.2px;
  line-height: 1.45;
}
.quick-arrow {
  color: var(--faint);
  flex-shrink: 0;
}
.quick-item:hover .quick-arrow {
  color: var(--accent);
}

.guide-steps {
  list-style: none;
  margin: 0;
  padding: 14px 17px;
  display: flex;
  flex-direction: column;
  gap: 13px;
}
.guide-steps li {
  display: flex;
  gap: 10px;
}
.step-num {
  width: 20px;
  height: 20px;
  flex-shrink: 0;
  border-radius: 6px;
  display: grid;
  place-items: center;
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--accent);
  background: rgba(34, 211, 238, 0.08);
  border: 1px solid rgba(34, 211, 238, 0.16);
}
.guide-steps strong {
  display: block;
  font-size: 11.5px;
  font-weight: 600;
}
.guide-steps p {
  margin: 3px 0 0;
  font-size: 10.5px;
  color: var(--faint);
  line-height: 1.6;
}
.guide-foot {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  padding: 10px 17px 14px;
  border-top: 1px solid var(--line);
  font-size: 10px;
  color: var(--faint);
}

@media (max-width: 1200px) {
  .stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .overview-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 560px) {
  .stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 9px;
  }
  .stat-card {
    padding: 12px 13px;
  }
  .stat-number {
    font-size: 21px;
  }
  .stat-link {
    display: none;
  }
}
</style>
