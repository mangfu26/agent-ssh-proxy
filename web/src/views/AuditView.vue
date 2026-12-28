<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import {
  AlertTriangle,
  ArrowUpRight,
  FilterX,
  History,
  Loader2,
  RefreshCw,
  ScrollText,
  Search,
  ShieldCheck,
} from 'lucide-vue-next'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import ColumnFilter from '../components/ColumnFilter.vue'
import AppSelect from '../components/AppSelect.vue'
import { api } from '../api/endpoints'
import type { AuditEntry, Host } from '../api/types'
import { errorMessage, toast } from '../lib/toast'
import { auditTypeLabel } from '../lib/status'
import { formatDateTime, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'
import { useFitLadder } from '../lib/fit'

const entries = ref<AuditEntry[]>([])
const hosts = ref<Host[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const hostFilter = ref('')
const limit = ref(100)
const pageSizeOptions = [
  { value: 50, label: '每页 50 条' },
  { value: 100, label: '每页 100 条' },
  { value: 200, label: '每页 200 条' },
]
const limitModel = computed<string | number>({
  get: () => limit.value,
  set: (value) => {
    limit.value = Number(value)
  },
})
const search = ref('')
const auditHasMore = ref(false)
const loadingMore = ref(false)

const MAX_AUDIT_ROWS = 1000
let auditCursor: number | null = null

// 工具条按实测宽度在 L0–L4 间降级（不换行），各级样式见下方 [data-level] 规则
const barEl = ref<HTMLElement | null>(null)
useFitLadder(barEl, { maxLevel: 4 })

const hostMap = computed(() => new Map(hosts.value.map((host) => [host.id, host])))

const hostFilterOptions = computed(() =>
  hosts.value.map((host) => ({ value: host.id, label: `${host.name} · ${host.address}` })),
)

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return entries.value
  return entries.value.filter(
    (entry) =>
      entry.message.toLowerCase().includes(q) ||
      entry.actor_id.toLowerCase().includes(q) ||
      entry.type.toLowerCase().includes(q) ||
      auditTypeLabel(entry.type).toLowerCase().includes(q),
  )
})

function hostName(id?: string | null): string {
  if (!id) return '-'
  return hostMap.value.get(id)?.name ?? shortId(id)
}

function typeTone(type: string): string {
  if (/fail|error|denied|truncated|rejected|interrupted/.test(type)) return 'danger'
  if (/awaiting_approval|unknown/.test(type)) return 'warn'
  if (/succeeded|trusted|tested/.test(type)) return 'ok'
  return 'muted'
}

function byCreatedAsc<T extends { id: string; created_at: string }>(a: T, b: T): number {
  const diff = new Date(a.created_at).getTime() - new Date(b.created_at).getTime()
  if (diff !== 0) return diff
  return a.id.localeCompare(b.id)
}

function upsertHost(host: Host): void {
  const next = hosts.value.filter((item) => item.id !== host.id)
  next.push(host)
  hosts.value = next.sort(byCreatedAsc)
}

function applyAuditEntry(entry: AuditEntry): void {
  if (!entry || typeof entry.id !== 'number') return
  if (hostFilter.value && entry.host_id !== hostFilter.value) return
  if (entries.value.some((item) => item.id === entry.id)) return
  const merged = [entry, ...entries.value].sort((a, b) => b.id - a.id)
  if (merged.length > MAX_AUDIT_ROWS) {
    const kept = merged.slice(0, MAX_AUDIT_ROWS)
    auditCursor = kept[kept.length - 1]?.id ?? auditCursor
    auditHasMore.value = true
    entries.value = kept
    return
  }
  entries.value = merged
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
  try {
    const [audit, hostList] = await Promise.all([
      api.listAudit(limit.value, hostFilter.value || undefined),
      api.listHosts().catch(() => hosts.value),
    ])
    const sorted = [...audit].sort((a, b) => b.id - a.id)
    entries.value = sorted
    auditCursor = sorted.length > 0 ? (sorted[sorted.length - 1]?.id ?? null) : null
    auditHasMore.value = audit.length === limit.value
    hosts.value = [...hostList].sort(byCreatedAsc)
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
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
}

async function loadMoreAudit(): Promise<void> {
  if (loadingMore.value || refreshing.value || !auditHasMore.value) return
  const cursor = auditCursor
  if (cursor === null) {
    auditHasMore.value = false
    return
  }
  const seq = ++loadMoreSeq
  const epochAtStart = pageEpoch
  loadingMore.value = true
  try {
    const page = await api.listAudit(limit.value, hostFilter.value || undefined, cursor)
    if (seq !== loadMoreSeq || epochAtStart !== pageEpoch) return
    const sortedPage = [...page].sort((a, b) => b.id - a.id)
    if (sortedPage.length > 0) {
      auditCursor = sortedPage[sortedPage.length - 1]?.id ?? cursor
    }
    const merged = new Map(entries.value.map((entry) => [entry.id, entry]))
    for (const entry of page) {
      if (!merged.has(entry.id)) merged.set(entry.id, entry)
    }
    entries.value = [...merged.values()].sort((a, b) => b.id - a.id)
    auditHasMore.value = page.length === limit.value
  } catch (err) {
    if (seq === loadMoreSeq && epochAtStart === pageEpoch) {
      toast.error('加载更早审计失败', errorMessage(err))
    }
  } finally {
    if (seq === loadMoreSeq) loadingMore.value = false
  }
}

useStreamEvent<AuditEntry>('audit.created', (entry) => {
  markEvent()
  applyAuditEntry(entry)
})
useStreamEvent<Host>(['host.created', 'host.updated'], (host) => {
  markEvent()
  upsertHost(host)
})
useStreamEvent<{ id: string }>('host.deleted', (payload) => {
  markEvent()
  hosts.value = hosts.value.filter((host) => host.id !== payload.id)
})
useResync(() => {
  void load(true)
})

function clearFilters() {
  hostFilter.value = ''
  search.value = ''
  limit.value = 100
}

watch([hostFilter, limit], () => {
  void load()
})

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="audit-view">
    <div class="audit-page">
      <div ref="barEl" class="filter-bar audit-bar">
        <div class="bar-search">
          <Search :size="13" class="bar-search-icon" aria-hidden="true" />
          <input
            v-model="search"
            class="input bar-search-input"
            placeholder="消息、操作者或类型…"
            aria-label="搜索审计"
          />
        </div>
        <button
          v-if="hostFilter || search || limit !== 100"
          type="button"
          class="btn btn-ghost btn-sm bar-reset"
          @click="clearFilters"
        >
          <FilterX :size="13" aria-hidden="true" /> 清除
        </button>
        <div class="toolbar-group audit-bar-right">
          <span class="pill muted audit-readonly"><ShieldCheck :size="12" aria-hidden="true" /> 只读</span>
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
        </div>
      </div>

      <div class="sr-only" role="status" aria-live="polite">
        {{ loading ? '正在读取审计记录…' : refreshing ? '正在刷新审计记录…' : '' }}
      </div>

      <ErrorNote
        v-if="loadError"
        :message="loadError"
        detail="无法获取审计记录。"
        retryable
        @retry="load()"
      />

      <div
        v-else
        class="card audit-panel"
        :class="{ 'is-empty': !loading && filtered.length === 0 }"
        :aria-busy="loading || refreshing"
      >
        <div class="table-wrap">
          <table class="data-table audit-table">
            <thead>
              <tr>
                <th class="c-time">时间</th>
                <th class="c-type">类型</th>
                <th class="c-msg">消息</th>
                <th class="c-host">
                  <ColumnFilter
                    v-model="hostFilter"
                    :options="hostFilterOptions"
                    label="主机"
                    ariaLabel="按主机筛选"
                    allLabel="全部主机"
                  />
                </th>
                <th class="c-links">关联</th>
                <th class="c-actor">操作者</th>
              </tr>
            </thead>
            <Transition name="switch" mode="out-in">
              <tbody v-if="loading" key="loading" aria-hidden="true">
                <tr v-for="n in 8" :key="`sk-${n}`" class="skeleton-row">
                  <td>
                    <div class="skeleton-line sk-line w-80" />
                    <div class="skeleton-line sk-line sk-sub w-50" />
                  </td>
                  <td><div class="skeleton-line sk-line sk-pill" /></td>
                  <td><div class="skeleton-line sk-line w-85" /></td>
                  <td><div class="skeleton-line sk-line w-70" /></td>
                  <td><div class="skeleton-line sk-line w-60" /></td>
                  <td><div class="skeleton-line sk-line w-70" /></td>
                </tr>
              </tbody>
              <tbody v-else-if="filtered.length" key="rows">
                <tr v-for="entry in filtered" :key="entry.id">
                  <td class="audit-time">
                    <span class="time-abs mono">{{ formatDateTime(entry.created_at) }}</span>
                    <span class="tiny dim">{{ relativeTime(entry.created_at) }}</span>
                  </td>
                  <td>
                    <span class="pill" :class="typeTone(entry.type)" :title="entry.type">
                      {{ auditTypeLabel(entry.type) }}
                    </span>
                  </td>
                  <td class="audit-message">{{ entry.message }}</td>
                  <td class="audit-host">
                    <RouterLink v-if="entry.host_id" to="/hosts">{{ hostName(entry.host_id) }}</RouterLink>
                    <span v-else class="dim">-</span>
                  </td>
                  <td class="audit-links">
                    <RouterLink
                      v-if="entry.task_id"
                      :to="`/tasks/${entry.task_id}`"
                      class="rel-link mono"
                      title="查看任务"
                    >
                      任务 {{ shortId(entry.task_id, 6) }} <ArrowUpRight :size="9" aria-hidden="true" />
                    </RouterLink>
                    <RouterLink
                      v-if="entry.terminal_id"
                      :to="`/terminals?select=${encodeURIComponent(entry.terminal_id)}`"
                      class="rel-link mono"
                      title="查看终端"
                    >
                      终端 {{ shortId(entry.terminal_id, 6) }} <ArrowUpRight :size="9" aria-hidden="true" />
                    </RouterLink>
                    <span v-if="!entry.task_id && !entry.terminal_id" class="dim">-</span>
                  </td>
                  <td class="audit-actor mono">{{ entry.actor_id || '-' }}</td>
                </tr>
              </tbody>
              <tbody v-else key="empty"></tbody>
            </Transition>
          </table>
        </div>

        <div v-if="!loading && filtered.length === 0" class="table-empty">
          <EmptyState
            v-if="entries.length === 0 && !hostFilter"
            compact
            title="暂无审计记录"
            description="主机、凭据、终端与任务操作都会写入审计。完成首次配置后，记录会显示在这里。"
          >
            <template #icon><ScrollText :size="22" /></template>
            <template #action>
              <RouterLink to="/hosts" class="btn btn-sm">配置主机</RouterLink>
            </template>
          </EmptyState>
          <EmptyState
            v-else
            compact
            title="没有匹配的审计记录"
            description="尝试更换主机筛选或搜索关键词。"
          >
            <template #icon><Search :size="22" /></template>
            <template #action>
              <button type="button" class="btn btn-ghost btn-sm" @click="clearFilters">清除筛选</button>
            </template>
          </EmptyState>
        </div>

        <div class="table-foot">
          <div class="table-foot-info">
            <span>显示 {{ filtered.length }} 条 · 已加载 {{ entries.length }} 条</span>
            <span v-if="entries.some((entry) => entry.type === 'awaiting_approval')" class="foot-hint">
              <AlertTriangle :size="10" aria-hidden="true" /> 审批记录为扩展预留
            </span>
          </div>
          <div class="table-foot-actions">
            <AppSelect
              v-model="limitModel"
              variant="compact"
              :options="pageSizeOptions"
              aria-label="每页条数"
            />
            <button
              v-if="auditHasMore"
              type="button"
              class="btn btn-ghost btn-xs"
              :disabled="loadingMore || refreshing"
              @click="loadMoreAudit"
            >
              <Loader2 v-if="loadingMore" :size="11" class="spin" aria-hidden="true" />
              <History v-else :size="11" aria-hidden="true" />
              {{ loadingMore ? '加载中…' : '加载更早审计' }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.audit-view {
  flex: 1;
  min-height: 0;
  height: 100%;
  min-width: 0;
  display: flex;
  container-type: inline-size;
}

.audit-page {
  flex: 1;
  width: 100%;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

/* ---------- 工具条：实测宽度阶梯（L0 完整 → L4 换行） ---------- */

.audit-bar {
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

.audit-bar .bar-search-input {
  width: 100%;
  padding-left: 28px;
}

.bar-reset {
  flex: none;
}

.audit-bar-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: none;
  flex-wrap: nowrap;
  margin-left: auto;
}

.audit-readonly {
  gap: 5px;
  white-space: nowrap;
}

/* L1：收紧内边距与间距，搜索框收窄到 200px */
.audit-bar[data-level="1"],
.audit-bar[data-level="2"],
.audit-bar[data-level="3"],
.audit-bar[data-level="4"] {
  padding: 6px 8px;
  gap: 6px;
}

.audit-bar[data-level="1"] .bar-search {
  width: 200px;
}

/* L2：搜索框收窄到 170px，刷新按钮收为圆形图标（保留 aria-label/title） */
.audit-bar[data-level="2"] .bar-search {
  width: 170px;
}

.audit-bar[data-level="2"] .refresh-text,
.audit-bar[data-level="3"] .refresh-text,
.audit-bar[data-level="4"] .refresh-text {
  display: none;
}

.audit-bar[data-level="2"] .refresh-btn,
.audit-bar[data-level="3"] .refresh-btn,
.audit-bar[data-level="4"] .refresh-btn {
  width: 26px;
  padding: 0;
}

/* L3：搜索框收窄到 140px，隐藏只读标签 */
.audit-bar[data-level="3"] .bar-search {
  width: 140px;
}

.audit-bar[data-level="3"] .audit-readonly,
.audit-bar[data-level="4"] .audit-readonly {
  display: none;
}

/* L4：允许换行，操作组独占一行靠右，搜索框自适应剩余宽度 */
.audit-bar[data-level="4"] {
  flex-wrap: wrap;
}

.audit-bar[data-level="4"] .bar-search {
  width: auto;
  flex: 1 1 160px;
  min-width: 140px;
}

.audit-bar[data-level="4"] .audit-bar-right {
  flex: 1 1 100%;
  margin-left: 0;
  justify-content: flex-end;
}

/* ---------- 表格面板 ---------- */

.audit-panel {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.audit-panel.is-empty {
  flex: none;
}

.audit-panel .table-wrap {
  flex: 1;
  min-height: 0;
  overflow: auto;
}

.audit-table {
  width: 100%;
  min-width: 920px;
  table-layout: fixed;
  border-collapse: separate;
  border-spacing: 0;
}

.audit-table thead th {
  position: sticky;
  top: 0;
  z-index: 2;
  background: var(--surface-1);
  border-bottom: 1px solid var(--line-1);
}

.audit-table th.c-time {
  width: 152px;
}
.audit-table th.c-type {
  width: 136px;
}
.audit-table th.c-host {
  width: 132px;
}
.audit-table th.c-links {
  width: 140px;
}
.audit-table th.c-actor {
  width: 112px;
}

.audit-table tbody td {
  height: 38px;
  padding: 4px 10px;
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
  gap: 8px 10px;
  flex-wrap: wrap;
  padding: 6px 12px;
  border-top: 1px solid var(--line-1);
  font-size: 10.5px;
  color: var(--text-3);
}

.table-foot-info {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  min-width: 0;
}

.table-foot span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.foot-hint {
  color: var(--text-3);
}

.table-foot-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-left: auto;
}

/* ---------- 单元格 ---------- */

.audit-time {
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.audit-time span {
  display: block;
  font-size: 11px;
  line-height: 1.3;
}

.audit-time .time-abs {
  color: var(--text-2);
}

.audit-time .tiny {
  margin-top: 1px;
}

.audit-message {
  min-width: 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--text-1);
  overflow-wrap: anywhere;
}

.audit-host {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.audit-host a {
  color: var(--text-1);
  font-size: 11.5px;
}

.audit-host a:hover {
  color: var(--accent);
}

.audit-links {
  min-width: 0;
}

.rel-link {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  margin-right: 8px;
  font-size: 10.5px;
  white-space: nowrap;
  color: var(--accent);
}

.audit-actor {
  font-size: 10.5px;
  color: var(--text-2);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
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

.w-50 {
  width: 50%;
}
.w-60 {
  width: 60%;
}
.w-70 {
  width: 70%;
}
.w-80 {
  width: 80%;
}
.w-85 {
  width: 85%;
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

/* ---------- 窄容器：自然高度 + 限高表格 ---------- */

@container (max-width: 760px) {
  .audit-page {
    flex: none;
  }
  .audit-panel {
    flex: none;
    max-height: 55vh;
  }
}
</style>
