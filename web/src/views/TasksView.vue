<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import {
  ArrowRight,
  FilterX,
  ListChecks,
  RefreshCw,
  Search,
  TerminalSquare,
} from 'lucide-vue-next'
import PageHeader from '../components/PageHeader.vue'
import StatusBadge from '../components/StatusBadge.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LoadingBlock from '../components/LoadingBlock.vue'
import { api } from '../api/endpoints'
import type { Host, Task, Terminal } from '../api/types'
import { errorMessage } from '../lib/toast'
import { isTaskActive, taskStatusOptions } from '../lib/status'
import { formatDateTime, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'

const tasks = ref<Task[]>([])
const hosts = ref<Host[]>([])
const terminals = ref<Terminal[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')

const statusFilter = ref('')
const hostFilter = ref('')
const terminalFilter = ref('')
const search = ref('')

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

const activeCount = computed(() => tasks.value.filter((task) => isTaskActive(task.status)).length)

function hostName(id?: string | null): string {
  if (!id) return '—'
  return hostMap.value.get(id)?.name ?? shortId(id)
}

function terminalName(id?: string | null): string {
  if (!id) return '—'
  const terminal = terminalMap.value.get(id)
  return terminal ? terminal.title || shortId(terminal.id) : shortId(id)
}

const TASK_LIMIT = 500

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
  const index = terminals.value.findIndex((item) => item.id === terminal.id)
  if (index >= 0) {
    const next = [...terminals.value]
    next[index] = terminal
    terminals.value = next
  } else {
    terminals.value = [...terminals.value, terminal]
  }
  terminals.value = [...terminals.value].sort(byCreatedAsc)
}

function applyTaskEvent(task: Task): void {
  const exists = tasks.value.some((item) => item.id === task.id)
  if (!matchesFilters(task)) {
    if (exists) tasks.value = tasks.value.filter((item) => item.id !== task.id)
    return
  }
  tasks.value = sortTasksNewest([
    ...tasks.value.filter((item) => item.id !== task.id),
    task,
  ]).slice(0, TASK_LIMIT)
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
    api.listTasks({
      status: statusFilter.value || undefined,
      host_id: hostFilter.value || undefined,
      terminal_id: terminalFilter.value || undefined,
    }),
    api.listHosts(),
    api.listTerminals(),
  ])
  const [t, h, term] = results
  if (t.status === 'fulfilled') tasks.value = sortTasksNewest(t.value).slice(0, TASK_LIMIT)
  else loadError.value = errorMessage(t.reason)
  if (h.status === 'fulfilled') hosts.value = [...h.value].sort(byCreatedAsc)
  if (term.status === 'fulfilled') terminals.value = [...term.value].sort(byCreatedAsc)
  loading.value = false
  refreshing.value = false
  if (eventEpoch !== epochAtStart) pendingReload = true
  if (pendingReload) {
    pendingReload = false
    void load(true)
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
    <PageHeader
      eyebrow="Execution"
      title="任务"
      description="所有通过终端提交的命令任务。任务异步执行，结果与输出均来自服务端记录。"
    >
      <template #actions>
        <span v-if="activeCount > 0" class="badge accent">{{ activeCount }} 个进行中</span>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="refreshing" @click="load(true)">
          <RefreshCw :size="13" :class="{ spin: refreshing }" />
          刷新
        </button>
        <RouterLink to="/terminals?new=1" class="btn btn-primary btn-sm">
          <TerminalSquare :size="14" /> 新建终端
        </RouterLink>
      </template>
    </PageHeader>

    <div class="filter-bar">
      <label class="field">
        <span class="field-label">状态</span>
        <select v-model="statusFilter" class="select">
          <option value="">全部状态</option>
          <option v-for="option in taskStatusOptions" :key="option.value" :value="option.value">
            {{ option.label }}
          </option>
        </select>
      </label>
      <label class="field">
        <span class="field-label">主机</span>
        <select v-model="hostFilter" class="select">
          <option value="">全部主机</option>
          <option v-for="host in hosts" :key="host.id" :value="host.id">{{ host.name }}</option>
        </select>
      </label>
      <label class="field">
        <span class="field-label">终端</span>
        <select v-model="terminalFilter" class="select">
          <option value="">全部终端</option>
          <option v-for="terminal in terminalOptions" :key="terminal.id" :value="terminal.id">
            {{ terminal.title || shortId(terminal.id) }} · {{ hostName(terminal.host_id) }}
          </option>
        </select>
      </label>
      <label class="field filter-grow">
        <span class="field-label">搜索</span>
        <div class="search-inline">
          <Search :size="13" />
          <input v-model="search" class="input" placeholder="命令、目的或任务 ID…" aria-label="搜索任务" />
        </div>
      </label>
      <button
        v-if="hasFilters"
        type="button"
        class="btn btn-ghost btn-sm filter-reset"
        @click="clearFilters"
      >
        <FilterX :size="13" /> 清除筛选
      </button>
    </div>

    <ErrorNote v-if="loadError" :message="loadError" detail="无法获取任务列表。" retryable @retry="load()" />

    <div v-if="loading" class="card">
      <LoadingBlock label="正在加载任务…" />
    </div>

    <template v-else-if="!loadError">
      <EmptyState
        v-if="tasks.length === 0 && !hasFilters"
        title="还没有任务"
        description="在终端页面向主机提交命令后，任务状态、退出码与输出都会记录在这里。"
      >
        <template #icon><ListChecks :size="22" /></template>
        <template #action>
          <RouterLink to="/terminals" class="btn btn-primary">
            <TerminalSquare :size="14" /> 前往终端
          </RouterLink>
          <RouterLink to="/hosts" class="btn btn-ghost">配置主机</RouterLink>
        </template>
      </EmptyState>

      <EmptyState
        v-else-if="filteredTasks.length === 0"
        title="没有匹配的任务"
        description="当前筛选条件下没有任务。清除筛选或调整搜索关键词后再试。"
      >
        <template #icon><Search :size="22" /></template>
        <template #action>
          <button type="button" class="btn btn-ghost" @click="clearFilters">清除筛选</button>
        </template>
      </EmptyState>

      <div v-else class="card">
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>命令 / 目的</th>
                <th>主机 / 终端</th>
                <th>状态</th>
                <th>退出码</th>
                <th>执行者</th>
                <th>创建时间</th>
                <th class="cell-actions">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="task in filteredTasks" :key="task.id">
                <td class="command-cell">
                  <RouterLink :to="`/tasks/${task.id}`" class="command-link mono">
                    {{ commandPreview(task.command) }}
                  </RouterLink>
                  <span class="purpose-line">{{ task.purpose || '未填写目的' }}</span>
                </td>
                <td class="target-cell">
                  <span>{{ hostName(task.host_id) }}</span>
                  <span class="tiny dim">{{ terminalName(task.terminal_id) }}</span>
                </td>
                <td>
                  <StatusBadge :status="task.status" kind="task" :pulse="isTaskActive(task.status)" />
                </td>
                <td>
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
                <td class="actor-cell">
                  <span class="mono tiny">{{ task.actor_id }}</span>
                  <span class="mono tiny dim">{{ task.agent_id }}</span>
                </td>
                <td class="time-cell">
                  <span>{{ relativeTime(task.created_at) }}</span>
                  <span class="tiny dim">{{ formatDateTime(task.created_at) }}</span>
                </td>
                <td class="cell-actions">
                  <RouterLink :to="`/tasks/${task.id}`" class="btn btn-ghost btn-xs">
                    详情 <ArrowRight :size="11" />
                  </RouterLink>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.search-inline {
  position: relative;
}
.search-inline svg {
  position: absolute;
  left: 9px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--faint);
  pointer-events: none;
}
.search-inline .input {
  padding-left: 28px;
}
.filter-reset {
  margin-bottom: 1px;
}

.command-cell {
  max-width: 360px;
  min-width: 200px;
}
.command-link {
  display: block;
  font-size: 11.5px;
  color: var(--text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.command-link:hover {
  color: var(--accent);
}
.purpose-line {
  display: block;
  margin-top: 3px;
  font-size: 10px;
  color: var(--faint);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.target-cell span {
  display: block;
  font-size: 11.5px;
}
.target-cell .tiny {
  margin-top: 2px;
}
.exit-code {
  font-size: 12px;
  color: var(--muted);
}
.exit-code.ok {
  color: var(--ok);
}
.exit-code.bad {
  color: var(--danger);
}
.actor-cell span {
  display: block;
  font-size: 10px;
}
.time-cell span {
  display: block;
  font-size: 11px;
}
.time-cell .tiny {
  margin-top: 2px;
}
</style>
