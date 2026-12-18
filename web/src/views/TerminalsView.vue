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
import PageHeader from '../components/PageHeader.vue'
import StatusBadge from '../components/StatusBadge.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LoadingBlock from '../components/LoadingBlock.vue'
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

const route = useRoute()
const router = useRouter()

const terminals = ref<Terminal[]>([])
const hosts = ref<Host[]>([])
const profiles = ref<Profile[]>([])
const loading = ref(true)
const listRefreshing = ref(false)
const listError = ref('')
const showClosed = ref(false)

const selectedId = ref<string | null>(null)
const tasks = ref<Task[]>([])
const tasksLoading = ref(false)
const tasksError = ref('')
const viewTaskId = ref<string | null>(null)

const command = ref('')
const purpose = ref('')
const submitting = ref(false)
const interrupting = ref(false)
const closing = ref(false)

const createOpen = ref(false)
const creating = ref(false)
const createError = ref('')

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
let taskEpoch = 0
let pendingTasksReload = false
let tasksRequestSeq = 0

async function loadLists(silent = false) {
  if (listRefreshing.value) {
    pendingListReload = true
    return
  }
  listRefreshing.value = true
  if (!silent) loading.value = true
  listError.value = ''
  const epochAtStart = listEpoch
  const results = await Promise.allSettled([
    api.listTerminals(),
    api.listHosts(),
    api.listProfiles(),
  ])
  const [t, h, p] = results
  if (t.status === 'fulfilled') {
    const allTerminals = t.value
    terminals.value = showClosed.value
      ? allTerminals
      : allTerminals.filter((terminal) => terminal.status !== 'closed')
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

async function loadTasks(silent = false) {
  const terminalId = selectedId.value
  if (!terminalId) {
    tasks.value = []
    viewTaskId.value = null
    tasksError.value = ''
    return
  }
  const seq = ++tasksRequestSeq
  tasksLoading.value = true
  if (!silent) tasksError.value = ''
  const epochAtStart = taskEpoch
  try {
    const list = await api.listTasks({ terminal_id: terminalId })
    if (seq !== tasksRequestSeq || selectedId.value !== terminalId) return
    tasks.value = sortTasksNewest(list).slice(0, 500)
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
  if (!terminals.value.some((terminal) => terminal.id === id) && !showClosed.value) {
    showClosed.value = true
    await loadLists(true)
  }
  if (terminals.value.some((terminal) => terminal.id === id)) {
    if (selectedId.value !== id) selectedId.value = id
    return true
  }
  return false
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
  if (!showClosed.value && terminal.status === 'closed') {
    if (terminals.value.some((item) => item.id === terminal.id)) {
      terminals.value = terminals.value.filter((item) => item.id !== terminal.id)
      if (selectedId.value === terminal.id) clearSelected()
    }
    normalizeSelection()
    return
  }
  const index = terminals.value.findIndex((item) => item.id === terminal.id)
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
  tasks.value = sortTasksNewest([
    ...tasks.value.filter((item) => item.id !== task.id),
    task,
  ]).slice(0, 500)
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
  <div class="terminals-view">
    <PageHeader
      eyebrow="Sessions"
      title="终端"
      description="通过连接身份创建异步执行终端。命令以只读任务方式运行，适合 Agent 与运维脚本。"
    >
      <template #actions>
        <label class="toggle-closed">
          <input v-model="showClosed" type="checkbox" @change="toggleShowClosed" />
          <span>显示已关闭</span>
        </label>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="listRefreshing" @click="loadLists(true)">
          <RefreshCw :size="13" :class="{ spin: listRefreshing }" />
          刷新
        </button>
        <button type="button" class="btn btn-primary btn-sm" @click="openCreate">
          <Plus :size="14" /> 新建终端
        </button>
      </template>
    </PageHeader>

    <ErrorNote v-if="listError" :message="listError" detail="无法获取终端列表。" retryable @retry="loadLists()" />

    <div v-if="loading" class="card">
      <LoadingBlock label="正在加载终端…" />
    </div>

    <div v-else class="split-layout terminal-layout">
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
              <button type="button" class="btn btn-primary btn-sm" @click="openCreate">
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
      </aside>

      <section v-if="!selected" class="card workspace-empty">
        <EmptyState
          title="选择一个终端开始"
          description="从左侧选择终端查看状态与输出，或新建一个终端。创建终端前会先测试连接并确认主机指纹。"
        >
          <template #icon><TerminalSquare :size="22" /></template>
          <template #action>
            <button type="button" class="btn btn-primary" @click="openCreate">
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
              <div class="ws-icon"><TerminalSquare :size="18" /></div>
              <div>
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
                class="btn btn-ghost btn-sm danger-text"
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
              <strong>{{ profileOf(selected)?.name ?? '—' }}</strong>
            </div>
            <div class="ws-meta">
              <span>创建时间</span>
              <strong class="num">{{ formatDateTime(selected.created_at) }}</strong>
            </div>
            <div class="ws-meta">
              <span>最近活动</span>
              <strong>{{ relativeTime(selected.last_activity) }}</strong>
            </div>
          </div>
        </div>

        <div class="notice warn" v-if="selected.status === 'disconnected'">
          <AlertTriangle :size="15" />
          <div>
            终端已断开。请关闭该终端后重新创建；已排队或执行中的任务状态请到任务详情确认。
            <span v-if="selected.last_error" class="last-error">最近错误：{{ selected.last_error }}</span>
          </div>
        </div>

        <div class="card command-card">
          <div class="panel-header">
            <div>
              <h2 class="panel-title"><Send :size="15" /> 执行命令</h2>
              <p class="panel-sub">任务异步执行；输出只读，不能进行人类交互式终端接管。</p>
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
                <button type="submit" class="btn btn-primary" :disabled="!canSubmit">
                  <Loader2 v-if="submitting" :size="14" class="spin" />
                  <Send v-else :size="14" />
                  {{ submitting ? '提交中…' : '提交任务' }}
                </button>
              </div>
            </div>
            <p v-if="selected.status === 'running'" class="busy-hint">
              终端正在执行任务，此时提交可能返回“终端正忙”，属正常保护行为。
            </p>
          </form>
        </div>

        <div class="card history-card">
          <div class="panel-header">
            <div>
              <h2 class="panel-title"><History :size="15" /> 本终端任务</h2>
              <p class="panel-sub">点击任务查看输出；输出为只读增量视图。</p>
            </div>
            <button type="button" class="btn btn-ghost btn-xs" :disabled="tasksLoading" @click="loadTasks()">
              <RefreshCw :size="11" :class="{ spin: tasksLoading }" /> 刷新
            </button>
          </div>

          <div v-if="tasksError" class="history-error">
            <ErrorNote :message="tasksError" retryable @retry="loadTasks()" />
          </div>

          <div v-if="sortedTasks.length === 0" class="history-empty">
            <p>还没有任务记录。提交第一条命令后，任务与输出会显示在这里。</p>
          </div>

          <div v-else class="task-list">
            <button
              v-for="task in sortedTasks"
              :key="task.id"
              type="button"
              class="task-row"
              :class="{ selected: task.id === viewTaskId }"
              @click="viewTaskId = task.id"
            >
              <div class="task-main">
                <span class="task-command mono">{{ commandPreview(task.command) }}</span>
                <span class="task-purpose">{{ task.purpose || '未填写目的' }} · {{ relativeTime(task.created_at) }}</span>
              </div>
              <div class="task-right">
                <StatusBadge :status="task.status" kind="task" :pulse="isTaskActive(task.status)" />
                <span class="task-exit mono">{{ task.exit_code === null || task.exit_code === undefined ? '—' : `exit ${task.exit_code}` }}</span>
                <RouterLink
                  :to="`/tasks/${task.id}`"
                  class="btn btn-ghost btn-xs task-detail-link"
                  @click.stop
                >
                  详情
                </RouterLink>
              </div>
            </button>
          </div>
        </div>

        <div class="card output-card">
          <div class="panel-header output-head">
            <div class="output-head-main">
              <h2 class="panel-title"><Clock3 :size="15" /> 任务输出</h2>
              <div v-if="viewTask" class="output-task-meta">
                <StatusBadge :status="viewTask.status" kind="task" :pulse="isTaskActive(viewTask.status)" />
                <span class="mono tiny">{{ shortId(viewTask.id, 12) }}</span>
                <span class="tiny dim">{{ formatDateTime(viewTask.created_at) }}</span>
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

          <div v-if="viewTask?.status === 'unknown'" class="unknown-warning">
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
              <span>退出码：{{ viewTask.exit_code ?? '—' }}</span>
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
.toggle-closed {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: var(--muted);
  cursor: pointer;
  user-select: none;
}
.toggle-closed input {
  accent-color: var(--accent);
  width: 13px;
  height: 13px;
}

.terminal-layout {
  grid-template-columns: minmax(260px, 318px) minmax(0, 1fr);
  align-items: start;
}

.terminal-list-panel {
  position: sticky;
  top: calc(var(--topbar-h) + 16px);
  max-height: calc(100dvh - var(--topbar-h) - 32px);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.terminal-list-head {
  padding: 12px 14px;
}
.list-empty {
  padding: 13px;
}

.terminal-list {
  list-style: none;
  margin: 0;
  padding: 6px;
  overflow-y: auto;
}
.terminal-item {
  width: 100%;
  text-align: left;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px 10px;
  border-radius: 8px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text);
  transition: background 0.13s ease, border-color 0.13s ease;
}
.terminal-item:hover {
  background: rgba(139, 161, 182, 0.05);
}
.terminal-item.selected {
  background: rgba(34, 211, 238, 0.06);
  border-color: rgba(34, 211, 238, 0.22);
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
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.terminal-target {
  font-size: 10.5px;
  color: var(--muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.terminal-meta {
  display: flex;
  gap: 4px;
  font-size: 10px;
  color: var(--faint);
}

.workspace {
  display: flex;
  flex-direction: column;
  gap: 13px;
  min-width: 0;
}
.workspace-empty {
  padding: 40px 0;
}

.workspace-head-card {
  padding-bottom: 4px;
}
.workspace-head {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  padding: 15px 17px 13px;
}
.workspace-title {
  display: flex;
  gap: 11px;
  min-width: 0;
}
.ws-icon {
  width: 34px;
  height: 34px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  border-radius: 9px;
  color: var(--accent);
  background: rgba(34, 211, 238, 0.07);
  border: 1px solid rgba(34, 211, 238, 0.16);
}
.ws-title-row {
  display: flex;
  align-items: center;
  gap: 9px;
  flex-wrap: wrap;
}
.ws-title-row h2 {
  margin: 0;
  font-size: 15.5px;
  font-weight: 650;
}
.ws-sub {
  margin: 4px 0 0;
  font-size: 10.5px;
  color: var(--muted);
}
.workspace-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}
.danger-text {
  color: #fda4af;
}
.danger-text:hover:not(:disabled) {
  color: #ffe4e6;
  background: rgba(251, 113, 133, 0.09);
}

.ws-meta-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 1px;
  background: var(--line);
  border-top: 1px solid var(--line);
  margin-top: 3px;
  border-radius: 0 0 var(--radius) var(--radius);
  overflow: hidden;
}
.ws-meta {
  background: #0c141d;
  padding: 9px 17px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.ws-meta > span {
  font-size: 9.5px;
  color: var(--faint);
  letter-spacing: 0.04em;
}
.ws-meta strong,
.ws-meta a {
  font-size: 11px;
  font-weight: 550;
  color: var(--text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.command-card .panel-header,
.history-card .panel-header,
.output-card .panel-header {
  padding: 13px 16px;
}

.command-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 4px 16px 15px;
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
  min-width: 210px;
}
.command-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  padding-bottom: 1px;
}
.block-hint {
  font-size: 10.5px;
  color: var(--warn);
  max-width: 240px;
  line-height: 1.45;
}
.busy-hint {
  margin: 0;
  font-size: 10.5px;
  color: var(--faint);
}
.last-error {
  display: block;
  margin-top: 4px;
  color: #fda4af;
  font-family: var(--font-mono);
  font-size: 10px;
  overflow-wrap: anywhere;
}

.history-error {
  padding: 10px 14px 0;
}
.history-empty {
  padding: 14px 17px 18px;
  font-size: 11.5px;
  color: var(--faint);
}
.history-empty p {
  margin: 0;
}

.task-list {
  display: flex;
  flex-direction: column;
  padding: 5px;
  max-height: 300px;
  overflow-y: auto;
}
.task-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 9px 10px;
  border-radius: 8px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text);
  text-align: left;
}
.task-row:hover {
  background: rgba(139, 161, 182, 0.045);
}
.task-row.selected {
  background: rgba(34, 211, 238, 0.05);
  border-color: rgba(34, 211, 238, 0.18);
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
  color: var(--text);
}
.task-purpose {
  display: block;
  margin-top: 2px;
  font-size: 9.8px;
  color: var(--faint);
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
  font-size: 9.5px;
  color: var(--faint);
  min-width: 40px;
  text-align: right;
}
.task-detail-link {
  text-decoration: none;
}

.output-card {
  padding-bottom: 14px;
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
.view-task-summary {
  margin: 12px 14px 4px;
  border: 1px solid var(--line);
  border-radius: 9px;
  background: rgba(6, 10, 15, 0.4);
  padding: 10px 12px;
}
.summary-label {
  font-size: 9.5px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--faint);
}
.summary-command {
  margin: 4px 0 0;
  font-family: var(--font-mono);
  font-size: 11.5px;
  line-height: 1.6;
  color: #b9cfe2;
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
  padding-top: 7px;
  border-top: 1px solid var(--line);
  font-size: 10px;
  color: var(--faint);
}
.unknown-warning {
  display: flex;
  gap: 9px;
  align-items: flex-start;
  margin: 12px 14px 0;
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid rgba(251, 191, 36, 0.28);
  background: rgba(251, 191, 36, 0.06);
  color: #fde68a;
  font-size: 11.5px;
  line-height: 1.6;
}
.unknown-warning svg {
  flex-shrink: 0;
  margin-top: 1px;
  color: var(--warn);
}
.output-card :deep(.output-viewer) {
  margin: 12px 14px 0;
}

@media (max-width: 1050px) {
  .terminal-layout {
    grid-template-columns: minmax(0, 1fr);
  }
  .terminal-list-panel {
    position: static;
    max-height: none;
  }
  .terminal-list {
    max-height: 260px;
  }
}

@media (max-width: 760px) {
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
