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
import ColumnFilter from '../components/ColumnFilter.vue'
import OutputViewer from '../components/OutputViewer.vue'
import CopyButton from '../components/CopyButton.vue'
import { api } from '../api/endpoints'
import type { Host, Task, TaskSummary, Terminal } from '../api/types'
import { errorMessage, toast } from '../lib/toast'
import { isTaskActive, taskStatusOptions } from '../lib/status'
import { formatDateTime, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'
import { useFitLadder } from '../lib/fit'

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

// 工具条按实测宽度在 L0–L4 间降级（不换行），各级样式见下方 [data-level] 规则
const barEl = ref<HTMLElement | null>(null)
useFitLadder(barEl, { maxLevel: 4 })

const hostMap = computed(() => new Map(hosts.value.map((host) => [host.id, host])))
const terminalMap = computed(() => new Map(terminals.value.map((terminal) => [terminal.id, terminal])))

const terminalOptions = computed(() => {
  const list = hostFilter.value
    ? terminals.value.filter((terminal) => terminal.host_id === hostFilter.value)
    : terminals.value
  return [...list].sort((a, b) => (a.title || a.id).localeCompare(b.title || b.id))
})

const statusFilterOptions = computed(() =>
  taskStatusOptions.map((option) => ({ value: option.value as string, label: option.label })),
)
const hostFilterOptions = computed(() =>
  hosts.value.map((host) => ({ value: host.id, label: host.name })),
)
const terminalFilterOptions = computed(() =>
  terminalOptions.value.map((terminal) => ({
    value: terminal.id,
    label: `${terminal.title || shortId(terminal.id)} · ${hostName(terminal.host_id)}`,
  })),
)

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

const listEmpty = computed(() => !loading.value && filteredTasks.value.length === 0)
const showPreview = computed(() => loading.value || filteredTasks.value.length > 0)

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

function onTaskRowKeydown(event: KeyboardEvent, id: string): void {
  if (event.key !== 'Enter' && event.key !== ' ') return
  const target = event.target as HTMLElement | null
  if (target && target.closest('a, button, select, input, textarea')) return
  event.preventDefault()
  selectTask(id)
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
  if (!id) return '-'
  return hostMap.value.get(id)?.name ?? shortId(id)
}

function terminalName(id?: string | null): string {
  if (!id) return '-'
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
let pendingVisible = false
let pageEpoch = 0
let loadMoreSeq = 0
function markEvent(): void {
  eventEpoch += 1
}

async function load(silent = false) {
  if (refreshing.value) {
    pendingReload = true
    if (!silent) pendingVisible = true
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
    const visible = pendingVisible
    pendingVisible = false
    void load(!visible)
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
  void load()
})

watch([statusFilter, terminalFilter], () => {
  void load()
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
    <div class="tasks-page">
      <div ref="barEl" class="filter-bar tasks-bar">
        <div class="bar-search">
          <Search :size="13" class="bar-search-icon" aria-hidden="true" />
          <input
            v-model="search"
            class="input bar-search-input"
            placeholder="命令、目的或任务 ID…"
            aria-label="搜索任务"
          />
        </div>
        <button
          v-if="hasFilters"
          type="button"
          class="btn btn-ghost btn-sm bar-reset"
          @click="clearFilters"
        >
          <FilterX :size="13" aria-hidden="true" />
          <span>清除筛选</span>
        </button>
        <div class="toolbar-group tasks-bar-right">
          <span v-if="activeCount > 0" class="pill accent active-pill">{{ activeCount }} 个进行中</span>
          <button
            type="button"
            class="tool-chip follow-chip"
            :class="{ active: followLatest }"
            :aria-pressed="followLatest"
            aria-label="查看最新"
            :title="followLatest ? '查看最新已开启' : '查看最新已关闭'"
            @click="toggleFollowLatest"
          >
            <ArrowDownToLine :size="13" aria-hidden="true" />
            <span class="follow-text">查看最新</span>
          </button>
          <button
            type="button"
            class="btn btn-ghost btn-sm refresh-btn"
            aria-label="刷新"
            title="刷新"
            :disabled="refreshing"
            @click="load(true)"
          >
            <RefreshCw :size="13" :class="{ spin: refreshing }" aria-hidden="true" />
            <span class="refresh-text">刷新</span>
          </button>
          <RouterLink to="/terminals?new=1" class="btn btn-primary btn-sm new-btn">
            <TerminalSquare :size="14" aria-hidden="true" /> 新建终端
          </RouterLink>
        </div>
      </div>

      <div class="sr-only" role="status" aria-live="polite">
        {{ loading ? '正在加载任务…' : refreshing ? '正在刷新任务…' : '' }}
      </div>

      <ErrorNote v-if="loadError" :message="loadError" detail="无法获取任务列表。" retryable @retry="load()" />

      <template v-if="!loadError">
        <div class="tasks-split" :class="{ 'is-empty': listEmpty }">
          <div class="card table-card" :class="{ 'is-empty': listEmpty }" :aria-busy="loading || refreshing">
            <div ref="tableWrap" class="table-wrap">
              <table class="data-table tasks-table">
                <thead>
                  <tr>
                    <th class="c-command">命令 / 目的</th>
                    <th class="c-host">
                      <ColumnFilter
                        v-model="hostFilter"
                        :options="hostFilterOptions"
                        label="主机"
                        ariaLabel="按主机筛选"
                        allLabel="全部主机"
                      />
                    </th>
                    <th class="c-terminal">
                      <ColumnFilter
                        v-model="terminalFilter"
                        :options="terminalFilterOptions"
                        label="终端"
                        ariaLabel="按终端筛选"
                        allLabel="全部终端"
                      />
                    </th>
                    <th class="c-status">
                      <ColumnFilter
                        v-model="statusFilter"
                        :options="statusFilterOptions"
                        label="状态"
                        ariaLabel="按状态筛选"
                        allLabel="全部状态"
                      />
                    </th>
                    <th class="c-exit num">退出码</th>
                    <th class="c-actor">执行者</th>
                    <th class="c-time">创建时间</th>
                    <th class="c-actions">操作</th>
                  </tr>
                </thead>
                <Transition name="switch" mode="out-in">
                  <tbody v-if="loading" key="loading" aria-hidden="true">
                    <tr v-for="n in 8" :key="`sk-${n}`" class="skeleton-row">
                      <td class="command-cell">
                        <div class="skeleton-line sk-line w-70" />
                        <div class="skeleton-line sk-line sk-sub w-42" />
                      </td>
                      <td><div class="skeleton-line sk-line w-75" /></td>
                      <td><div class="skeleton-line sk-line w-70" /></td>
                      <td><div class="skeleton-line sk-line sk-pill" /></td>
                      <td class="cell-exit"><div class="skeleton-line sk-line w-60 sk-right" /></td>
                      <td>
                        <div class="skeleton-line sk-line w-70" />
                        <div class="skeleton-line sk-line sk-sub w-45" />
                      </td>
                      <td>
                        <div class="skeleton-line sk-line w-70" />
                        <div class="skeleton-line sk-line sk-sub w-55" />
                      </td>
                      <td class="cell-actions"><div class="skeleton-line sk-line w-60 sk-right" /></td>
                    </tr>
                  </tbody>
                  <tbody v-else-if="filteredTasks.length" key="rows">
                    <tr
                      v-for="task in filteredTasks"
                      :key="task.id"
                      class="task-row"
                      :class="{ selected: selectedId === task.id }"
                      tabindex="0"
                      :aria-selected="selectedId === task.id"
                      @click="selectTask(task.id)"
                      @keydown="onTaskRowKeydown($event, task.id)"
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
                      <td class="cell-host">
                        <span class="host-name">{{ hostName(task.host_id) }}</span>
                      </td>
                      <td class="cell-terminal">
                        <span class="terminal-name mono">{{ terminalName(task.terminal_id) }}</span>
                      </td>
                      <td class="cell-status">
                        <StatusBadge :status="task.status" kind="task" :pulse="isTaskActive(task.status)" />
                      </td>
                      <td class="cell-exit">
                        <span
                          class="exit-code mono"
                          :class="{
                            ok: task.exit_code === 0,
                            bad: typeof task.exit_code === 'number' && task.exit_code !== 0,
                          }"
                        >
                          {{ task.exit_code === null || task.exit_code === undefined ? '-' : task.exit_code }}
                        </span>
                      </td>
                      <td class="actor-cell">
                        <span class="actor-id mono">{{ task.actor_id }}</span>
                        <span class="actor-agent mono">{{ task.agent_id }}</span>
                      </td>
                      <td class="time-cell">
                        <span class="time-relative">{{ relativeTime(task.created_at) }}</span>
                        <span class="time-absolute mono">{{ formatDateTime(task.created_at) }}</span>
                      </td>
                      <td class="cell-actions">
                        <RouterLink :to="`/tasks/${task.id}`" class="btn btn-ghost btn-xs" @click.stop>
                          详情 <ArrowRight :size="11" aria-hidden="true" />
                        </RouterLink>
                      </td>
                    </tr>
                  </tbody>
                  <tbody v-else key="empty"></tbody>
                </Transition>
              </table>
            </div>
            <div v-if="listEmpty" class="table-empty">
              <EmptyState
                v-if="tasks.length === 0 && !hasFilters"
                compact
                title="还没有任务"
                description="在终端页面向主机提交命令后，任务状态、退出码与输出都会记录在这里。"
              >
                <template #icon><ListChecks :size="22" /></template>
                <template #action>
                  <RouterLink to="/terminals" class="btn btn-sm">
                    <TerminalSquare :size="14" aria-hidden="true" /> 前往终端
                  </RouterLink>
                  <RouterLink to="/hosts" class="btn btn-ghost btn-sm">配置主机</RouterLink>
                </template>
              </EmptyState>
              <EmptyState
                v-else
                compact
                title="没有匹配的任务"
                description="当前筛选条件下没有任务。清除筛选或调整搜索关键词后再试。"
              >
                <template #icon><Search :size="22" /></template>
                <template #action>
                  <button type="button" class="btn btn-ghost btn-sm" @click="clearFilters">清除筛选</button>
                </template>
              </EmptyState>
            </div>
            <div class="table-foot">
              <span class="foot-info">已加载 {{ tasks.length }} 条 · 每页 {{ TASK_PAGE_SIZE }} 条</span>
              <button
                v-if="taskHasMore"
                type="button"
                class="btn btn-ghost btn-xs"
                :disabled="loadingMore || refreshing"
                @click="loadMoreTasks"
              >
                <Loader2 v-if="loadingMore" :size="11" class="spin" aria-hidden="true" />
                <History v-else :size="11" aria-hidden="true" />
                {{ loadingMore ? '加载中…' : '加载更早任务' }}
              </button>
            </div>
          </div>

          <Transition name="switch" mode="out-in">
            <div v-if="loading" key="preview-skeleton" class="task-preview" aria-hidden="true">
              <section class="card command-panel">
                <div class="panel-header">
                  <h2 class="panel-title"><SquareTerminal :size="15" /> 命令</h2>
                </div>
                <div class="sk-preview-body">
                  <div class="skeleton-line sk-line w-80" />
                  <div class="skeleton-line sk-line w-60" />
                  <div class="skeleton-line sk-line w-70" />
                </div>
                <div class="command-meta"><div class="skeleton-line sk-line w-40" /></div>
              </section>
              <section class="output-sk">
                <div class="sk-head"><div class="skeleton-line sk-line w-32" /></div>
                <div class="sk-preview-body">
                  <div class="skeleton-line sk-line w-90" />
                  <div class="skeleton-line sk-line w-75" />
                  <div class="skeleton-line sk-line w-84" />
                  <div class="skeleton-line sk-line w-50" />
                </div>
                <div class="sk-foot"><div class="skeleton-line sk-line w-45" /></div>
              </section>
            </div>
            <div v-else-if="showPreview" key="preview-live" class="task-preview">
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
          </Transition>
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
.tasks-view {
  flex: 1;
  min-height: 0;
  height: 100%;
  min-width: 0;
  display: flex;
  container-type: inline-size;
}

.tasks-page {
  flex: 1;
  width: 100%;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

/* ---------- 工具条：实测宽度阶梯（L0 完整 → L4 换行） ---------- */

.tasks-bar {
  align-items: center;
  flex-wrap: nowrap;
  gap: 8px;
  padding: 8px 10px;
  margin-bottom: 0;
  min-width: 0;
}

.bar-search {
  position: relative;
  flex: none;
  width: 240px;
  max-width: 100%;
}

.bar-search-icon {
  position: absolute;
  left: 9px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-3);
  pointer-events: none;
}

.tasks-bar .bar-search-input {
  width: 100%;
  padding-left: 28px;
}

.bar-reset {
  flex: none;
}

.tasks-bar-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: none;
  flex-wrap: nowrap;
  margin-left: auto;
}

.active-pill {
  white-space: nowrap;
}

/* L1：收紧内边距与间距，搜索框收窄到 200px */
.tasks-bar[data-level="1"],
.tasks-bar[data-level="2"],
.tasks-bar[data-level="3"],
.tasks-bar[data-level="4"] {
  padding: 6px 8px;
  gap: 6px;
}

.tasks-bar[data-level="1"] .bar-search {
  width: 200px;
}

/* L2：搜索框收窄到 160px，刷新按钮收为圆形图标（保留 aria-label/title） */
.tasks-bar[data-level="2"] .bar-search {
  width: 160px;
}

.tasks-bar[data-level="2"] .refresh-text,
.tasks-bar[data-level="3"] .refresh-text,
.tasks-bar[data-level="4"] .refresh-text {
  display: none;
}

.tasks-bar[data-level="2"] .refresh-btn,
.tasks-bar[data-level="3"] .refresh-btn,
.tasks-bar[data-level="4"] .refresh-btn {
  width: 26px;
  padding: 0;
}

/* L3：搜索框收窄到 140px，隐藏进行中计数胶囊，「查看最新」收为图标（保留 aria-label/title） */
.tasks-bar[data-level="3"] .bar-search {
  width: 140px;
}

.tasks-bar[data-level="3"] .active-pill,
.tasks-bar[data-level="4"] .active-pill {
  display: none;
}

.tasks-bar[data-level="3"] .follow-text,
.tasks-bar[data-level="4"] .follow-text {
  display: none;
}

.tasks-bar[data-level="3"] .follow-chip,
.tasks-bar[data-level="4"] .follow-chip {
  width: 26px;
  padding: 0;
}

/* L4：允许换行，操作组独占一行靠右，搜索框自适应剩余宽度 */
.tasks-bar[data-level="4"] {
  flex-wrap: wrap;
}

.tasks-bar[data-level="4"] .bar-search {
  width: auto;
  flex: 1 1 160px;
  min-width: 140px;
}

.tasks-bar[data-level="4"] .tasks-bar-right {
  flex: 1 1 100%;
  margin-left: 0;
  justify-content: flex-end;
}

/* ---------- 列表与预览布局 ---------- */

.tasks-split {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.tasks-split.is-empty {
  flex: none;
}

.table-card {
  flex: 1 1 0;
  min-height: 150px;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.table-card.is-empty {
  flex: none;
}

.table-card .table-wrap {
  flex: 1;
  min-height: 0;
  overflow: auto;
}

.tasks-table {
  width: 100%;
  min-width: 1060px;
  table-layout: fixed;
  border-collapse: separate;
  border-spacing: 0;
}

.tasks-table thead th {
  position: sticky;
  top: 0;
  z-index: 2;
  background: var(--surface-1);
  border-bottom: 1px solid var(--line-1);
}

.tasks-table th.c-host {
  width: 132px;
}
.tasks-table th.c-terminal {
  width: 150px;
}
.tasks-table th.c-status {
  width: 120px;
}
.tasks-table th.c-exit {
  width: 72px;
}
.tasks-table th.c-actor {
  width: 112px;
}
.tasks-table th.c-time {
  width: 138px;
}
.tasks-table th.c-actions {
  width: 78px;
  text-align: right;
}

.tasks-table tbody td {
  height: 38px;
  padding: 3px 10px;
  vertical-align: middle;
}

.table-empty {
  padding: 10px;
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

.foot-info {
  font-variant-numeric: tabular-nums;
}

/* ---------- 行与单元格 ---------- */

.task-row {
  cursor: pointer;
}

.task-row:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}

.task-row.selected {
  background: var(--accent-soft);
}
.task-row.selected .command-link {
  color: var(--accent);
}

.command-cell {
  min-width: 0;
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

.cell-host span,
.cell-terminal span,
.actor-cell span,
.time-cell span {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.host-name {
  font-size: 12px;
  color: var(--text-2);
}

.terminal-name {
  font-size: 10.5px;
  color: var(--text-3);
}

.cell-status :deep(.status-badge) {
  max-width: 100%;
}

.cell-exit {
  text-align: right;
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
  line-height: 1.3;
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
  line-height: 1.3;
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

/* ---------- 预览区 ---------- */

.task-preview {
  flex: 1 1 0;
  min-height: 170px;
  min-width: 0;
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

/* ---------- 骨架屏 ---------- */

.sk-line {
  height: 12px;
  max-width: 100%;
}

.sk-sub {
  height: 8px;
  margin-top: 5px;
}

.sk-pill {
  width: 58px;
  height: 20px;
  border-radius: var(--radius-pill);
}

.sk-right {
  margin-left: auto;
}

.w-32 {
  width: 32%;
}
.w-40 {
  width: 40%;
}
.w-42 {
  width: 42%;
}
.w-45 {
  width: 45%;
}
.w-50 {
  width: 50%;
}
.w-55 {
  width: 55%;
}
.w-60 {
  width: 60%;
}
.w-70 {
  width: 70%;
}
.w-75 {
  width: 75%;
}
.w-80 {
  width: 80%;
}
.w-84 {
  width: 84%;
}
.w-90 {
  width: 90%;
}

.sk-preview-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
}

.output-sk {
  display: flex;
  flex-direction: column;
  min-height: 0;
  border: 1px solid var(--line-1);
  border-radius: var(--radius-16);
  background: var(--surface-1);
  overflow: hidden;
}

.sk-head,
.sk-foot {
  flex: none;
  display: flex;
  align-items: center;
  padding: 10px 12px;
}

.sk-head {
  border-bottom: 1px solid var(--line-1);
  background: var(--surface-2);
}

.sk-foot {
  border-top: 1px solid var(--line-1);
}

/* ---------- 骨架 → 内容 / 筛选结果切换 ---------- */

.switch-enter-active {
  transition:
    opacity var(--dur-2) var(--ease),
    transform var(--dur-2) var(--ease);
}

.switch-leave-active {
  transition: opacity var(--dur-1) var(--ease);
}

.switch-enter-from {
  opacity: 0;
  transform: translateY(4px);
}

.switch-leave-to {
  opacity: 0;
}

/* ---------- 窄容器：自然高度 + 限高表格 + 上下堆叠预览 ---------- */

@container (max-width: 760px) {
  .tasks-page {
    flex: none;
  }
  .tasks-split,
  .tasks-split.is-empty {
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
  .task-preview .output-sk {
    min-height: 320px;
    max-height: 60vh;
  }
}
</style>
