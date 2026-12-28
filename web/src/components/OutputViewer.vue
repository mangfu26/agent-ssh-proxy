<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { ArrowDownToLine, Download, Loader2, RefreshCw, ScrollText, Terminal } from 'lucide-vue-next'
import { api } from '../api/endpoints'
import type { TaskOutputPayload } from '../api/events'
import type { Task } from '../api/types'
import { decodeChunk, sanitizeForDisplay } from '../lib/ansi'
import { errorMessage, toast } from '../lib/toast'
import { shortId } from '../lib/format'
import { isTaskActive } from '../lib/status'
import { useResync, useStreamEvent } from '../lib/realtime'

const props = withDefaults(
  defineProps<{
    taskId: string | null
    active: boolean
    emptyHint?: string
    fill?: boolean
  }>(),
  { fill: false },
)

const MAX_DISPLAY = 600_000
const CHUNK = 65_536
const RELOAD_PAGES = 48
const ACTIVE_PAGES = 8
const IDLE_PAGES = 64
const DOWNLOAD_MAX = 64 * 1024 * 1024

const rawText = ref('')
const hasMore = ref(false)
const loaded = ref(false)
const loading = ref(false)
const error = ref('')
const windowed = ref(false)
const autoScroll = ref(true)
const downloading = ref(false)
const scrollEl = ref<HTMLElement | null>(null)

// Every reload (task switch / manual refresh) bumps `generation`. Any response
// that belongs to an older generation is discarded before it can touch state,
// and its byte cursor is never written, so two tasks can never be mixed.
let generation = 0
let cursor = 0
// The newest generation allowed to issue requests. Drains for a superseded
// generation finish in the background and are ignored.
let runningGen = 0
// A same-generation drain was requested while one was still in flight (for
// example `active` flipped to false); run one more pass afterwards so the
// final bytes written at task completion are never missed.
let queued = false
let queuedPages = 0
// Self-chained continuation when a bounded drain spent its page budget while
// the server still reports more bytes. This is a work queue, not periodic
// polling: it stops as soon as has_more is false or no progress is made.
let continueTimer: ReturnType<typeof setTimeout> | undefined
let disposed = false

const utf8Encoder = new TextEncoder()
const utf8Decoder = new TextDecoder()

// Slice `text` after `bytesToSkip` UTF-8 bytes. Offsets from both REST and
// task.output events are byte positions, so overlapping chunks are reconciled
// by bytes rather than JS string indices.
function sliceUtf8Suffix(text: string, bytesToSkip: number): string {
  if (bytesToSkip <= 0) return text
  const encoded = utf8Encoder.encode(text)
  if (bytesToSkip >= encoded.length) return ''
  return utf8Decoder.decode(encoded.subarray(bytesToSkip))
}

function clearContinuation(): void {
  if (continueTimer !== undefined) {
    clearTimeout(continueTimer)
    continueTimer = undefined
  }
}

const displayText = computed(() => sanitizeForDisplay(rawText.value))
const approxSize = computed(() => {
  const n = rawText.value.length
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1024 * 1024)).toFixed(1)} MB`
})
const isPending = computed(() => loading.value && !loaded.value)

function trimBuffer() {
  if (rawText.value.length > MAX_DISPLAY) {
    rawText.value = rawText.value.slice(rawText.value.length - MAX_DISPLAY)
    windowed.value = true
  }
}

async function drainPages(gen: number, taskId: string, maxPages: number): Promise<boolean> {
  let progressed = false
  for (let page = 0; page < maxPages; page += 1) {
    if (gen !== generation) return progressed
    const startCursor = cursor
    const chunk = await api.taskOutput(taskId, startCursor, CHUNK)
    if (gen !== generation) return progressed
    const raw = decodeChunk(chunk.data)
    const next = typeof chunk.next_offset === 'number' ? chunk.next_offset : startCursor + raw.length
    let text = raw
    if (cursor > startCursor) {
      // task.output events advanced the cursor while this REST page was in
      // flight. Drop the already-delivered prefix (or the whole page) instead
      // of appending overlapping bytes a second time.
      text = next <= cursor ? '' : sliceUtf8Suffix(raw, cursor - startCursor)
    }
    if (text) {
      rawText.value += text
      trimBuffer()
    }
    if (next > cursor) cursor = next
    hasMore.value = Boolean(chunk.has_more)
    loaded.value = true
    error.value = ''
    const advanced = next > startCursor || raw.length > 0
    if (!advanced) return progressed
    progressed = true
    if (!chunk.has_more) return progressed
  }
  // Page budget spent while the server still reports more data. The caller
  // schedules a continuation pass from the same cursor.
  return progressed
}

function scheduleContinuation(gen: number): void {
  if (disposed || gen !== generation) return
  if (continueTimer !== undefined) return
  continueTimer = setTimeout(() => {
    continueTimer = undefined
    if (disposed || gen !== generation) return
    if (!props.taskId || !hasMore.value) return
    void drain(gen, props.active ? ACTIVE_PAGES : IDLE_PAGES)
  }, 0)
}

/**
 * Start (or queue) a bounded drain for `gen`. A drain for a newer generation is
 * allowed to run immediately; only same-generation overlap is serialized, so a
 * stale request can never block a freshly selected task from loading.
 */
function drain(gen: number, maxPages: number): Promise<void> {
  if (gen !== generation || !props.taskId) return Promise.resolve()
  if (runningGen === gen) {
    queued = true
    queuedPages = Math.max(queuedPages, maxPages)
    return Promise.resolve()
  }
  const taskId = props.taskId
  return (async () => {
    runningGen = gen
    let progressed = false
    try {
      progressed = await drainPages(gen, taskId, maxPages)
    } catch (err) {
      if (gen === generation) {
        const message = errorMessage(err)
        if (!/令牌|未连接服务/.test(message)) error.value = message
      }
    } finally {
      if (runningGen === gen) runningGen = 0
      if (gen === generation) {
        loading.value = false
        if (queued) {
          queued = false
          const pages = queuedPages
          queuedPages = 0
          void drain(gen, pages)
        } else if (progressed && hasMore.value) {
          scheduleContinuation(gen)
        }
      }
    }
  })()
}

async function reload() {
  clearContinuation()
  generation += 1
  const gen = generation
  runningGen = 0
  queued = false
  queuedPages = 0
  cursor = 0
  rawText.value = ''
  hasMore.value = false
  loaded.value = false
  windowed.value = false
  error.value = ''
  if (!props.taskId) {
    loading.value = false
    return
  }
  loading.value = true
  await drain(gen, RELOAD_PAGES)
  if (gen === generation && autoScroll.value) scrollToBottom()
}

function scrollToBottom() {
  nextTick(() => {
    const el = scrollEl.value
    if (el) el.scrollTop = el.scrollHeight
  })
}

function onScroll() {
  const el = scrollEl.value
  if (!el) return
  const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 48
  if (!nearBottom && autoScroll.value) autoScroll.value = false
}

function toggleAutoScroll() {
  autoScroll.value = !autoScroll.value
  if (autoScroll.value) scrollToBottom()
}

watch(
  () => props.taskId,
  () => {
    void reload()
  },
  { immediate: true },
)

watch(
  () => props.active,
  (value, old) => {
    if (!props.taskId) return
    if (value) {
      void drain(generation, ACTIVE_PAGES)
      if (autoScroll.value) scrollToBottom()
    } else if (old) {
      // Final catch-up. If a request is already in flight, drain() queues one
      // more pass for the same generation instead of dropping this call.
      void drain(generation, IDLE_PAGES)
    }
  },
)

watch(displayText, () => {
  if (autoScroll.value) scrollToBottom()
})

function requestDrain(pages?: number): void {
  if (!props.taskId) return
  void drain(generation, pages ?? (props.active ? ACTIVE_PAGES : IDLE_PAGES))
}

function applyOutputEvent(payload: TaskOutputPayload): void {
  if (!props.taskId || !payload || payload.task_id !== props.taskId) return
  if (
    typeof payload.offset !== 'number' ||
    typeof payload.next_offset !== 'number' ||
    payload.next_offset < payload.offset
  ) {
    return
  }
  const data = typeof payload.data === 'string' ? payload.data : ''
  if (payload.offset > cursor) {
    // Gap: some bytes were missed (or the local cursor lagged). Re-read from
    // the local byte cursor through REST; the gap event's bytes are on disk.
    requestDrain()
    return
  }
  if (payload.offset === cursor) {
    if (data) {
      rawText.value += data
      trimBuffer()
    }
    cursor = Math.max(cursor, payload.next_offset)
    loaded.value = true
    loading.value = false
    error.value = ''
    if (hasMore.value && runningGen !== generation) scheduleContinuation(generation)
    return
  }
  if (payload.next_offset <= cursor) return
  // Event starts before the local cursor but extends past it: append only the
  // suffix beyond the bytes already shown.
  const suffix = sliceUtf8Suffix(data, cursor - payload.offset)
  if (suffix) {
    rawText.value += suffix
    trimBuffer()
  }
  cursor = payload.next_offset
  loaded.value = true
  loading.value = false
  error.value = ''
  if (hasMore.value && runningGen !== generation) scheduleContinuation(generation)
}

useStreamEvent<TaskOutputPayload>('task.output', (payload) => {
  applyOutputEvent(payload)
})

useStreamEvent<Task>(['task.created', 'task.updated'], (payload) => {
  if (!props.taskId || payload.id !== props.taskId) return
  if (!isTaskActive(payload.status)) {
    // Terminal task state: guarantee a final REST drain from the local cursor
    // so bytes emitted without a matching event (or during resync) are read.
    requestDrain(IDLE_PAGES)
  }
})

useResync(() => {
  if (props.taskId) requestDrain()
})

onBeforeUnmount(() => {
  disposed = true
  clearContinuation()
  generation += 1
})

async function download() {
  // Lock the task at the moment the download starts: switching the viewed task
  // mid-download must not blend another task's output into the file.
  const taskId = props.taskId
  if (!taskId || downloading.value) return
  downloading.value = true
  try {
    const parts: string[] = []
    let readBytes = 0
    let cut = false
    for (let page = 0; page < 512; page += 1) {
      // next_offset is a byte offset into the on-disk file, so the cap below is
      // a byte limit, not a JS character count.
      const remaining = DOWNLOAD_MAX - readBytes
      if (remaining <= 0) {
        cut = true
        break
      }
      const chunk = await api.taskOutput(taskId, readBytes, Math.min(262_144, remaining))
      const text = decodeChunk(chunk.data)
      if (text) parts.push(text)
      const next = typeof chunk.next_offset === 'number' ? chunk.next_offset : readBytes + text.length
      const advanced = next > readBytes || text.length > 0
      readBytes = next
      if (!chunk.has_more) break
      if (!advanced) break
    }
    if (readBytes === 0) {
      toast.info('暂无输出可下载', '该任务还没有产生输出。')
      return
    }
    const blob = new Blob(parts, { type: 'text/plain;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `task-${shortId(taskId, 12)}.log`
    document.body.appendChild(link)
    link.click()
    link.remove()
    window.setTimeout(() => URL.revokeObjectURL(url), 4000)
    if (cut) toast.warning('下载达到 64 MB 上限', '只包含从输出开头起的前 64 MB，超出部分未下载。')
    else toast.success('原始输出已下载', `下载内容未经 ANSI 清洗，共 ${(readBytes / 1024).toFixed(0)} KB。`)
  } catch (err) {
    toast.error('下载输出失败', errorMessage(err))
  } finally {
    downloading.value = false
  }
}
</script>

<template>
  <section class="output-viewer" :class="{ 'is-fill': fill }">
    <header class="output-toolbar">
      <div class="output-title">
        <Terminal :size="15" />
        <span>只读输出</span>
        <span class="output-size mono">{{ approxSize }}</span>
      </div>
      <div class="output-tools">
        <button
          type="button"
          class="tool-chip"
          :class="{ active: autoScroll }"
          :aria-pressed="autoScroll"
          :title="autoScroll ? '自动滚动已开启' : '自动滚动已关闭'"
          @click="toggleAutoScroll"
        >
          <ArrowDownToLine :size="13" />
          自动滚动
        </button>
        <button type="button" class="tool-chip" :disabled="isPending" title="重新拉取输出" @click="reload">
          <RefreshCw :size="13" :class="{ spin: isPending }" />
          刷新
        </button>
        <button type="button" class="tool-chip" :disabled="downloading || !taskId" @click="download">
          <Loader2 v-if="downloading" :size="13" class="spin" />
          <Download v-else :size="13" />
          下载原始输出
        </button>
      </div>
    </header>

    <div
      class="output-body"
      ref="scrollEl"
      :aria-busy="isPending ? 'true' : undefined"
      @scroll.passive="onScroll"
    >
      <Transition name="switch">
        <div v-if="isPending" key="pending" class="output-skeleton" aria-hidden="true">
          <span v-for="n in 7" :key="n" class="skeleton-line"></span>
        </div>
        <div v-else-if="!taskId" key="no-task" class="output-empty">
          <ScrollText :size="20" />
          <p>{{ emptyHint ?? '选择任务后在此查看执行输出。' }}</p>
        </div>
        <div v-else-if="error" key="error" class="output-error">
          <p>{{ error }}</p>
          <button type="button" class="btn btn-sm btn-ghost" @click="reload">重试</button>
        </div>
        <pre v-else-if="displayText" key="output" class="output-pre">{{ displayText }}</pre>
        <div v-else key="empty" class="output-empty">
          <ScrollText :size="20" />
          <p>暂无输出。任务执行后将在此增量显示，输出不会被 ANSI 控制符干扰。</p>
          <span v-if="active" class="output-waiting"><Loader2 :size="12" class="spin" /> 等待输出…</span>
        </div>
      </Transition>
      <span v-if="isPending" class="sr-only" role="status">正在读取输出…</span>
    </div>

    <footer class="output-foot">
      <span v-if="windowed && hasMore">
        输出较长，界面仅保留最近 600K 字符，正在继续读取剩余输出…
      </span>
      <span v-else-if="windowed">
        输出较长，界面仅保留最近 600K 字符；可下载原始输出（最多 64 MB）。
      </span>
      <span v-else-if="hasMore">{{ active ? '正在增量接收输出…' : '还有更多输出，正在加载…' }}</span>
      <span v-else-if="loaded">输出已同步到底。</span>
      <span v-else>输出为只读视图，不支持人类交互式终端接管。</span>
    </footer>
  </section>
</template>

<style scoped>
.output-viewer {
  display: flex;
  flex-direction: column;
  min-height: 260px;
  border: 1px solid var(--line-1);
  border-radius: var(--radius-16);
  background: var(--surface-1);
  overflow: hidden;
}

.output-viewer.is-fill {
  min-height: 0;
  height: 100%;
}
.output-viewer.is-fill .output-body {
  max-height: none;
  min-height: 0;
}

.output-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px 10px;
  flex-wrap: wrap;
  padding: 8px 10px;
  background: var(--surface-2);
  border-bottom: 1px solid var(--line-1);
}

.output-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-2);
}
.output-title svg {
  flex: none;
  color: var(--accent);
}
.output-size {
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--text-3);
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--line-1);
  background: var(--surface-1);
}

.output-tools {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.output-body {
  flex: 1;
  min-height: 180px;
  max-height: 460px;
  overflow: auto;
  padding: 12px 14px;
  background: var(--bg);
}

.output-pre {
  margin: 0;
  font-family: var(--font-mono);
  font-size: 11.5px;
  line-height: 1.7;
  color: var(--text-1);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  tab-size: 4;
}

.output-skeleton {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 156px;
}
.output-skeleton .skeleton-line {
  height: 14px;
  flex: none;
}
.output-skeleton .skeleton-line:nth-child(7n + 1) {
  width: 92%;
}
.output-skeleton .skeleton-line:nth-child(7n + 2) {
  width: 64%;
}
.output-skeleton .skeleton-line:nth-child(7n + 3) {
  width: 86%;
}
.output-skeleton .skeleton-line:nth-child(7n + 4) {
  width: 60%;
}
.output-skeleton .skeleton-line:nth-child(7n + 5) {
  width: 78%;
}
.output-skeleton .skeleton-line:nth-child(7n + 6) {
  width: 68%;
}
.output-skeleton .skeleton-line:nth-child(7n + 7) {
  width: 60%;
}

/* 骨架 → 输出内容：整体淡入 + 上移 4px（不逐行 stagger） */
.switch-enter-active {
  transition:
    opacity var(--dur-2) var(--ease),
    transform var(--dur-2) var(--ease);
}
.switch-leave-active {
  display: none;
}
.switch-enter-from {
  opacity: 0;
  transform: translateY(4px);
}

.output-empty,
.output-error {
  min-height: 160px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  text-align: center;
  color: var(--text-3);
  font-size: 12px;
  line-height: 1.6;
}
.output-empty svg {
  color: var(--text-3);
}
.output-empty p,
.output-error p {
  margin: 0;
  max-width: 46ch;
}
.output-waiting {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--accent);
  font-size: 11px;
}
.output-error {
  color: var(--danger);
}
.output-error p {
  color: var(--danger);
  overflow-wrap: anywhere;
}

.output-foot {
  padding: 7px 12px;
  border-top: 1px solid var(--line-1);
  background: var(--surface-2);
  font-size: 10.5px;
  color: var(--text-3);
  line-height: 1.5;
}
</style>
