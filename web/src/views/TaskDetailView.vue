<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  CircleSlash,
  Clock3,
  Copy,
  Info,
  Loader2,
  OctagonX,
  RefreshCw,
  Server,
  SquareTerminal,
  UserRound,
} from 'lucide-vue-next'
import StatusBadge from '../components/StatusBadge.vue'
import ErrorNote from '../components/ErrorNote.vue'
import EmptyState from '../components/EmptyState.vue'
import OutputViewer from '../components/OutputViewer.vue'
import CopyButton from '../components/CopyButton.vue'
import { api } from '../api/endpoints'
import type { Host, Task, Terminal } from '../api/types'
import { ApiError } from '../api/client'
import { confirmAction } from '../lib/dialogs'
import { errorMessage, toast } from '../lib/toast'
import { isTaskActive, taskStatusMeta } from '../lib/status'
import { formatDateTime, formatDuration, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'
import { useFitLadder } from '../lib/fit'

const route = useRoute()

const task = ref<Task | null>(null)
const host = ref<Host | null>(null)
const terminal = ref<Terminal | null>(null)
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const notFound = ref(false)
const interrupting = ref(false)

const taskId = computed(() => (typeof route.params.id === 'string' ? route.params.id : ''))

// 工具条按实测宽度在 L0–L4 间降级（CSS 见下方 [data-level] 规则）
const toolbarEl = ref<HTMLElement | null>(null)
useFitLadder(toolbarEl, { maxLevel: 4 })

const active = computed(() => isTaskActive(task.value?.status))
const statusInfo = computed(() => (task.value ? taskStatusMeta[task.value.status] : null))

const timings = computed(() => [
  { label: '创建', value: task.value?.created_at },
  { label: '开始', value: task.value?.started_at },
  { label: '结束', value: task.value?.finished_at },
])

let eventEpoch = 0
let pendingReload = false
function markEvent(): void {
  eventEpoch += 1
}

async function load(silent = false) {
  if (!taskId.value) return
  if (refreshing.value) {
    pendingReload = true
    return
  }
  refreshing.value = true
  if (!silent) loading.value = true
  loadError.value = ''
  const epochAtStart = eventEpoch
  const requestedId = taskId.value
  try {
    const [taskResult, hostResult] = await Promise.allSettled([
      api.getTask(requestedId),
      api.listHosts(),
    ])
    if (taskId.value !== requestedId) {
      pendingReload = true
      return
    }
    if (taskResult.status === 'fulfilled') {
      const loadedTask = taskResult.value
      task.value = loadedTask
      notFound.value = false
      if (hostResult.status === 'fulfilled') {
        host.value = hostResult.value.find((item) => item.id === loadedTask.host_id) ?? null
      }
      terminal.value = null
      try {
        const loadedTerminal = await api.getTerminal(loadedTask.terminal_id)
        if (taskId.value === requestedId && task.value?.id === loadedTask.id) {
          terminal.value = loadedTerminal
        }
      } catch {
        if (taskId.value === requestedId && task.value?.id === loadedTask.id) {
          terminal.value = null
        }
      }
    } else {
      const reason = taskResult.reason
      if (reason instanceof ApiError && reason.status === 404) {
        notFound.value = true
        task.value = null
        loadError.value = ''
      } else {
        loadError.value = errorMessage(reason)
      }
    }
  } finally {
    loading.value = false
    refreshing.value = false
    if (eventEpoch !== epochAtStart) pendingReload = true
    if (taskId.value !== requestedId) pendingReload = true
    if (pendingReload) {
      pendingReload = false
      void load(true)
    }
  }
}

watch(taskId, (value, previous) => {
  if (!value || value === previous) return
  task.value = null
  host.value = null
  terminal.value = null
  notFound.value = false
  loadError.value = ''
  loading.value = true
  void load()
})

async function interrupt() {
  if (!task.value || interrupting.value) return
  const accepted = await confirmAction({
    title: '中断任务',
    message: '确定中断这个正在执行的任务吗？',
    detail: `命令：${task.value.command.split('\n')[0] ?? task.value.command}。中断后请以最新任务状态与审计记录为准。`,
    confirmText: '中断任务',
    danger: true,
  })
  if (!accepted) return
  interrupting.value = true
  try {
    await api.interruptTask(task.value.id)
    toast.success('已发送中断请求', '任务状态将随后更新。')
    await load(true)
  } catch (err) {
    toast.error('中断任务失败', errorMessage(err))
  } finally {
    interrupting.value = false
  }
}

useStreamEvent<Task>(['task.created', 'task.updated'], (payload) => {
  if (!taskId.value || payload.id !== taskId.value) return
  markEvent()
  task.value = payload
  notFound.value = false
  loadError.value = ''
})
useStreamEvent<Host>(['host.created', 'host.updated'], (payload) => {
  if (!task.value || payload.id !== task.value.host_id) return
  markEvent()
  host.value = payload
})
useStreamEvent<{ id: string }>('host.deleted', (payload) => {
  if (!task.value || payload.id !== task.value.host_id) return
  markEvent()
  host.value = null
})
useStreamEvent<Terminal>(['terminal.created', 'terminal.updated'], (payload) => {
  if (!task.value || payload.id !== task.value.terminal_id) return
  markEvent()
  terminal.value = payload
})
useStreamEvent<{ id: string }>('terminal.deleted', (payload) => {
  if (!terminal.value || payload.id !== terminal.value.id) return
  markEvent()
  terminal.value = { ...terminal.value, status: 'closed' }
})
useResync(() => {
  void load(true)
})

onMounted(async () => {
  await load()
})
</script>

<template>
  <div class="task-detail" :aria-busy="loading || refreshing ? 'true' : undefined">
    <div ref="toolbarEl" class="toolbar detail-toolbar">
      <div class="toolbar-group detail-left">
        <RouterLink to="/tasks" class="btn btn-ghost">
          <ArrowLeft :size="14" /> 返回任务列表
        </RouterLink>
        <template v-if="task">
          <span class="pill solid mono id-pill">{{ shortId(task.id, 14) }}</span>
          <StatusBadge :status="task.status" kind="task" :pulse="active" />
        </template>
      </div>
      <div class="toolbar-group detail-actions">
        <CopyButton v-if="task" :text="task.id" label="复制任务 ID" />
        <button
          type="button"
          class="btn btn-ghost refresh-btn"
          :disabled="refreshing"
          aria-label="刷新"
          title="刷新"
          @click="load(true)"
        >
          <RefreshCw :size="13" :class="{ spin: refreshing }" />
          <span class="btn-label">刷新</span>
        </button>
        <button
          v-if="task && active"
          type="button"
          class="btn btn-danger interrupt-btn"
          :disabled="interrupting"
          aria-label="中断任务"
          title="中断任务"
          @click="interrupt"
        >
          <Loader2 v-if="interrupting" :size="13" class="spin" />
          <OctagonX v-else :size="13" />
          <span class="btn-label">中断任务</span>
        </button>
      </div>
    </div>

    <Transition name="switch" mode="out-in">
      <div v-if="loading" key="skeleton" class="detail-skeleton" role="status" aria-live="polite">
        <span class="sr-only">正在读取任务详情…</span>
        <div class="detail-skeleton-body" aria-hidden="true">
          <div class="card sk-banner">
            <div class="sk-banner-main">
              <span class="skeleton sk-pill"></span>
              <div class="sk-stack sk-grow">
                <span class="skeleton-line sk-w24"></span>
                <span class="skeleton-line sk-w56"></span>
              </div>
            </div>
            <div class="sk-stack sk-banner-exit">
              <span class="skeleton-line sk-w48"></span>
              <span class="skeleton-line sk-w60"></span>
            </div>
          </div>

          <div class="detail-grid">
            <section class="card sk-card sk-command">
              <div class="panel-header">
                <span class="skeleton-line sk-w24"></span>
                <span class="skeleton sk-btn-sm"></span>
              </div>
              <div class="sk-command-body">
                <span class="skeleton sk-block"></span>
                <div class="sk-row">
                  <span class="skeleton-line sk-w16"></span>
                  <span class="skeleton-line sk-w48"></span>
                </div>
              </div>
            </section>

            <section class="card sk-card sk-meta">
              <div class="panel-header">
                <span class="skeleton-line sk-w28"></span>
              </div>
              <div class="sk-meta-list">
                <div v-for="n in 4" :key="n" class="sk-meta-row">
                  <span class="skeleton-line sk-w20"></span>
                  <span class="skeleton-line sk-w40"></span>
                </div>
              </div>
              <div class="sk-timeline">
                <div v-for="n in 3" :key="n" class="sk-stack sk-grow">
                  <span class="skeleton-line sk-w40"></span>
                  <span class="skeleton-line sk-w64"></span>
                </div>
              </div>
            </section>
          </div>

          <section class="card sk-output">
            <div class="panel-header">
              <div class="sk-stack sk-grow">
                <span class="skeleton-line sk-w24"></span>
                <span class="skeleton-line sk-w56"></span>
              </div>
              <span class="skeleton sk-pill"></span>
            </div>
            <div class="sk-output-body">
              <span v-for="n in 6" :key="n" class="skeleton-line sk-out-line"></span>
            </div>
          </section>

          <div class="sk-foot">
            <span class="skeleton-line sk-w24"></span>
            <span class="skeleton-line sk-w56"></span>
          </div>
        </div>
      </div>

      <ErrorNote
        v-else-if="loadError"
        key="error"
        :message="loadError"
        detail="无法获取任务详情。"
        retryable
        @retry="load()"
      />

      <EmptyState
        v-else-if="notFound"
        key="notfound"
        title="任务不存在"
        description="该任务可能已不存在，或者任务 ID 有误。"
      >
        <template #icon><CircleSlash :size="22" /></template>
        <template #action>
          <RouterLink to="/tasks" class="btn btn-primary">返回任务列表</RouterLink>
        </template>
      </EmptyState>

      <div v-else-if="task" key="content" class="detail-content">
      <div class="status-banner card" :class="{ active }">
        <div class="banner-main">
          <StatusBadge :status="task.status" kind="task" :pulse="active" />
          <div class="banner-text">
            <strong>{{ statusInfo?.label }}</strong>
            <span v-if="statusInfo?.description">{{ statusInfo.description }}</span>
            <span v-else>任务已结束，可下载原始输出（单次最多 64 MB）。</span>
          </div>
        </div>
        <div class="banner-exit">
          <span>退出码</span>
          <strong class="mono" :class="{ ok: task.exit_code === 0, bad: typeof task.exit_code === 'number' && task.exit_code !== 0 }">
            {{ task.exit_code === null || task.exit_code === undefined ? '-' : task.exit_code }}
          </strong>
        </div>
      </div>

      <div v-if="task.status === 'unknown'" class="notice warn unknown-note">
        <AlertTriangle :size="16" />
        <div>
          <strong>结果未知。</strong>
          请先核对主机实际状态与审计记录，不要盲目重复执行。
        </div>
      </div>

      <div v-if="task.status === 'awaiting_approval'" class="notice info unknown-note">
        <Info :size="16" />
        <div>
          <strong>审批为扩展预留。</strong>
          当前控制台不提供审批操作。
        </div>
      </div>

      <div v-if="task.error" class="notice danger unknown-note">
        <AlertTriangle :size="16" />
        <div><strong>任务错误：</strong>{{ task.error }}</div>
      </div>

      <div class="detail-grid">
        <section class="card command-panel">
          <div class="panel-header">
            <h2 class="panel-title"><SquareTerminal :size="15" /> 原始命令</h2>
            <CopyButton :text="task.command" label="复制命令" />
          </div>
          <div class="code-block command-code">
            <pre>{{ task.command }}</pre>
          </div>
          <div class="purpose-row">
            <span class="detail-label">目的</span>
            <span>{{ task.purpose || '未填写' }}</span>
          </div>
        </section>

        <section class="card meta-panel">
          <div class="panel-header">
            <h2 class="panel-title"><Info :size="15" /> 任务信息</h2>
          </div>
          <dl class="meta-list">
            <div class="meta-row">
              <dt><Server :size="12" /> 主机</dt>
              <dd>
                <RouterLink to="/hosts">{{ host?.name ?? shortId(task.host_id) }}</RouterLink>
                <span v-if="host" class="mono meta-sub">{{ host.address }}:{{ host.port }}</span>
              </dd>
            </div>
            <div class="meta-row">
              <dt><SquareTerminal :size="12" /> 终端</dt>
              <dd>
                <RouterLink :to="`/terminals?select=${encodeURIComponent(task.terminal_id)}`">
                  {{ terminal?.title || shortId(task.terminal_id) }}
                </RouterLink>
                <span class="mono meta-sub">{{ shortId(task.terminal_id, 12) }}</span>
              </dd>
            </div>
            <div class="meta-row">
              <dt><UserRound :size="12" /> 执行者</dt>
              <dd>
                <span class="mono">{{ task.actor_id }}</span>
                <span class="mono meta-sub">agent: {{ task.agent_id }}</span>
              </dd>
            </div>
            <div class="meta-row">
              <dt><Clock3 :size="12" /> 耗时</dt>
              <dd>
                <span>{{ formatDuration(task.started_at, task.finished_at) }}</span>
                <span v-if="task.started_at" class="meta-sub">开始于 {{ formatDateTime(task.started_at) }}</span>
              </dd>
            </div>
          </dl>
          <div class="timeline">
            <div v-for="item in timings" :key="item.label" class="timeline-item">
              <span class="timeline-dot" />
              <div>
                <span class="timeline-label">{{ item.label }}</span>
                <span class="timeline-value mono">{{ item.value ? formatDateTime(item.value) : '-' }}</span>
              </div>
            </div>
          </div>
        </section>
      </div>

      <section class="card output-panel">
        <div class="panel-header">
          <div>
            <h2 class="panel-title"><Copy :size="15" /> 执行输出</h2>
            <p class="panel-sub">
              界面清洗 ANSI 控制符；下载保留原始字节，单次最多 64 MB。
            </p>
          </div>
          <div class="output-flags">
            <span v-if="active" class="badge accent"><Loader2 :size="10" class="spin" /> 增量同步中</span>
            <span v-else-if="task.status === 'succeeded'" class="badge ok"><CheckCircle2 :size="10" /> 已完成</span>
            <span v-if="task.output_truncated" class="badge warn" title="服务端只保留了最近的部分原始输出">
              服务端输出已截断
            </span>
          </div>
        </div>
        <div class="output-wrap">
          <OutputViewer
            :task-id="task.id"
            :active="active"
            empty-hint="该任务暂无输出。"
          />
        </div>
      </section>

      <footer class="detail-foot">
        <span class="mono">task:{{ task.id }}</span>
        <span>创建于 {{ formatDateTime(task.created_at) }} · 更新 {{ relativeTime(task.finished_at || task.started_at || task.created_at) }}</span>
      </footer>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.task-detail {
  container-type: inline-size;
  min-width: 0;
}

.toolbar {
  min-height: 40px;
}

.detail-toolbar {
  flex-wrap: nowrap;
  min-width: 0;
}

.detail-toolbar .toolbar-group {
  flex-wrap: nowrap;
}

.detail-toolbar .detail-actions {
  margin-left: auto;
}

.status-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 14px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
.status-banner.active {
  border-color: var(--accent-line);
}
.banner-main {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.banner-text {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.banner-text strong {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-1);
}
.banner-text span {
  font-size: 11px;
  color: var(--text-3);
  line-height: 1.5;
}
.banner-exit {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 1px;
}
.banner-exit span {
  font-size: 10px;
  color: var(--text-3);
}
.banner-exit strong {
  font-size: 16px;
  color: var(--text-2);
}
.banner-exit strong.ok {
  color: var(--success);
}
.banner-exit strong.bad {
  color: var(--danger);
}

.unknown-note {
  margin-bottom: 12px;
}

.detail-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) minmax(280px, 0.85fr);
  gap: 12px;
  margin-bottom: 12px;
  align-items: start;
}

.command-panel,
.meta-panel {
  min-width: 0;
}
.command-code {
  margin: 12px 14px 0;
  max-height: 230px;
}
.purpose-row {
  display: flex;
  gap: 10px;
  padding: 10px 14px 14px;
  font-size: 12px;
  color: var(--text-2);
}
.detail-label {
  flex-shrink: 0;
  color: var(--text-3);
  font-size: 10.5px;
  letter-spacing: 0.04em;
}

.meta-list {
  margin: 12px 14px 0;
  padding: 0 10px;
  border: 1px solid var(--line-1);
  border-radius: var(--radius-12);
  background: var(--surface-1);
}
.meta-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 7px 2px;
  border-bottom: 1px solid var(--line-1);
}
.meta-row:last-child {
  border-bottom: none;
}
.meta-row dt {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-shrink: 0;
  font-size: 11px;
  color: var(--text-3);
}
.meta-row dd {
  margin: 0;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 2px;
  min-width: 0;
  text-align: right;
  font-family: var(--font-mono);
  font-size: 11.5px;
  color: var(--text-1);
  overflow-wrap: anywhere;
}
.meta-row dd a {
  color: var(--text-1);
  font-weight: 500;
}
.meta-row dd a:hover {
  color: var(--accent);
}
.meta-sub {
  font-size: 10px;
  color: var(--text-3);
}

.timeline {
  display: flex;
  border-top: 1px solid var(--line-1);
  padding: 10px 14px 12px;
}
.timeline-item {
  flex: 1;
  display: flex;
  gap: 7px;
  position: relative;
  min-width: 0;
}
.timeline-item:not(:last-child)::after {
  content: '';
  position: absolute;
  left: 7px;
  top: 12px;
  width: calc(100% - 10px);
  height: 1px;
  background: var(--line-1);
}
.timeline-dot {
  width: 5px;
  height: 5px;
  margin-top: 5px;
  border-radius: var(--radius-pill);
  background: var(--line-3);
  position: relative;
  z-index: 1;
  flex-shrink: 0;
}
.timeline-item div {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.timeline-label {
  font-size: 10px;
  color: var(--text-3);
}
.timeline-value {
  font-size: 10px;
  color: var(--text-2);
  white-space: nowrap;
}

.output-panel {
  padding-bottom: 12px;
}
.output-wrap {
  padding: 12px 14px 0;
}
.output-flags {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.detail-foot {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 12px 2px 0;
  font-size: 10px;
  color: var(--text-3);
  overflow-wrap: anywhere;
}

/* ---------- 骨架屏 ---------- */

.detail-content {
  min-width: 0;
}
.detail-skeleton-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.detail-skeleton-body .detail-grid {
  margin-bottom: 0;
}
.sk-card {
  min-width: 0;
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
  gap: 12px;
}
.sk-pill {
  width: 64px;
  height: 22px;
  flex: none;
  border-radius: var(--radius-pill);
}
.sk-btn-sm {
  width: 72px;
  height: 26px;
  flex: none;
  border-radius: var(--radius-pill);
}
.sk-block {
  width: 100%;
  height: 120px;
  border-radius: var(--radius-12);
}
.sk-w16 {
  width: 16%;
}
.sk-w20 {
  width: 20%;
}
.sk-w24 {
  width: 24%;
}
.sk-w28 {
  width: 28%;
}
.sk-w40 {
  width: 40%;
}
.sk-w48 {
  width: 48%;
}
.sk-w56 {
  width: 56%;
}
.sk-w60 {
  width: 60%;
}
.sk-w64 {
  width: 64%;
}

.sk-banner {
  height: 72px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 14px;
  overflow: hidden;
}
.sk-banner-main {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 12px;
}
.sk-banner-exit {
  flex: none;
  align-items: flex-end;
  width: 90px;
}

.sk-command {
  min-height: 220px;
}
.sk-command-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px 14px 14px;
}
.sk-meta {
  min-height: 280px;
}
.sk-meta-list {
  display: flex;
  flex-direction: column;
  margin: 12px 14px 0;
  padding: 4px 10px;
  border: 1px solid var(--line-1);
  border-radius: var(--radius-12);
  background: var(--surface-1);
}
.sk-meta-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 9px 2px;
  border-bottom: 1px solid var(--line-1);
}
.sk-meta-row:last-child {
  border-bottom: none;
}
.sk-timeline {
  display: flex;
  gap: 12px;
  margin-top: 12px;
  padding: 10px 14px 12px;
  border-top: 1px solid var(--line-1);
}

.sk-output {
  padding-bottom: 12px;
}
.sk-output-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 180px;
  margin: 12px 14px 0;
  padding: 12px 14px;
  border: 1px solid var(--line-1);
  border-radius: var(--radius-16);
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

.sk-foot {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 0 2px;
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

/* ---------- 响应式阶梯（L0 完整 → L4 最紧凑） ---------- */

.detail-toolbar[data-level='1'],
.detail-toolbar[data-level='2'],
.detail-toolbar[data-level='3'],
.detail-toolbar[data-level='4'] {
  gap: 4px 6px;
}
.detail-toolbar[data-level='1'] .toolbar-group,
.detail-toolbar[data-level='2'] .toolbar-group,
.detail-toolbar[data-level='3'] .toolbar-group,
.detail-toolbar[data-level='4'] .toolbar-group {
  gap: 4px;
}
.detail-toolbar[data-level='2'] .btn-label,
.detail-toolbar[data-level='3'] .btn-label,
.detail-toolbar[data-level='4'] .btn-label {
  display: none;
}
.detail-toolbar[data-level='2'] .refresh-btn,
.detail-toolbar[data-level='3'] .refresh-btn,
.detail-toolbar[data-level='4'] .refresh-btn,
.detail-toolbar[data-level='2'] .interrupt-btn,
.detail-toolbar[data-level='3'] .interrupt-btn,
.detail-toolbar[data-level='4'] .interrupt-btn {
  width: 30px;
  padding: 0;
  gap: 0;
}
.detail-toolbar[data-level='2'] :deep(.copy-btn),
.detail-toolbar[data-level='3'] :deep(.copy-btn),
.detail-toolbar[data-level='4'] :deep(.copy-btn) {
  width: 30px;
  height: 30px;
  padding: 0;
  gap: 0;
}
.detail-toolbar[data-level='2'] :deep(.copy-btn span),
.detail-toolbar[data-level='3'] :deep(.copy-btn span),
.detail-toolbar[data-level='4'] :deep(.copy-btn span) {
  display: none;
}
.detail-toolbar[data-level='3'] .id-pill,
.detail-toolbar[data-level='4'] .id-pill {
  display: none;
}
.detail-toolbar[data-level='4'] {
  flex-wrap: wrap;
  row-gap: 6px;
}
.detail-toolbar[data-level='4'] .toolbar-group {
  flex-wrap: wrap;
}
.detail-toolbar[data-level='4'] .detail-actions {
  margin-left: auto;
}

/* ---------- 数据区块：容器查询 ---------- */

@container (max-width: 900px) {
  .detail-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .timeline {
    flex-direction: column;
    gap: 8px;
  }
  .timeline-item:not(:last-child)::after {
    display: none;
  }
}

@container (max-width: 600px) {
  .meta-row {
    flex-direction: column;
    gap: 3px;
  }
  .meta-row dd {
    align-items: flex-start;
    text-align: left;
  }
  .timeline-value {
    white-space: normal;
  }
}
</style>
