<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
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
import LoadingBlock from '../components/LoadingBlock.vue'
import { api } from '../api/endpoints'
import type { AuditEntry, Host } from '../api/types'
import { errorMessage, toast } from '../lib/toast'
import { auditTypeLabel } from '../lib/status'
import { formatDateTime, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'

const entries = ref<AuditEntry[]>([])
const hosts = ref<Host[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const hostFilter = ref('')
const limit = ref(100)
const search = ref('')
const auditHasMore = ref(false)
const loadingMore = ref(false)

const MAX_AUDIT_ROWS = 1000
let auditCursor: number | null = null

const hostMap = computed(() => new Map(hosts.value.map((host) => [host.id, host])))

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
  if (!id) return '—'
  return hostMap.value.get(id)?.name ?? shortId(id)
}

function typeTone(type: string): string {
  if (/fail|error|denied|truncated/.test(type)) return 'danger'
  if (/succeeded|trusted|tested/.test(type)) return 'ok'
  if (/created|updated|deleted|opened|closed|started|key|trust|approval/.test(type)) return 'accent'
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
      void load(true)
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
  void load(true)
})

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="audit-view">
    <div class="filter-bar audit-bar">
      <label class="field">
        <span class="field-label">主机</span>
        <select v-model="hostFilter" class="select">
          <option value="">全部主机</option>
          <option v-for="host in hosts" :key="host.id" :value="host.id">
            {{ host.name }} · {{ host.address }}
          </option>
        </select>
      </label>
      <label class="field">
        <span class="field-label">条数</span>
        <select v-model.number="limit" class="select">
          <option :value="50">每页 50 条</option>
          <option :value="100">每页 100 条</option>
          <option :value="200">每页 200 条</option>
        </select>
      </label>
      <label class="field filter-grow">
        <span class="field-label">搜索</span>
        <div class="search-inline input-wrap">
          <Search :size="13" />
          <input v-model="search" class="input" placeholder="消息、操作者或类型…" aria-label="搜索审计" />
        </div>
      </label>
      <button
        v-if="hostFilter || search || limit !== 100"
        type="button"
        class="btn btn-ghost btn-sm filter-reset"
        @click="clearFilters"
      >
        <FilterX :size="13" /> 清除
      </button>
      <div class="toolbar-group audit-bar-right">
        <span class="pill ok audit-readonly"><ShieldCheck :size="12" /> 只读</span>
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

    <ErrorNote v-if="loadError" :message="loadError" detail="无法获取审计记录。" retryable @retry="load()" />

    <div v-if="loading" class="card">
      <LoadingBlock label="正在读取审计记录…" />
    </div>

    <template v-else-if="!loadError">
      <EmptyState
        v-if="entries.length === 0"
        title="暂无审计记录"
        description="主机、凭据、终端与任务操作都会写入审计。完成首次配置后，记录会显示在这里。"
      >
        <template #icon><ScrollText :size="22" /></template>
        <template #action>
          <RouterLink to="/hosts" class="btn btn-primary">配置主机</RouterLink>
        </template>
      </EmptyState>

      <EmptyState
        v-else-if="filtered.length === 0"
        title="没有匹配的审计记录"
        description="尝试更换主机筛选或搜索关键词。"
      >
        <template #icon><Search :size="22" /></template>
        <template #action>
          <button type="button" class="btn btn-ghost" @click="clearFilters">清除筛选</button>
        </template>
      </EmptyState>

      <div v-else class="card audit-panel">
        <div class="table-wrap">
          <table class="data-table audit-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>类型</th>
                <th>消息</th>
                <th class="col-secondary">主机</th>
                <th class="col-tertiary">关联</th>
                <th class="col-tertiary">操作者</th>
              </tr>
            </thead>
            <tbody>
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
                <td class="audit-host col-secondary">
                  <RouterLink v-if="entry.host_id" to="/hosts">{{ hostName(entry.host_id) }}</RouterLink>
                  <span v-else class="dim">—</span>
                </td>
                <td class="audit-links col-tertiary">
                  <RouterLink
                    v-if="entry.task_id"
                    :to="`/tasks/${entry.task_id}`"
                    class="rel-link mono"
                    title="查看任务"
                  >
                    任务 {{ shortId(entry.task_id, 6) }} <ArrowUpRight :size="9" />
                  </RouterLink>
                  <RouterLink
                    v-if="entry.terminal_id"
                    :to="`/terminals?select=${encodeURIComponent(entry.terminal_id)}`"
                    class="rel-link mono"
                    title="查看终端"
                  >
                    终端 {{ shortId(entry.terminal_id, 6) }} <ArrowUpRight :size="9" />
                  </RouterLink>
                  <span v-if="!entry.task_id && !entry.terminal_id" class="dim">—</span>
                </td>
                <td class="audit-actor mono col-tertiary">{{ entry.actor_id || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="table-foot">
          <div class="table-foot-info">
            <span>
              显示 {{ filtered.length }} 条 · 已加载 {{ entries.length }} 条 · 每页 {{ limit }} 条
            </span>
            <span v-if="entries.some((entry) => entry.type === 'awaiting_approval')">
              <AlertTriangle :size="10" /> 审批记录为扩展预留
            </span>
          </div>
          <button
            v-if="auditHasMore"
            type="button"
            class="btn btn-ghost btn-xs"
            :disabled="loadingMore || refreshing"
            @click="loadMoreAudit"
          >
            <Loader2 v-if="loadingMore" :size="11" class="spin" />
            <History v-else :size="11" />
            {{ loadingMore ? '加载中…' : '加载更早审计' }}
          </button>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.audit-view {
  min-width: 0;
}

.audit-bar {
  align-items: flex-end;
}

.filter-reset {
  align-self: flex-end;
  margin-bottom: 3px;
}

.audit-bar-right {
  margin-left: auto;
  height: 32px;
  align-items: center;
}

.audit-readonly {
  gap: 5px;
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

.audit-panel {
  min-width: 0;
  overflow: hidden;
}

.audit-time {
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.audit-time span {
  display: block;
  font-size: 11px;
}

.audit-time .time-abs {
  color: var(--text-2);
}

.audit-time .tiny {
  margin-top: 1px;
}

.audit-message {
  max-width: 430px;
  min-width: 150px;
  font-size: 12px;
  line-height: 1.55;
  color: var(--text-1);
  overflow-wrap: anywhere;
}

.audit-host a {
  color: var(--text-1);
  font-size: 11.5px;
}

.audit-host a:hover {
  color: var(--accent);
}

.audit-links {
  min-width: 100px;
  white-space: nowrap;
}

.rel-link {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  margin-right: 8px;
  font-size: 10.5px;
  color: var(--accent);
}

.audit-actor {
  font-size: 10.5px;
  color: var(--text-2);
  white-space: nowrap;
}

.table-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding: 8px 12px;
  border-top: 1px solid var(--line-1);
  font-size: 10.5px;
  color: var(--text-3);
}

.table-foot span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.table-foot-info {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  min-width: 0;
}

@media (max-width: 620px) {
  .audit-bar-right {
    margin-left: 0;
    width: 100%;
    justify-content: flex-end;
    height: 30px;
  }
  .filter-reset {
    margin-bottom: 0;
  }
}
</style>
