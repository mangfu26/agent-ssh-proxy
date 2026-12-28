<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertTriangle,
  Clock3,
  History,
  Loader2,
  OctagonX,
  Plus,
  RefreshCw,
  Send,
  SquareTerminal,
  TerminalSquare,
  Trash2,
} from 'lucide-vue-next'
import StatusBadge from '../components/StatusBadge.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import OutputViewer from '../components/OutputViewer.vue'
import TerminalCreateDialog from '../components/TerminalCreateDialog.vue'
import CopyButton from '../components/CopyButton.vue'
import { api } from '../api/endpoints'
import type { Host, Profile, Task, Terminal } from '../api/types'
import { ApiError } from '../api/client'
import { confirmAction } from '../lib/dialogs'
import { errorMessage, toast } from '../lib/toast'
import { isTaskActive } from '../lib/status'
import { testProfileInteractive } from '../lib/trust'
import { formatDateTime, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'
import { useFitLadder } from '../lib/fit'

const route = useRoute()
const router = useRouter()

const TERMINAL_PAGE_SIZE = 100
const OPEN_TERMINAL_LIMIT = 500
const TASK_PAGE_SIZE = 50
const TASK_CAP = 500

const terminals = ref<Terminal[]>([])
const hosts = ref<Host[]>([])
const profiles = ref<Profile[]>([])
const loading = ref(true)
const listRefreshing = ref(false)
const listError = ref('')
const showClosed = ref(false)
const closedHasMore = ref(false)
const closedLoadingMore = ref(false)
const closedCursor = ref<string | null>(null)

const selectedId = ref<string | null>(null)
const tasks = ref<Task[]>([])
const tasksLoading = ref(false)
const tasksError = ref('')
const taskHasMore = ref(false)
const tasksLoadingMore = ref(false)
const viewTaskId = ref<string | null>(null)

const command = ref('')
const purpose = ref('')
const submitting = ref(false)
const interrupting = ref(false)
const closing = ref(false)

const createOpen = ref(false)
const creating = ref(false)
const createError = ref('')

// 工具条按实测宽度在 L0–L3 间降级（CSS 见下方 [data-level] 规则）
const toolbarEl = ref<HTMLElement | null>(null)
useFitLadder(toolbarEl, { maxLevel: 3 })

const hostMap = computed(() => new Map(hosts.value.map((host) => [host.id, host])))
const profileMap = computed(() => new Map(profiles.value.map((profile) => [profile.id, profile])))

const statusRank: Record<string, number> = {
  running: 0,
  starting: 1,
  idle: 2,
  disconnected: 3,
  closed: 4,
}

const sortedTerminals = computed(() =>
  [...terminals.value].sort((a, b) => {
    const rank = (statusRank[a.status] ?? 9) - (statusRank[b.status] ?? 9)
    if (rank !== 0) return rank
    return new Date(b.last_activity).getTime() - new Date(a.last_activity).getTime()
  }),
)

const selected = computed(() => terminals.value.find((terminal) => terminal.id === selectedId.value) ?? null)

const sortedTasks = computed(() =>
  [...tasks.value].sort((a, b) => {
    const diff = new Date(b.created_at).getTime() - new Date(a.created_at).getTime()
    if (diff !== 0) return diff
    return b.id.localeCompare(a.id)
  }),
)

const viewTask = computed(() => tasks.value.find((task) => task.id === viewTaskId.value) ?? null)
const viewTaskActive = computed(() => isTaskActive(viewTask.value?.status))

const canSubmit = computed(() => {
  if (!selected.value || submitting.value) return false
  return !['closed', 'disconnected', 'starting'].includes(selected.value.status)
})

const submitBlockReason = computed(() => {
  if (!selected.value) return '请选择终端'
  if (selected.value.status === 'starting') return '终端正在启动'
  if (selected.value.status === 'closed') return '终端已关闭'
  if (selected.value.status === 'disconnected') return '终端已断开，请关闭后重新创建'
  return ''
})

const activeCount = computed(
  () => terminals.value.filter((terminal) => terminal.status !== 'closed').length,
)
const closedCount = computed(
  () => terminals.value.filter((terminal) => terminal.status === 'closed').length,
)
const closedFootLabel = computed(() => {
  const loaded = `已加载 ${closedCount.value} 个已关闭终端`
  return closedHasMore.value ? `${loaded} · 每页 ${TERMINAL_PAGE_SIZE} 个` : `${loaded} · 已全部加载`
})

function hostOf(terminal: Terminal | null): Host | null {
  if (!terminal) return null
  return hostMap.value.get(terminal.host_id) ?? null
}

function profileOf(terminal: Terminal | null): Profile | null {
  if (!terminal) return null
  return profileMap.value.get(terminal.profile_id) ?? null
}

function commandPreview(value: string): string {
  const first = value.split('\n').find((line) => line.trim()) ?? value
  return first.trim()
}

function newRequestId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (char) => {
    const random = (Math.random() * 16) | 0
    const value = char === 'x' ? random : (random & 0x3) | 0x8
    return value.toString(16)
  })
}

function byCreatedAsc<T extends { id: string; created_at: string }>(a: T, b: T): number {
  const diff = new Date(a.created_at).getTime() - new Date(b.created_at).getTime()
  if (diff !== 0) return diff
  return a.id.localeCompare(b.id)
}

function mergeTerminals(...lists: Terminal[][]): Terminal[] {
  const map = new Map<string, Terminal>()
  for (const list of lists) {
    for (const terminal of list) map.set(terminal.id, terminal)
  }
  return [...map.values()]
}

function sortTasksNewest(list: Task[]): Task[] {
  return [...list].sort((a, b) => {
    const diff = new Date(b.created_at).getTime() - new Date(a.created_at).getTime()
    if (diff !== 0) return diff
    return b.id.localeCompare(a.id)
  })
}

function normalizeSelection(): void {
  if (selectedId.value && !terminals.value.some((terminal) => terminal.id === selectedId.value)) {
    selectedId.value = null
    tasks.value = []
    viewTaskId.value = null
  }
  if (!selectedId.value && terminals.value.length > 0) {
    selectedId.value = sortedTerminals.value[0]?.id ?? null
  }
}

let listEpoch = 0
let pendingListReload = false
let listPageEpoch = 0
let closedLoadMoreSeq = 0
let taskEpoch = 0
let pendingTasksReload = false
let tasksRequestSeq = 0
let tasksPageEpoch = 0
let tasksLoadMoreSeq = 0
let tasksCursor: string | null = null

async function loadLists(silent = false) {
  if (listRefreshing.value) {
    pendingListReload = true
    return
  }
  listRefreshing.value = true
  listPageEpoch += 1
  closedLoadMoreSeq += 1
  closedLoadingMore.value = false
  if (!silent) loading.value = true
  listError.value = ''
  const epochAtStart = listEpoch
  const requests: [
    Promise<Terminal[]>,
    Promise<Terminal[] | null>,
    Promise<Host[]>,
    Promise<Profile[]>,
  ] = [
    api.listTerminals({ scope: 'open', limit: OPEN_TERMINAL_LIMIT }),
    showClosed.value
      ? api.listTerminals({ scope: 'closed', limit: TERMINAL_PAGE_SIZE })
      : Promise.resolve(null),
    api.listHosts(),
    api.listProfiles(),
  ]
  const results = await Promise.allSettled(requests)
  const [t, c, h, p] = results
  if (t.status === 'fulfilled') {
    const closedList = c.status === 'fulfilled' && c.value ? c.value : []
    terminals.value = mergeTerminals(t.value, closedList)
    closedHasMore.value =
      c.status === 'fulfilled' && c.value !== null && c.value.length === TERMINAL_PAGE_SIZE
    closedCursor.value =
      closedList.length > 0 ? ([...closedList].sort(byCreatedAsc)[0]?.id ?? null) : null
    if (c.status === 'rejected') listError.value = errorMessage(c.reason)
    normalizeSelection()
  } else {
    listError.value = errorMessage(t.reason)
  }
  if (h.status === 'fulfilled') hosts.value = [...h.value].sort(byCreatedAsc)
  if (p.status === 'fulfilled') profiles.value = [...p.value].sort(byCreatedAsc)
  loading.value = false
  listRefreshing.value = false
  if (listEpoch !== epochAtStart) pendingListReload = true
  if (pendingListReload) {
    pendingListReload = false
    void loadLists(true)
  }
}

async function loadMoreClosed(): Promise<void> {
  if (
    closedLoadingMore.value ||
    listRefreshing.value ||
    !showClosed.value ||
    !closedHasMore.value
  ) {
    return
  }
  const cursor = closedCursor.value
  if (!cursor) {
    closedHasMore.value = false
    return
  }
  const seq = ++closedLoadMoreSeq
  const epochAtStart = listPageEpoch
  closedLoadingMore.value = true
  try {
    const page = await api.listTerminals({
      scope: 'closed',
      limit: TERMINAL_PAGE_SIZE,
      before: cursor,
    })
    if (seq !== closedLoadMoreSeq || epochAtStart !== listPageEpoch || !showClosed.value) return
    terminals.value = mergeTerminals(terminals.value, page)
    if (page.length > 0) {
      closedCursor.value = [...page].sort(byCreatedAsc)[0]?.id ?? cursor
    }
    closedHasMore.value = page.length === TERMINAL_PAGE_SIZE
    normalizeSelection()
  } catch (err) {
    if (seq === closedLoadMoreSeq && epochAtStart === listPageEpoch && showClosed.value) {
      toast.error('加载更早的已关闭终端失败', errorMessage(err))
    }
  } finally {
    if (seq === closedLoadMoreSeq) closedLoadingMore.value = false
  }
}

async function loadTasks(silent = false) {
  const terminalId = selectedId.value
  tasksPageEpoch += 1
  tasksLoadMoreSeq += 1
  tasksLoadingMore.value = false
  if (!terminalId) {
    tasks.value = []
    viewTaskId.value = null
    tasksError.value = ''
    taskHasMore.value = false
    tasksCursor = null
    return
  }
  const seq = ++tasksRequestSeq
  tasksLoading.value = true
  if (!silent) tasksError.value = ''
  const epochAtStart = taskEpoch
  try {
    const list = await api.listTasks({ terminal_id: terminalId, limit: TASK_PAGE_SIZE })
    if (seq !== tasksRequestSeq || selectedId.value !== terminalId) return
    const sorted = sortTasksNewest(list)
    tasks.value = sorted
    tasksCursor = sorted.length > 0 ? (sorted[sorted.length - 1]?.id ?? null) : null
    taskHasMore.value = list.length === TASK_PAGE_SIZE
    tasksError.value = ''
    if (!viewTaskId.value || !tasks.value.some((task) => task.id === viewTaskId.value)) {
      const current = selected.value?.current_task_id ?? null
      viewTaskId.value =
        (current && tasks.value.some((task) => task.id === current) ? current : null) ??
        sortedTasks.value[0]?.id ??
        null
    }
    if (taskEpoch !== epochAtStart) pendingTasksReload = true
  } catch (err) {
    if (seq === tasksRequestSeq && selectedId.value === terminalId) {
      tasksError.value = errorMessage(err)
    }
  } finally {
    if (seq === tasksRequestSeq) {
      tasksLoading.value = false
      if (pendingTasksReload) {
        pendingTasksReload = false
        if (selectedId.value) void loadTasks(true)
      }
    }
  }
}

async function loadMoreTasks(): Promise<void> {
  const terminalId = selectedId.value
  if (!terminalId || tasksLoadingMore.value || tasksLoading.value || !taskHasMore.value) return
  const cursor = tasksCursor
  if (!cursor) {
    taskHasMore.value = false
    return
  }
  const seq = ++tasksLoadMoreSeq
  const epochAtStart = tasksPageEpoch
  tasksLoadingMore.value = true
  try {
    const page = await api.listTasks({
      terminal_id: terminalId,
      limit: TASK_PAGE_SIZE,
      before: cursor,
    })
    if (
      seq !== tasksLoadMoreSeq ||
      epochAtStart !== tasksPageEpoch ||
      selectedId.value !== terminalId
    ) {
      return
    }
    const sortedPage = sortTasksNewest(page)
    if (sortedPage.length > 0) {
      tasksCursor = sortedPage[sortedPage.length - 1]?.id ?? cursor
    }
    const merged = new Map(tasks.value.map((task) => [task.id, task]))
    for (const task of page) {
      if (!merged.has(task.id)) merged.set(task.id, task)
    }
    tasks.value = sortTasksNewest([...merged.values()])
    taskHasMore.value = page.length === TASK_PAGE_SIZE
  } catch (err) {
    if (
      seq === tasksLoadMoreSeq &&
      epochAtStart === tasksPageEpoch &&
      selectedId.value === terminalId
    ) {
      toast.error('加载更早任务失败', errorMessage(err))
    }
  } finally {
    if (seq === tasksLoadMoreSeq) tasksLoadingMore.value = false
  }
}

function selectTerminal(id: string) {
  if (selectedId.value === id) return
  selectedId.value = id
  tasks.value = []
  viewTaskId.value = null
  const terminal = terminals.value.find((item) => item.id === id)
  viewTaskId.value = terminal?.current_task_id ?? null
  void router.replace({ query: { ...route.query, select: id } })
  void loadTasks()
}

function openCreate() {
  createError.value = ''
  createOpen.value = true
}

async function createTerminal(input: { profile_id: string; title?: string }) {
  if (creating.value) return
  creating.value = true
  createError.value = ''
  try {
    const profile = profileMap.value.get(input.profile_id)
    if (!profile) throw new Error('所选连接身份不存在，请刷新后重试。')
    const host = hostMap.value.get(profile.host_id)
    const tested = await testProfileInteractive(profile, host)
    if (!tested.ok) {
      if (tested.cancelled) {
        createError.value = '已取消：主机指纹未确认，终端未创建。'
        toast.info('已取消创建终端', '未确认主机指纹。')
      }
      return
    }
    const terminal = await api.createTerminal(input)
    toast.success('终端已创建', terminal.title || shortId(terminal.id))
    createOpen.value = false
    await loadLists(true)
    selectTerminal(terminal.id)
    await loadTasks()
  } catch (err) {
    createError.value = errorMessage(err)
    if (err instanceof ApiError && err.status === 409) {
      toast.warning('无法创建终端', err.message)
    }
  } finally {
    creating.value = false
  }
}

async function submitCommand() {
  if (!selected.value || submitting.value) return
  if (!command.value.trim()) {
    toast.warning('命令不能为空', '请输入要执行的命令。')
    return
  }
  submitting.value = true
  try {
    const task = await api.createTask({
      terminal_id: selected.value.id,
      command: command.value,
      purpose: purpose.value.trim() || undefined,
      actor_id: 'local-user',
      agent_id: 'web-console',
      request_id: newRequestId(),
    })
    toast.success('任务已提交', task.purpose || commandPreview(task.command))
    command.value = ''
    purpose.value = ''
    viewTaskId.value = task.id
    tasks.value = [task, ...tasks.value.filter((item) => item.id !== task.id)]
    await Promise.allSettled([loadLists(true), loadTasks(true)])
  } catch (err) {
    if (err instanceof ApiError && err.status === 409) {
      toast.warning('终端正忙', err.message)
    } else {
      toast.error('提交任务失败', errorMessage(err))
    }
  } finally {
    submitting.value = false
  }
}

async function interruptTask() {
  if (!viewTask.value || interrupting.value) return
  const accepted = await confirmAction({
    title: '中断任务',
    message: '确定中断当前正在执行的任务吗？',
    detail: `命令：${commandPreview(viewTask.value.command)}。中断后任务可能处于未知状态，请以最新任务详情为准。`,
    confirmText: '中断任务',
    danger: true,
  })
  if (!accepted) return
  interrupting.value = true
  try {
    await api.interruptTask(viewTask.value.id)
    toast.success('已发送中断请求', '任务状态将随后更新。')
    await loadTasks(true)
  } catch (err) {
    toast.error('中断任务失败', errorMessage(err))
  } finally {
    interrupting.value = false
  }
}

async function closeTerminal() {
  if (!selected.value || closing.value) return
  const accepted = await confirmAction({
    title: '关闭终端',
    message: `确定关闭终端「${selected.value.title || shortId(selected.value.id)}」吗？`,
    detail: '关闭后该终端无法再执行命令；历史任务仍保留在任务记录中。',
    confirmText: '关闭终端',
    danger: true,
  })
  if (!accepted) return
  closing.value = true
  try {
    const id = selected.value.id
    await api.deleteTerminal(id)
    toast.success('终端已关闭')
    selectedId.value = null
    tasks.value = []
    viewTaskId.value = null
    if (route.query.select) {
      const query = { ...route.query }
      delete query.select
      void router.replace({ query })
    }
    await loadLists(true)
  } catch (err) {
    toast.error('关闭终端失败', errorMessage(err))
  } finally {
    closing.value = false
  }
}

async function toggleShowClosed() {
  await loadLists(true)
}

async function selectFromQuery(id: string): Promise<boolean> {
  if (terminals.value.some((terminal) => terminal.id === id)) {
    if (selectedId.value !== id) selectedId.value = id
    return true
  }
  let fetched: Terminal
  try {
    fetched = await api.getTerminal(id)
  } catch {
    return false
  }
  if (fetched.status === 'closed' && !showClosed.value) {
    showClosed.value = true
    await loadLists(true)
  }
  if (!terminals.value.some((terminal) => terminal.id === fetched.id)) {
    terminals.value = mergeTerminals(terminals.value, [fetched])
  }
  normalizeSelection()
  if (selectedId.value !== id) selectedId.value = id
  return true
}

watch(selectedId, (value) => {
  if (!value) return
  const terminal = terminals.value.find((item) => item.id === value)
  tasks.value = []
  viewTaskId.value = terminal?.current_task_id ?? null
  void loadTasks()
})

watch(
  () => route.query.select,
  (value) => {
    if (typeof value === 'string' && value) {
      void selectFromQuery(value).then((found) => {
        if (!found) toast.warning('未找到指定终端', '它可能已关闭或不在当前数据中。')
      })
    }
  },
)

function upsertHost(host: Host): void {
  const next = hosts.value.filter((item) => item.id !== host.id)
  next.push(host)
  hosts.value = next.sort(byCreatedAsc)
}

function upsertProfile(profile: Profile): void {
  const next = profiles.value.filter((item) => item.id !== profile.id)
  next.push(profile)
  profiles.value = next.sort(byCreatedAsc)
}

function clearSelected(): void {
  selectedId.value = null
  tasks.value = []
  viewTaskId.value = null
}

function upsertTerminal(terminal: Terminal): void {
  const index = terminals.value.findIndex((item) => item.id === terminal.id)
  if (terminal.status === 'closed') {
    if (!showClosed.value) {
      if (index >= 0) {
        terminals.value = terminals.value.filter((item) => item.id !== terminal.id)
        if (selectedId.value === terminal.id) clearSelected()
      }
      normalizeSelection()
      return
    }
    if (index < 0) return
    const next = [...terminals.value]
    next[index] = terminal
    terminals.value = next
    normalizeSelection()
    return
  }
  if (index >= 0) {
    const next = [...terminals.value]
    next[index] = terminal
    terminals.value = next
  } else {
    terminals.value = [...terminals.value, terminal]
  }
  normalizeSelection()
}

function upsertTaskForSelected(task: Task): void {
  if (!selectedId.value || task.terminal_id !== selectedId.value) return
  taskEpoch += 1
  const merged = sortTasksNewest([
    ...tasks.value.filter((item) => item.id !== task.id),
    task,
  ])
  if (merged.length > TASK_CAP) {
    const kept = merged.slice(0, TASK_CAP)
    tasksCursor = kept[kept.length - 1]?.id ?? tasksCursor
    taskHasMore.value = true
    tasks.value = kept
  } else {
    tasks.value = merged
  }
  if (!viewTaskId.value || !tasks.value.some((item) => item.id === viewTaskId.value)) {
    const current = selected.value?.current_task_id ?? null
    viewTaskId.value =
      (current && tasks.value.some((item) => item.id === current) ? current : null) ??
      sortedTasks.value[0]?.id ??
      null
  }
}

useStreamEvent<Terminal>(['terminal.created', 'terminal.updated'], (terminal) => {
  listEpoch += 1
  upsertTerminal(terminal)
})
useStreamEvent<{ id: string }>('terminal.deleted', (payload) => {
  listEpoch += 1
  const existing = terminals.value.find((item) => item.id === payload.id)
  if (!showClosed.value) {
    if (existing) {
      terminals.value = terminals.value.filter((item) => item.id !== payload.id)
      if (selectedId.value === payload.id) clearSelected()
      normalizeSelection()
    }
    return
  }
  if (existing && existing.status !== 'closed') {
    terminals.value = terminals.value.map((item) =>
      item.id === payload.id ? { ...item, status: 'closed' as const } : item,
    )
  }
})
useStreamEvent<Host>(['host.created', 'host.updated'], (host) => {
  listEpoch += 1
  upsertHost(host)
})
useStreamEvent<{ id: string }>('host.deleted', (payload) => {
  listEpoch += 1
  hosts.value = hosts.value.filter((host) => host.id !== payload.id)
  profiles.value = profiles.value.filter((profile) => profile.host_id !== payload.id)
})
useStreamEvent<Profile>(['profile.created', 'profile.updated'], (profile) => {
  listEpoch += 1
  upsertProfile(profile)
})
useStreamEvent<{ id: string }>('profile.deleted', (payload) => {
  listEpoch += 1
  profiles.value = profiles.value.filter((profile) => profile.id !== payload.id)
})
useStreamEvent<Task>(['task.created', 'task.updated'], (task) => {
  upsertTaskForSelected(task)
})
useResync(() => {
  void loadLists(true).then(() => {
    if (selectedId.value) void loadTasks(true)
  })
})

onMounted(async () => {
  await loadLists()
  const select = route.query.select
  if (typeof select === 'string' && select) {
    const found = await selectFromQuery(select)
    if (found) await loadTasks()
    else toast.warning('未找到指定终端', '它可能已关闭或不在当前数据中。')
  }
  if (route.query.new === '1') {
    openCreate()
    const query = { ...route.query }
    delete query.new
    void router.replace({ query })
  }
})
</script>

<template>
  <div class="terminals-view" :aria-busy="loading || listRefreshing ? 'true' : undefined">
    <div ref="toolbarEl" class="toolbar terminals-toolbar">
      <div class="toolbar-group">
        <label class="toggle-closed">
          <input v-model="showClosed" type="checkbox" @change="toggleShowClosed" />
          <span>显示已关闭</span>
        </label>
      </div>
      <div class="toolbar-group toolbar-actions">
        <button
          type="button"
          class="btn btn-ghost btn-sm refresh-btn"
          :disabled="listRefreshing"
          aria-label="刷新"
          title="刷新"
          @click="loadLists(true)"
        >
          <RefreshCw :size="13" :class="{ spin: listRefreshing }" />
          <span class="refresh-label">刷新</span>
        </button>
        <button type="button" class="btn btn-primary btn-sm" @click="openCreate">
          <Plus :size="14" /> 新建终端
        </button>
      </div>
    </div>

    <ErrorNote v-if="listError" :message="listError" detail="无法获取终端列表。" retryable @retry="loadLists()" />

    <Transition name="switch" mode="out-in">
      <div
        v-if="loading"
        key="skeleton"
        class="split-layout terminal-layout terminal-skeleton"
        role="status"
        aria-live="polite"
      >
        <span class="sr-only">正在加载终端…</span>
        <aside class="card terminal-list-panel" aria-hidden="true">
          <div class="panel-header terminal-list-head">
            <span class="skeleton sk-title"></span>
            <span class="skeleton sk-pill"></span>
          </div>
          <ul class="terminal-list skeleton-terminal-list">
            <li v-for="n in 6" :key="n" class="terminal-skeleton-item">
              <span class="skeleton-line"></span>
              <span class="skeleton-line"></span>
              <span class="skeleton-line"></span>
            </li>
          </ul>
          <div class="terminal-list-foot">
            <span class="skeleton-line sk-w36"></span>
          </div>
        </aside>

        <section class="workspace" aria-hidden="true">
          <div class="card skeleton-head-card">
            <div class="sk-head-top">
              <span class="skeleton sk-icon"></span>
              <div class="sk-stack sk-grow">
                <span class="skeleton-line sk-w28"></span>
                <span class="skeleton-line sk-w44"></span>
              </div>
              <span class="skeleton sk-btn-sm"></span>
            </div>
            <div class="ws-meta-grid">
              <div v-for="n in 4" :key="n" class="ws-meta">
                <span class="skeleton-line sk-w32"></span>
                <span class="skeleton-line sk-w60"></span>
              </div>
            </div>
          </div>

          <div class="card skeleton-command-card">
            <div class="panel-header">
              <div class="sk-stack">
                <span class="skeleton-line sk-w24"></span>
                <span class="skeleton-line sk-w44"></span>
              </div>
            </div>
            <div class="sk-form">
              <span class="skeleton sk-block"></span>
              <div class="sk-row">
                <span class="skeleton sk-field"></span>
                <span class="skeleton sk-btn"></span>
              </div>
            </div>
          </div>

          <div class="card skeleton-history-card">
            <div class="panel-header">
              <div class="sk-stack">
                <span class="skeleton-line sk-w24"></span>
                <span class="skeleton-line sk-w40"></span>
              </div>
              <span class="skeleton sk-btn-sm"></span>
            </div>
            <div class="sk-task-list">
              <div v-for="n in 3" :key="n" class="sk-task-row">
                <div class="sk-stack sk-grow">
                  <span class="skeleton-line sk-w48"></span>
                  <span class="skeleton-line sk-w32"></span>
                </div>
                <span class="skeleton sk-pill"></span>
              </div>
            </div>
            <div class="sk-foot">
              <span class="skeleton-line sk-w32"></span>
              <span class="skeleton-line sk-w24"></span>
            </div>
          </div>

          <div class="card skeleton-output-card">
            <div class="panel-header">
              <div class="sk-stack">
                <span class="skeleton-line sk-w24"></span>
                <span class="skeleton-line sk-w48"></span>
              </div>
              <span class="skeleton sk-btn-sm"></span>
            </div>
            <div class="sk-output-body">
              <span v-for="n in 6" :key="n" class="skeleton-line sk-out-line"></span>
            </div>
          </div>
        </section>
      </div>

      <div v-else key="content" class="split-layout terminal-layout">
      <aside class="card terminal-list-panel">
        <div class="panel-header terminal-list-head">
          <h2 class="panel-title"><SquareTerminal :size="15" /> 会话列表</h2>
          <span class="badge">{{ activeCount }} 活跃</span>
        </div>

        <div v-if="terminals.length === 0" class="list-empty">
          <EmptyState
            compact
            title="没有终端"
            description="新建终端后，可在此选择会话并提交命令。"
          >
            <template #icon><TerminalSquare :size="21" /></template>
            <template #action>
              <button type="button" class="btn btn-sm" @click="openCreate">
                <Plus :size="12" /> 新建终端
              </button>
            </template>
          </EmptyState>
        </div>

        <ul v-else class="terminal-list">
          <li v-for="terminal in sortedTerminals" :key="terminal.id">
            <button
              type="button"
              class="terminal-item"
              :class="{ selected: selectedId === terminal.id }"
              @click="selectTerminal(terminal.id)"
            >
              <span class="terminal-item-top">
                <span class="terminal-name">{{ terminal.title || shortId(terminal.id) }}</span>
                <StatusBadge :status="terminal.status" kind="terminal" :pulse="terminal.status === 'running'" />
              </span>
              <span class="terminal-target mono">
                {{ profileOf(terminal)?.username }}@{{ hostOf(terminal)?.address ?? shortId(terminal.host_id) }}
              </span>
              <span class="terminal-meta">
                <span>{{ profileOf(terminal)?.name ?? '连接身份' }}</span>
                <span>·</span>
                <span>{{ relativeTime(terminal.last_activity) }}</span>
              </span>
            </button>
          </li>
        </ul>
        <div v-if="showClosed" class="terminal-list-foot">
          <span>{{ closedFootLabel }}</span>
          <button
            v-if="closedHasMore"
            type="button"
            class="btn btn-ghost btn-xs"
            :disabled="closedLoadingMore || listRefreshing"
            @click="loadMoreClosed"
          >
            <Loader2 v-if="closedLoadingMore" :size="11" class="spin" />
            <History v-else :size="11" />
            {{ closedLoadingMore ? '加载中…' : '加载更早的已关闭终端' }}
          </button>
        </div>
      </aside>

      <section v-if="!selected" class="card workspace-empty">
        <EmptyState
          title="选择一个终端开始"
          description="从左侧选择终端，或新建终端并确认主机指纹。"
        >
          <template #icon><TerminalSquare :size="22" /></template>
          <template #action>
            <button type="button" class="btn" @click="openCreate">
              <Plus :size="14" /> 新建终端
            </button>
            <RouterLink to="/hosts" class="btn btn-ghost">管理主机</RouterLink>
          </template>
        </EmptyState>
      </section>

      <section v-else class="workspace">
        <div class="card workspace-head-card">
          <div class="workspace-head">
            <div class="workspace-title">
              <div class="ws-icon"><TerminalSquare :size="17" /></div>
              <div class="ws-title-main">
                <div class="ws-title-row">
                  <h2>{{ selected.title || shortId(selected.id) }}</h2>
                  <StatusBadge :status="selected.status" kind="terminal" :pulse="selected.status === 'running'" />
                </div>
                <p class="ws-sub mono">
                  {{ profileOf(selected)?.username }}@{{ hostOf(selected)?.address }}:{{ hostOf(selected)?.port }}
                </p>
              </div>
            </div>
            <div class="workspace-actions">
              <CopyButton :text="selected.id" label="复制 ID" />
              <button
                type="button"
                class="btn btn-danger"
                :disabled="closing"
                @click="closeTerminal"
              >
                <Loader2 v-if="closing" :size="13" class="spin" />
                <Trash2 v-else :size="13" />
                关闭终端
              </button>
            </div>
          </div>

          <div class="ws-meta-grid">
            <div class="ws-meta">
              <span>主机</span>
              <RouterLink :to="`/hosts`">{{ hostOf(selected)?.name ?? shortId(selected.host_id) }}</RouterLink>
            </div>
            <div class="ws-meta">
              <span>连接身份</span>
              <strong>{{ profileOf(selected)?.name ?? '-' }}</strong>
            </div>
            <div class="ws-meta">
              <span>创建时间</span>
              <strong class="mono">{{ formatDateTime(selected.created_at) }}</strong>
            </div>
            <div class="ws-meta">
              <span>最近活动</span>
              <strong>{{ relativeTime(selected.last_activity) }}</strong>
            </div>
          </div>
        </div>

        <div v-if="selected.status === 'disconnected'" class="notice warn">
          <AlertTriangle :size="15" />
          <div>
            终端已断开，请关闭后重新创建；任务状态请在任务详情确认。
            <span v-if="selected.last_error" class="last-error">最近错误：{{ selected.last_error }}</span>
          </div>
        </div>

        <div class="card command-card">
          <div class="panel-header">
            <div>
              <h2 class="panel-title"><Send :size="15" /> 执行命令</h2>
              <p class="panel-sub">任务异步执行，输出只读。</p>
            </div>
            <span v-if="selected.status === 'running'" class="badge warn">终端忙</span>
          </div>
          <form class="command-form" @submit.prevent="submitCommand">
            <label class="field">
              <span class="field-label">命令</span>
              <textarea
                v-model="command"
                class="textarea code-area command-input"
                rows="4"
                spellcheck="false"
                placeholder="输入要在远程主机执行的命令，例如：uname -a"
              />
            </label>
            <div class="command-bottom">
              <label class="field purpose-field">
                <span class="field-label">目的（可选）</span>
                <input v-model="purpose" class="input" placeholder="说明这条命令的意图，便于审计" maxlength="200" />
              </label>
              <div class="command-actions">
                <span v-if="submitBlockReason" class="block-hint">{{ submitBlockReason }}</span>
                <button type="submit" class="btn" :disabled="!canSubmit">
                  <Loader2 v-if="submitting" :size="14" class="spin" />
                  <Send v-else :size="14" />
                  {{ submitting ? '提交中…' : '提交任务' }}
                </button>
              </div>
            </div>
            <p v-if="selected.status === 'running'" class="busy-hint">
              终端忙时提交会返回“终端正忙”。
            </p>
          </form>
        </div>

        <div class="card history-card">
          <div class="panel-header">
            <div>
              <h2 class="panel-title"><History :size="15" /> 本终端任务</h2>
              <p class="panel-sub">点击任务查看输出。</p>
            </div>
            <button type="button" class="btn btn-ghost btn-xs" :disabled="tasksLoading" @click="loadTasks()">
              <RefreshCw :size="11" :class="{ spin: tasksLoading }" /> 刷新
            </button>
          </div>

          <div v-if="tasksError" class="history-error">
            <ErrorNote :message="tasksError" retryable @retry="loadTasks()" />
          </div>

          <div v-if="sortedTasks.length === 0" class="history-empty">
            <p>还没有任务记录，提交第一条命令后显示在此。</p>
          </div>

          <div v-else class="task-list">
            <div
              v-for="task in sortedTasks"
              :key="task.id"
              class="task-row"
              :class="{ selected: task.id === viewTaskId }"
              role="button"
              tabindex="0"
              @click="viewTaskId = task.id"
              @keydown.enter.prevent="viewTaskId = task.id"
              @keydown.space.prevent="viewTaskId = task.id"
            >
              <div class="task-main">
                <span class="task-command mono">{{ commandPreview(task.command) }}</span>
                <span class="task-purpose">{{ task.purpose || '未填写目的' }} · {{ relativeTime(task.created_at) }}</span>
              </div>
              <div class="task-right">
                <StatusBadge :status="task.status" kind="task" :pulse="isTaskActive(task.status)" />
                <span class="task-exit mono">{{ task.exit_code === null || task.exit_code === undefined ? '-' : `exit ${task.exit_code}` }}</span>
                <RouterLink
                  :to="`/tasks/${task.id}`"
                  class="btn btn-ghost btn-xs task-detail-link"
                  @click.stop
                  @keydown.stop
                >
                  详情
                </RouterLink>
              </div>
            </div>
          </div>

          <div v-if="sortedTasks.length > 0" class="history-foot">
            <span>已加载 {{ tasks.length }} 条 · 每页 {{ TASK_PAGE_SIZE }} 条</span>
            <button
              v-if="taskHasMore"
              type="button"
              class="btn btn-ghost btn-xs"
              :disabled="tasksLoadingMore || tasksLoading"
              @click="loadMoreTasks"
            >
              <Loader2 v-if="tasksLoadingMore" :size="11" class="spin" />
              <History v-else :size="11" />
              {{ tasksLoadingMore ? '加载中…' : '加载更早任务' }}
            </button>
          </div>
        </div>

        <div class="card output-card">
          <div class="panel-header output-head">
            <div class="output-head-main">
              <h2 class="panel-title"><Clock3 :size="15" /> 任务输出</h2>
              <div v-if="viewTask" class="output-task-meta">
                <StatusBadge :status="viewTask.status" kind="task" :pulse="isTaskActive(viewTask.status)" />
                <span class="output-task-id mono">{{ shortId(viewTask.id, 12) }}</span>
                <span class="output-task-time">{{ formatDateTime(viewTask.created_at) }}</span>
              </div>
              <p v-else class="panel-sub">从上方任务列表选择一条任务。</p>
            </div>
            <button
              v-if="viewTask && viewTaskActive"
              type="button"
              class="btn btn-danger btn-sm"
              :disabled="interrupting"
              @click="interruptTask"
            >
              <Loader2 v-if="interrupting" :size="12" class="spin" />
              <OctagonX v-else :size="12" />
              中断任务
            </button>
          </div>

          <div v-if="viewTask?.status === 'unknown'" class="notice warn unknown-warning">
            <AlertTriangle :size="15" />
            <div>
              该任务结果未知。请不要盲目重复执行命令，先检查目标主机的实际状态并查看审计记录。
            </div>
          </div>

          <div v-if="viewTask" class="view-task-summary">
            <div>
              <span class="summary-label">原始命令</span>
              <pre class="summary-command">{{ viewTask.command }}</pre>
            </div>
            <div class="summary-meta">
              <span>目的：{{ viewTask.purpose || '未填写' }}</span>
              <span>退出码：{{ viewTask.exit_code ?? '-' }}</span>
              <span>执行者：{{ viewTask.actor_id }}</span>
            </div>
          </div>

          <OutputViewer
            :task-id="viewTaskId"
            :active="viewTaskActive"
            empty-hint="选择任务后在此查看增量输出；原始输出可下载。"
          />
        </div>
      </section>
      </div>
    </Transition>

    <TerminalCreateDialog
      :open="createOpen"
      :profiles="profiles"
      :hosts="hosts"
      :pending="creating"
      :error="createError"
      @close="createOpen = false"
      @submit="createTerminal"
    />
  </div>
</template>

<style scoped>
.terminals-view {
  container-type: inline-size;
  min-width: 0;
}

.toolbar {
  min-height: 40px;
}

.terminals-toolbar {
  flex-wrap: nowrap;
  min-width: 0;
}

.terminals-toolbar .toolbar-group {
  flex-wrap: nowrap;
}

.terminals-toolbar .toolbar-actions {
  flex: none;
  margin-left: auto;
}

.toggle-closed {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: var(--text-2);
  cursor: pointer;
  user-select: none;
}

.terminal-layout {
  grid-template-columns: minmax(260px, 318px) minmax(0, 1fr);
  align-items: start;
}

.terminal-list-panel {
  position: sticky;
  top: 14px;
  max-height: calc(100dvh - var(--topbar-h) - 32px);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.list-empty {
  padding: 10px;
}

.terminal-list {
  list-style: none;
  margin: 0;
  padding: 5px;
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
}
.terminal-list-foot {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  padding: 6px 10px;
  border-top: 1px solid var(--line-1);
  font-size: 10.5px;
  color: var(--text-3);
}
.terminal-item {
  width: 100%;
  text-align: left;
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 9px 10px;
  border-radius: var(--radius-12);
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-1);
  transition:
    background-color var(--dur-2) var(--ease),
    border-color var(--dur-2) var(--ease);
}
.terminal-item:hover {
  background: var(--surface-hover);
}
.terminal-item.selected {
  background: var(--accent-soft);
}
.terminal-item.selected .terminal-name {
  color: var(--accent);
}
.terminal-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.terminal-name {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-1);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.terminal-target {
  font-size: 10.5px;
  color: var(--text-2);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.terminal-meta {
  display: flex;
  gap: 4px;
  font-size: 10px;
  color: var(--text-3);
}

.workspace {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}
.workspace-empty {
  padding: 16px;
}

.workspace-head-card {
  overflow: hidden;
}
.workspace-head {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  padding: 12px 14px;
}
.workspace-title {
  display: flex;
  gap: 10px;
  min-width: 0;
}
.ws-icon {
  width: 32px;
  height: 32px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  border-radius: var(--radius-12);
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid var(--accent-line);
}
.ws-title-main {
  min-width: 0;
}
.ws-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.ws-title-row h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 700;
  letter-spacing: -0.01em;
  overflow-wrap: anywhere;
}
.ws-sub {
  margin: 3px 0 0;
  font-size: 10.5px;
  color: var(--text-3);
  overflow-wrap: anywhere;
}
.workspace-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.ws-meta-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 1px;
  background: var(--line-1);
  border-top: 1px solid var(--line-1);
}
.ws-meta {
  background: var(--surface-1);
  padding: 8px 14px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.ws-meta > span {
  font-size: 10px;
  color: var(--text-3);
}
.ws-meta strong,
.ws-meta a {
  font-size: 11.5px;
  font-weight: 500;
  color: var(--text-1);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.ws-meta a:hover {
  color: var(--accent);
}

.command-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 10px 14px 14px;
}
.command-input {
  min-height: 88px;
  font-size: 12.5px;
}
.command-bottom {
  display: flex;
  gap: 12px;
  align-items: flex-end;
  flex-wrap: wrap;
}
.purpose-field {
  flex: 1;
  min-width: 190px;
}
.command-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  padding-bottom: 1px;
}
.block-hint {
  font-size: 11px;
  color: var(--text-3);
  max-width: 240px;
  line-height: 1.45;
}
.busy-hint {
  margin: 0;
  font-size: 11px;
  color: var(--text-3);
}
.last-error {
  display: block;
  margin-top: 4px;
  color: var(--danger);
  font-family: var(--font-mono);
  font-size: 10.5px;
  overflow-wrap: anywhere;
}

.history-error {
  padding: 10px 14px 0;
}
.history-empty {
  padding: 12px 14px 16px;
  font-size: 11.5px;
  color: var(--text-3);
}
.history-empty p {
  margin: 0;
}
.history-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  padding: 6px 12px 8px;
  border-top: 1px solid var(--line-1);
  font-size: 10.5px;
  color: var(--text-3);
}

.task-list {
  display: flex;
  flex-direction: column;
  padding: 5px;
  max-height: 300px;
  overflow-y: auto;
}
.task-row {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 10px;
  border-radius: var(--radius-12);
  background: transparent;
  color: var(--text-1);
  text-align: left;
  cursor: pointer;
  transition: background-color var(--dur-2) var(--ease);
}
.task-row:hover {
  background: var(--surface-hover);
}
.task-row.selected {
  background: var(--accent-soft);
}
.task-row.selected .task-command {
  color: var(--accent);
}
.task-main {
  min-width: 0;
  flex: 1;
}
.task-command {
  display: block;
  font-size: 11.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-1);
}
.task-purpose {
  display: block;
  margin-top: 2px;
  font-size: 10px;
  color: var(--text-3);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.task-right {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}
.task-exit {
  font-size: 10px;
  color: var(--text-3);
  min-width: 40px;
  text-align: right;
}
.task-detail-link {
  text-decoration: none;
}

.output-head {
  align-items: flex-start;
}
.output-head-main {
  min-width: 0;
}
.output-task-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-top: 6px;
}
.output-task-id {
  font-size: 10.5px;
  color: var(--text-2);
}
.output-task-time {
  font-size: 10.5px;
  color: var(--text-3);
}
.unknown-warning {
  margin: 12px 14px 0;
}
.view-task-summary {
  margin: 12px 14px 0;
  border: 1px solid var(--line-1);
  border-radius: var(--radius-12);
  background: var(--surface-2);
  padding: 10px 12px;
}
.summary-label {
  font-size: 10px;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-3);
}
.summary-command {
  margin: 4px 0 0;
  font-family: var(--font-mono);
  font-size: 11.5px;
  line-height: 1.6;
  color: var(--text-1);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 110px;
  overflow: auto;
}
.summary-meta {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
  margin-top: 8px;
  padding-top: 8px;
  border-top: 1px solid var(--line-1);
  font-size: 10.5px;
  color: var(--text-3);
}
.output-card :deep(.output-viewer) {
  margin: 12px 14px 0;
}
.output-card {
  padding-bottom: 14px;
}

/* ---------- 骨架屏（与双栏工作区同形） ---------- */

.terminal-skeleton .terminal-list {
  overflow: hidden;
}

.sk-stack {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}
.sk-grow {
  flex: 1;
  min-width: 0;
}
.sk-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.sk-icon {
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: var(--radius-12);
}
.sk-title {
  width: 96px;
  height: 16px;
  flex: none;
}
.sk-pill {
  width: 54px;
  height: 22px;
  flex: none;
  border-radius: var(--radius-pill);
}
.sk-btn-sm {
  width: 78px;
  height: 26px;
  flex: none;
  border-radius: var(--radius-pill);
}
.sk-btn {
  width: 96px;
  height: 30px;
  flex: none;
  border-radius: var(--radius-pill);
}
.sk-block {
  width: 100%;
  height: 88px;
  border-radius: var(--radius-12);
}
.sk-field {
  height: 32px;
  flex: 1;
  max-width: 60%;
  border-radius: var(--radius-12);
}
.sk-w24 {
  width: 24%;
}
.sk-w28 {
  width: 28%;
}
.sk-w32 {
  width: 32%;
}
.sk-w36 {
  width: 36%;
}
.sk-w40 {
  width: 40%;
}
.sk-w44 {
  width: 44%;
}
.sk-w48 {
  width: 48%;
}
.sk-w60 {
  width: 60%;
}

.terminal-skeleton-item {
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 6px;
  height: 62px;
  padding: 0 10px;
}
.terminal-skeleton-item .skeleton-line:nth-child(1) {
  width: 56%;
}
.terminal-skeleton-item .skeleton-line:nth-child(2) {
  width: 82%;
}
.terminal-skeleton-item .skeleton-line:nth-child(3) {
  width: 42%;
}

.skeleton-head-card {
  height: 120px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.sk-head-top {
  flex: 1;
  min-height: 0;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
}
.skeleton-head-card .ws-meta {
  gap: 6px;
}

.sk-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 10px 14px 14px;
}

.sk-task-list {
  display: flex;
  flex-direction: column;
  padding: 5px;
}
.sk-task-row {
  height: 46px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 0 10px;
}
.sk-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 12px 8px;
  border-top: 1px solid var(--line-1);
}

.skeleton-output-card {
  padding-bottom: 14px;
}
.sk-output-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 180px;
  margin: 12px 14px 0;
  padding: 12px 14px;
  border: 1px solid var(--line-1);
  border-radius: var(--radius-12);
  background: var(--bg);
}
.sk-out-line {
  height: 14px;
  flex: none;
}
.sk-out-line:nth-child(6n + 1) {
  width: 90%;
}
.sk-out-line:nth-child(6n + 2) {
  width: 64%;
}
.sk-out-line:nth-child(6n + 3) {
  width: 82%;
}
.sk-out-line:nth-child(6n + 4) {
  width: 54%;
}
.sk-out-line:nth-child(6n + 5) {
  width: 74%;
}
.sk-out-line:nth-child(6n + 6) {
  width: 62%;
}

/* 骨架 → 内容：整体淡入 + 上移 4px */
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

/* ---------- 响应式阶梯（L0 完整 → L3 最紧凑） ---------- */

.terminals-toolbar[data-level='1'],
.terminals-toolbar[data-level='2'],
.terminals-toolbar[data-level='3'] {
  gap: 4px 6px;
}
.terminals-toolbar[data-level='1'] .toolbar-group,
.terminals-toolbar[data-level='2'] .toolbar-group,
.terminals-toolbar[data-level='3'] .toolbar-group {
  gap: 4px;
}
.terminals-toolbar[data-level='2'] .refresh-label,
.terminals-toolbar[data-level='3'] .refresh-label {
  display: none;
}
.terminals-toolbar[data-level='2'] .refresh-btn,
.terminals-toolbar[data-level='3'] .refresh-btn {
  width: 26px;
  padding: 0;
  gap: 0;
}
.terminals-toolbar[data-level='3'] {
  flex-wrap: wrap;
}
.terminals-toolbar[data-level='3'] .toolbar-actions {
  margin-left: auto;
}

@media (max-width: 900px) {
  .terminal-list-panel {
    top: 12px;
    max-height: calc(100dvh - var(--topbar-h) - 28px);
  }
}

@media (max-width: 620px) {
  .terminal-list-panel {
    top: 10px;
    max-height: calc(100dvh - var(--topbar-h) - 24px);
  }
}

/* ---------- 数据区块：容器查询 ---------- */

@container (max-width: 900px) {
  .terminal-layout {
    grid-template-columns: minmax(0, 1fr);
  }
  .terminal-list-panel {
    position: static;
    max-height: none;
  }
  .terminal-list {
    max-height: 260px;
    overflow-y: auto;
  }
}

@container (max-width: 760px) {
  .ws-meta-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .task-row {
    flex-wrap: wrap;
  }
  .task-right {
    width: 100%;
    justify-content: flex-end;
  }
}
</style>
