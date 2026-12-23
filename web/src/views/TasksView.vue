<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import {
  ArrowDownToLine,
  ArrowRight,
  FilterX,
  History,
  ListChecks,
  Loader2,
  RefreshCw,
  Search,
  SquareTerminal,
  TerminalSquare,
} from 'lucide-vue-next'
import StatusBadge from '../components/StatusBadge.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LoadingBlock from '../components/LoadingBlock.vue'
import OutputViewer from '../components/OutputViewer.vue'
import CopyButton from '../components/CopyButton.vue'
import { api } from '../api/endpoints'
import type { Host, Task, TaskSummary, Terminal } from '../api/types'
import { errorMessage, toast } from '../lib/toast'
import { isTaskActive, taskStatusOptions } from '../lib/status'
import { formatDateTime, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'

const tasks = ref<Task[]>([])
const hosts = ref<Host[]>([])
const terminals = ref<Terminal[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const taskHasMore = ref(false)
const loadingMore = ref(false)
const summary = ref<TaskSummary>({ active: 0, awaiting_approval: 0, abnormal_24h: 0 })
const summaryLoaded = ref(false)
let taskCursor: string | null = null

const statusFilter = ref('')
const hostFilter = ref('')
const terminalFilter = ref('')
const search = ref('')

const selectedId = ref('')
const followLatest = ref(true)
const tableWrap = ref<HTMLElement | null>(null)

const hostMap = computed(() => new Map(hosts.value.map((host) => [host.id, host])))
const terminalMap = computed(() => new Map(terminals.value.map((terminal) => [terminal.id, terminal])))

const terminalOptions = computed(() => {
  const list = hostFilter.value
    ? terminals.value.filter((terminal) => terminal.host_id === hostFilter.value)
    : terminals.value
  return [...list].sort((a, b) => (a.title || a.id).localeCompare(b.title || b.id))
})

const hasFilters = computed(
  () => Boolean(statusFilter.value || hostFilter.value || terminalFilter.value || search.value.trim()),
)

const filteredTasks = computed(() => {
  const q = search.value.trim().toLowerCase()
  let list = tasks.value
  if (q) {
    list = list.filter(
      (task) =>
        task.command.toLowerCase().includes(q) ||
        (task.purpose ?? '').toLowerCase().includes(q) ||
        task.id.toLowerCase().includes(q),
    )
  }
  return [...list].sort((a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime())
})

const activeCount = computed(() =>
  summaryLoaded.value
    ? summary.value.active
    : tasks.value.filter((task) => isTaskActive(task.status)).length,
)

const selectedTask = computed(
  () => tasks.value.find((task) => task.id === selectedId.value) ?? null,
)

function scrollListToTop(): void {
  nextTick(() => {
    const el = tableWrap.value
    if (el) el.scrollTop = 0
  })
}

function followLatestTask(): boolean {
  const latest = filteredTasks.value[0]
  if (!latest) {
    selectedId.value = ''
    return false
  }
  if (selectedId.value === latest.id) return false
  selectedId.value = latest.id
  return true
}

function ensureSelection(): void {
  if (filteredTasks.value.some((task) => task.id === selectedId.value)) return
  selectedId.value = filteredTasks.value[0]?.id ?? ''
}

function selectTask(id: string): void {
  const latest = filteredTasks.value[0]
  if (followLatest.value && latest && id !== latest.id) {
    followLatest.value = false
  }
  selectedId.value = id
}

function toggleFollowLatest(): void {
  if (followLatest.value) {
    followLatest.value = false
    return
  }
  followLatest.value = true
  if (followLatestTask()) scrollListToTop()
}

watch(
  filteredTasks,
  () => {
    if (followLatest.value) {
      if (followLatestTask()) scrollListToTop()
      return
    }
    ensureSelection()
  },
  { immediate: true },
)

function hostName(id?: string | null): string {
  if (!id) return '—'
  return hostMap.value.get(id)?.name ?? shortId(id)
}

function terminalName(id?: string | null): string {
  if (!id) return '—'
  const terminal = terminalMap.value.get(id)
  return terminal ? terminal.title || shortId(terminal.id) : shortId(id)
}

const TASK_PAGE_SIZE = 50
const TASK_CAP = 500
const TERMINAL_OPEN_LIMIT = 500
const TERMINAL_CLOSED_LIMIT = 100

function byCreatedAsc<T extends { id: string; created_at: string }>(a: T, b: T): number {
  const diff = new Date(a.created_at).getTime() - new Date(b.created_at).getTime()
  if (diff !== 0) return diff
  return a.id.localeCompare(b.id)
}

function compareTasksNewest(a: Task, b: Task): number {
  const diff = new Date(b.created_at).getTime() - new Date(a.created_at).getTime()
  if (diff !== 0) return diff
  return b.id.localeCompare(a.id)
}

function sortTasksNewest(list: Task[]): Task[] {
  return [...list].sort(compareTasksNewest)
}

function mergeTerminals(...lists: Terminal[][]): Terminal[] {
  const map = new Map<string, Terminal>()
  for (const list of lists) {
    for (const terminal of list) map.set(terminal.id, terminal)
  }
  return [...map.values()].sort(byCreatedAsc)
}

function matchesFilters(task: Task): boolean {
  if (statusFilter.value && task.status !== statusFilter.value) return false
  if (hostFilter.value && task.host_id !== hostFilter.value) return false
  if (terminalFilter.value && task.terminal_id !== terminalFilter.value) return false
  return true
}

function upsertHost(host: Host): void {
  const next = hosts.value.filter((item) => item.id !== host.id)
  next.push(host)
  hosts.value = next.sort(byCreatedAsc)
}

function upsertTerminal(terminal: Terminal): void {
  const exists = terminals.value.some((item) => item.id === terminal.id)
  if (!exists && terminal.status === 'closed') return
  terminals.value = [...terminals.value.filter((item) => item.id !== terminal.id), terminal].sort(
    byCreatedAsc,
  )
}

function applyTaskEvent(task: Task): void {
  const exists = tasks.value.some((item) => item.id === task.id)
  if (!matchesFilters(task)) {
    if (exists) tasks.value = tasks.value.filter((item) => item.id !== task.id)
    return
  }
  const merged = sortTasksNewest([
    ...tasks.value.filter((item) => item.id !== task.id),
    task,
  ])
  if (merged.length > TASK_CAP) {
    const kept = merged.slice(0, TASK_CAP)
    taskCursor = kept[kept.length - 1]?.id ?? taskCursor
    taskHasMore.value = true
    tasks.value = kept
    return
  }
  tasks.value = merged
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
        summaryLoaded.value = true
      } catch {
        summaryLoaded.value = false
      }
    } while (summaryPending)
  } finally {
    summaryRefreshing = false
  }
}

let eventEpoch = 0
let pendingReload = false
let pageEpoch = 0
let loadMoreSeq = 0
function markEvent(): void {
  eventEpoch += 1
}

async function load(silent = false) {
  if (refreshing.value) {
    pendingReload = true
    return
  }
  refreshing.value = true
  pageEpoch += 1
  loadMoreSeq += 1
  loadingMore.value = false
  if (!silent) loading.value = true
  loadError.value = ''
  const epochAtStart = eventEpoch
  const results = await Promise.allSettled([
    api.listTasks({
      status: statusFilter.value || undefined,
      host_id: hostFilter.value || undefined,
      terminal_id: terminalFilter.value || undefined,
      limit: TASK_PAGE_SIZE,
    }),
    api.listHosts(),
    api.listTerminals({ scope: 'open', limit: TERMINAL_OPEN_LIMIT }),
    api.listTerminals({ scope: 'closed', limit: TERMINAL_CLOSED_LIMIT }),
    api.taskSummary(),
  ])
  const [t, h, openTerms, closedTerms, s] = results
  if (t.status === 'fulfilled') {
    const sorted = sortTasksNewest(t.value)
    tasks.value = sorted
    taskCursor = sorted.length > 0 ? (sorted[sorted.length - 1]?.id ?? null) : null
    taskHasMore.value = t.value.length === TASK_PAGE_SIZE
  } else loadError.value = errorMessage(t.reason)
  if (h.status === 'fulfilled') hosts.value = [...h.value].sort(byCreatedAsc)
  if (openTerms.status === 'fulfilled' || closedTerms.status === 'fulfilled') {
    const lists: Terminal[][] = []
    if (openTerms.status === 'fulfilled') lists.push(openTerms.value)
    if (closedTerms.status === 'fulfilled') lists.push(closedTerms.value)
    terminals.value = mergeTerminals(...lists)
  }
  if (s.status === 'fulfilled') {
    summary.value = s.value
    summaryLoaded.value = true
  } else {
    summaryLoaded.value = false
  }
  loading.value = false
  refreshing.value = false
  if (eventEpoch !== epochAtStart) pendingReload = true
  if (pendingReload) {
    pendingReload = false
    void load(true)
  }
}

async function loadMoreTasks(): Promise<void> {
  if (loadingMore.value || refreshing.value || !taskHasMore.value) return
  const cursor = taskCursor
  if (!cursor) {
    taskHasMore.value = false
    return
  }
  const seq = ++loadMoreSeq
  const epochAtStart = pageEpoch
  loadingMore.value = true
  try {
    const page = await api.listTasks({
      status: statusFilter.value || undefined,
      host_id: hostFilter.value || undefined,
      terminal_id: terminalFilter.value || undefined,
      before: cursor,
      limit: TASK_PAGE_SIZE,
    })
    if (seq !== loadMoreSeq || epochAtStart !== pageEpoch) return
    const sortedPage = sortTasksNewest(page)
    if (sortedPage.length > 0) {
      taskCursor = sortedPage[sortedPage.length - 1]?.id ?? cursor
    }
    const merged = new Map(tasks.value.map((task) => [task.id, task]))
    for (const task of page) {
      if (!merged.has(task.id)) merged.set(task.id, task)
    }
    tasks.value = sortTasksNewest([...merged.values()])
    taskHasMore.value = page.length === TASK_PAGE_SIZE
  } catch (err) {
    if (seq === loadMoreSeq && epochAtStart === pageEpoch) {
      toast.error('加载更早任务失败', errorMessage(err))
    }
  } finally {
    if (seq === loadMoreSeq) loadingMore.value = false
  }
}

function clearFilters() {
  statusFilter.value = ''
  hostFilter.value = ''
  terminalFilter.value = ''
  search.value = ''
  awaitLoad()
}

function awaitLoad() {
  void load()
}

watch(hostFilter, () => {
  if (terminalFilter.value && !terminalOptions.value.some((terminal) => terminal.id === terminalFilter.value)) {
    terminalFilter.value = ''
  }
  void load(true)
})

watch([statusFilter, terminalFilter], () => {
  void load(true)
})

useStreamEvent<Task>(['task.created', 'task.updated'], (task) => {
  markEvent()
  applyTaskEvent(task)
  void refreshSummary()
})
useStreamEvent<Host>(['host.created', 'host.updated'], (host) => {
  markEvent()
  upsertHost(host)
})
useStreamEvent<{ id: string }>('host.deleted', (payload) => {
  markEvent()
  hosts.value = hosts.value.filter((host) => host.id !== payload.id)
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
useResync(() => {
  void load(true)
})

function commandPreview(value: string): string {
  const first = value.split('\n').find((line) => line.trim()) ?? value
  return first.trim()
}

onMounted(async () => {
  await load()
})
</script>

<template>
  <div class="tasks-view">
    <div class="filter-bar">
      <div class="field">
        <select v-model="statusFilter" class="select" aria-label="按状态筛选">
          <option value="">全部状态</option>
          <option v-for="option in taskStatusOptions" :key="option.value" :value="option.value">
            {{ option.label }}
          </option>
        </select>
      </div>
      <div class="field">
        <select v-model="hostFilter" class="select" aria-label="按主机筛选">
          <option value="">全部主机</option>
          <option v-for="host in hosts" :key="host.id" :value="host.id">{{ host.name }}</option>
        </select>
      </div>
      <div class="field">
        <select v-model="terminalFilter" class="select" aria-label="按终端筛选">
          <option value="">全部终端</option>
          <option v-for="terminal in terminalOptions" :key="terminal.id" :value="terminal.id">
            {{ terminal.title || shortId(terminal.id) }} · {{ hostName(terminal.host_id) }}
          </option>
        </select>
      </div>
      <div class="field filter-grow">
        <div class="search-inline">
          <Search :size="13" />
          <input v-model="search" class="input" placeholder="命令、目的或任务 ID…" aria-label="搜索任务" />
        </div>
      </div>
      <button
        v-if="hasFilters"
        type="button"
        class="btn btn-ghost btn-sm filter-reset"
        @click="clearFilters"
      >
        <FilterX :size="13" /> 清除筛选
      </button>
      <div class="toolbar-group tasks-bar-right">
        <span v-if="activeCount > 0" class="pill accent">{{ activeCount }} 个进行中</span>
        <button
          type="button"
          class="tool-chip"
          :class="{ active: followLatest }"
          :aria-pressed="followLatest"
          :title="followLatest ? '查看最新已开启' : '查看最新已关闭'"
          @click="toggleFollowLatest"
        >
          <ArrowDownToLine :size="13" />
          查看最新
        </button>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="refreshing" @click="load(true)">
          <RefreshCw :size="13" :class="{ spin: refreshing }" />
          刷新
        </button>
        <RouterLink to="/terminals?new=1" class="btn btn-primary btn-sm">
          <TerminalSquare :size="14" /> 新建终端
        </RouterLink>
      </div>
    </div>

    <ErrorNote v-if="loadError" :message="loadError" detail="无法获取任务列表。" retryable @retry="load()" />

    <div v-if="loading" class="card tasks-fill">
      <LoadingBlock label="正在加载任务…" />
    </div>

    <template v-else-if="!loadError">
      <div v-if="tasks.length === 0 && !hasFilters" class="tasks-empty">
        <EmptyState
          title="还没有任务"
          description="在终端页面向主机提交命令后，任务状态、退出码与输出都会记录在这里。"
        >
          <template #icon><ListChecks :size="22" /></template>
          <template #action>
            <RouterLink to="/terminals" class="btn">
              <TerminalSquare :size="14" /> 前往终端
            </RouterLink>
            <RouterLink to="/hosts" class="btn btn-ghost">配置主机</RouterLink>
          </template>
        </EmptyState>
      </div>

      <div v-else-if="filteredTasks.length === 0" class="tasks-empty">
        <EmptyState
          title="没有匹配的任务"
          description="当前筛选条件下没有任务。清除筛选或调整搜索关键词后再试。"
        >
          <template #icon><Search :size="22" /></template>
          <template #action>
            <button type="button" class="btn btn-ghost" @click="clearFilters">清除筛选</button>
          </template>
        </EmptyState>
      </div>

      <div v-else class="tasks-split">
        <div class="card table-card">
          <div ref="tableWrap" class="table-wrap">
            <table class="data-table tasks-table">
              <thead>
                <tr>
                  <th>命令 / 目的</th>
                  <th class="col-secondary">主机 / 终端</th>
                  <th>状态</th>
                  <th class="col-tertiary">退出码</th>
                  <th class="col-tertiary">执行者</th>
                  <th class="col-secondary">创建时间</th>
                  <th class="cell-actions">操作</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="task in filteredTasks"
                  :key="task.id"
                  class="task-row"
                  :class="{ selected: selectedId === task.id }"
                  @click="selectTask(task.id)"
                >
                  <td class="command-cell">
                    <button
                      type="button"
                      class="command-link mono"
                      :title="commandPreview(task.command)"
                      :aria-label="`预览命令：${commandPreview(task.command)}`"
                      @click.stop="selectTask(task.id)"
                    >
                      {{ commandPreview(task.command) }}
                    </button>
                    <span class="purpose-line">{{ task.purpose || '未填写目的' }}</span>
                  </td>
                  <td class="target-cell col-secondary">
                    <span class="target-host">{{ hostName(task.host_id) }}</span>
                    <span class="target-terminal mono">{{ terminalName(task.terminal_id) }}</span>
                  </td>
                  <td>
                    <StatusBadge :status="task.status" kind="task" :pulse="isTaskActive(task.status)" />
                  </td>
                  <td class="col-tertiary">
                    <span
                      class="exit-code mono"
                      :class="{
                        ok: task.exit_code === 0,
                        bad: typeof task.exit_code === 'number' && task.exit_code !== 0,
                      }"
                    >
                      {{ task.exit_code === null || task.exit_code === undefined ? '—' : task.exit_code }}
                    </span>
                  </td>
                  <td class="actor-cell col-tertiary">
                    <span class="actor-id mono">{{ task.actor_id }}</span>
                    <span class="actor-agent mono">{{ task.agent_id }}</span>
                  </td>
                  <td class="time-cell col-secondary">
                    <span class="time-relative">{{ relativeTime(task.created_at) }}</span>
                    <span class="time-absolute mono">{{ formatDateTime(task.created_at) }}</span>
                  </td>
                  <td class="cell-actions">
                    <RouterLink :to="`/tasks/${task.id}`" class="btn btn-ghost btn-xs" @click.stop>
                      详情 <ArrowRight :size="11" />
                    </RouterLink>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="table-foot">
            <span>已加载 {{ tasks.length }} 条 · 每页 {{ TASK_PAGE_SIZE }} 条</span>
            <button
              v-if="taskHasMore"
              type="button"
              class="btn btn-ghost btn-xs"
              :disabled="loadingMore || refreshing"
              @click="loadMoreTasks"
            >
              <Loader2 v-if="loadingMore" :size="11" class="spin" />
              <History v-else :size="11" />
              {{ loadingMore ? '加载中…' : '加载更早任务' }}
            </button>
          </div>
        </div>

        <div class="task-preview">
          <section class="card command-panel">
            <div class="panel-header">
              <h2 class="panel-title"><SquareTerminal :size="15" /> 命令</h2>
              <div v-if="selectedTask" class="command-head-actions">
                <CopyButton :text="selectedTask.command" label="复制命令" />
                <RouterLink :to="`/tasks/${selectedTask.id}`" class="btn btn-ghost btn-xs">
                  详情
                </RouterLink>
              </div>
            </div>
            <template v-if="selectedTask">
              <pre class="command-text">{{ selectedTask.command }}</pre>
              <div class="command-meta">
                <span
                  v-if="selectedTask.purpose"
                  class="meta-purpose"
                  :title="`目的：${selectedTask.purpose}`"
                >
                  目的：{{ selectedTask.purpose }}
                </span>
                <span v-else class="meta-purpose">未填写目的</span>
              </div>
            </template>
            <p v-else class="command-empty">在任务列表中选择一条任务，这里会显示完整命令。</p>
          </section>

          <OutputViewer
            :task-id="selectedTask?.id ?? null"
            :active="isTaskActive(selectedTask?.status)"
            fill
            empty-hint="选择任务后在此查看执行输出。"
          />
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.tasks-view {
  display: flex;
  flex-direction: column;
  gap: 10px;
  height: calc(100dvh - var(--topbar-h) - 38px);
  min-height: 520px;
}

.tasks-view > .filter-bar {
  margin-bottom: 0;
}

.filter-bar .field {
  flex: 0 1 150px;
  min-width: 120px;
}
.filter-bar .field.filter-grow {
  flex: 1 1 180px;
  max-width: 240px;
  min-width: 150px;
}
.filter-bar .select,
.filter-bar .input {
  width: 100%;
  min-width: 0;
}

.search-inline {
  position: relative;
}
.search-inline svg {
  position: absolute;
  left: 9px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-3);
  pointer-events: none;
}
.search-inline .input {
  padding-left: 28px;
}
.filter-reset {
  align-self: flex-end;
  margin-bottom: 3px;
}

.tasks-bar-right {
  margin-left: auto;
  height: 32px;
  align-items: center;
}

.tasks-fill {
  flex: 1;
  min-height: 0;
  display: flex;
  align-items: center;
  justify-content: center;
}

.tasks-empty {
  flex: 1;
  min-height: 0;
  display: flex;
}
.tasks-empty :deep(.empty-state) {
  flex: 1;
}

.tasks-split {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.table-card {
  flex: 1 1 0;
  min-height: 150px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.table-card .table-wrap {
  flex: 1;
  min-height: 0;
  overflow: auto;
}
.tasks-table thead th {
  position: sticky;
  top: 0;
  z-index: 1;
  background: var(--surface-1);
  box-shadow: inset 0 -1px 0 var(--line-1);
}
.tasks-table td {
  padding: 3px 10px;
}

.table-foot {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding: 6px 12px;
  border-top: 1px solid var(--line-1);
  font-size: 10.5px;
  color: var(--text-3);
}

.task-row {
  cursor: pointer;
}
.task-row.selected {
  background: var(--accent-soft);
}
.task-row.selected .command-link {
  color: var(--accent);
}

.command-cell {
  max-width: 360px;
  min-width: 170px;
}
.command-link {
  display: block;
  width: 100%;
  max-width: 100%;
  padding: 0;
  border: 0;
  background: none;
  font-family: var(--font-mono);
  font-size: 12px;
  font-weight: 500;
  line-height: 1.35;
  color: var(--text-1);
  text-align: left;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  cursor: pointer;
}
.command-link:hover {
  color: var(--accent);
}
.purpose-line {
  display: block;
  margin-top: 1px;
  font-size: 10.5px;
  line-height: 1.35;
  color: var(--text-3);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.task-preview {
  flex: 1 1 0;
  min-height: 170px;
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
  gap: 10px;
}
.task-preview > * {
  min-width: 0;
  min-height: 0;
}

.command-panel {
  display: flex;
  flex-direction: column;
  min-height: 0;
  overflow: hidden;
}
.command-head-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}
.command-text {
  flex: 1;
  min-height: 0;
  margin: 10px 12px 0;
  overflow: auto;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-1);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  tab-size: 4;
}
.command-meta {
  flex: none;
  display: flex;
  align-items: center;
  min-width: 0;
  margin-top: 8px;
  padding: 8px 12px 10px;
  border-top: 1px solid var(--line-1);
  font-size: 10.5px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
}
.meta-purpose {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}
.command-empty {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  margin: 0;
  padding: 12px;
  font-size: 11.5px;
  color: var(--text-3);
  text-align: center;
}

.target-cell span {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.target-host {
  font-size: 12px;
  color: var(--text-2);
}
.target-terminal {
  margin-top: 2px;
  font-size: 10px;
  color: var(--text-3);
}
.exit-code {
  font-size: 12px;
  color: var(--text-3);
}
.exit-code.ok {
  color: var(--success);
}
.exit-code.bad {
  color: var(--danger);
}
.actor-cell span {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.actor-id {
  font-size: 10.5px;
  color: var(--text-2);
}
.actor-agent {
  margin-top: 2px;
  font-size: 10px;
  color: var(--text-3);
}
.time-cell span {
  display: block;
  white-space: nowrap;
}
.time-relative {
  font-size: 11.5px;
  color: var(--text-2);
}
.time-absolute {
  margin-top: 2px;
  font-size: 10px;
  color: var(--text-3);
}

@media (max-width: 620px) {
  .tasks-bar-right {
    margin-left: 0;
    width: 100%;
    height: auto;
    min-height: 30px;
    justify-content: flex-end;
  }
}

@media (max-width: 900px) {
  .tasks-view {
    height: auto;
    min-height: 0;
  }
  .tasks-split {
    flex: none;
  }
  .table-card {
    flex: none;
    max-height: 55vh;
  }
  .task-preview {
    flex: none;
    grid-template-columns: minmax(0, 1fr);
  }
  .command-panel {
    max-height: 200px;
  }
  .task-preview :deep(.output-viewer.is-fill) {
    height: auto;
    min-height: 320px;
    max-height: 60vh;
  }
}

</style>
