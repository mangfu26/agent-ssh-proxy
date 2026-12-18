<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowUpRight,
  FilterX,
  RefreshCw,
  ScrollText,
  Search,
  ShieldCheck,
} from 'lucide-vue-next'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LoadingBlock from '../components/LoadingBlock.vue'
import { api } from '../api/endpoints'
import type { AuditEntry, Host } from '../api/types'
import { errorMessage } from '../lib/toast'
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
  if (/key|trust|approval/.test(type)) return 'warn'
  if (/created|updated|deleted|opened|closed|tested|trusted/.test(type)) return 'accent'
  return ''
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
  entries.value = [entry, ...entries.value]
    .sort((a, b) => b.id - a.id)
    .slice(0, limit.value)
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
  try {
    const [audit, hostList] = await Promise.all([
      api.listAudit(limit.value, hostFilter.value || undefined),
      api.listHosts().catch(() => hosts.value),
    ])
    entries.value = audit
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
    <PageHeader
      eyebrow="Audit"
      title="审计"
      description="服务端记录的只读操作日志。审计查询支持按主机过滤，所有请求均为实时数据。"
    >
      <template #actions>
        <span class="audit-note"><ShieldCheck :size="12" /> 只读</span>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="refreshing" @click="load(true)">
          <RefreshCw :size="13" :class="{ spin: refreshing }" />
          刷新
        </button>
      </template>
    </PageHeader>

    <div class="filter-bar">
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
          <option :value="50">最近 50 条</option>
          <option :value="100">最近 100 条</option>
          <option :value="200">最近 200 条</option>
        </select>
      </label>
      <label class="field filter-grow">
        <span class="field-label">搜索</span>
        <div class="search-inline">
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

      <div v-else class="card">
        <div class="table-wrap">
          <table class="data-table audit-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>类型</th>
                <th>消息</th>
                <th>主机</th>
                <th>关联</th>
                <th>操作者</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="entry in filtered" :key="entry.id">
                <td class="audit-time">
                  <span>{{ formatDateTime(entry.created_at) }}</span>
                  <span class="tiny dim">{{ relativeTime(entry.created_at) }}</span>
                </td>
                <td>
                  <span class="badge" :class="typeTone(entry.type)" :title="entry.type">
                    {{ auditTypeLabel(entry.type) }}
                  </span>
                </td>
                <td class="audit-message">{{ entry.message }}</td>
                <td class="audit-host">
                  <RouterLink v-if="entry.host_id" to="/hosts">{{ hostName(entry.host_id) }}</RouterLink>
                  <span v-else class="dim">—</span>
                </td>
                <td class="audit-links">
                  <RouterLink
                    v-if="entry.task_id"
                    :to="`/tasks/${entry.task_id}`"
                    class="rel-link"
                    title="查看任务"
                  >
                    任务 {{ shortId(entry.task_id, 6) }} <ArrowUpRight :size="9" />
                  </RouterLink>
                  <RouterLink
                    v-if="entry.terminal_id"
                    :to="`/terminals?select=${encodeURIComponent(entry.terminal_id)}`"
                    class="rel-link"
                    title="查看终端"
                  >
                    终端 {{ shortId(entry.terminal_id, 6) }} <ArrowUpRight :size="9" />
                  </RouterLink>
                  <span v-if="!entry.task_id && !entry.terminal_id" class="dim">—</span>
                </td>
                <td class="audit-actor mono">{{ entry.actor_id || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="table-foot">
          <span>显示 {{ filtered.length }} 条 · 请求上限 {{ limit }} 条</span>
          <span v-if="entries.some((entry) => entry.type === 'awaiting_approval')">
            <AlertTriangle :size="10" /> 审批记录为扩展预留
          </span>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.audit-note {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 10.5px;
  color: var(--faint);
  border: 1px solid var(--line);
  border-radius: 999px;
  padding: 3px 8px;
}
.audit-note svg {
  color: var(--ok);
}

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

.audit-table th {
  font-size: 9.5px;
}
.audit-time {
  white-space: nowrap;
}
.audit-time span {
  display: block;
  font-size: 10.5px;
}
.audit-time .tiny {
  margin-top: 2px;
}
.audit-message {
  max-width: 430px;
  min-width: 180px;
  font-size: 11.5px;
  color: var(--text);
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.audit-host a {
  color: var(--text);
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
  font-size: 10px;
  color: var(--accent);
  margin-right: 8px;
}
.audit-actor {
  font-size: 10px;
  color: var(--muted);
  white-space: nowrap;
}

.table-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding: 9px 14px;
  border-top: 1px solid var(--line);
  font-size: 10px;
  color: var(--faint);
}
.table-foot span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
</style>
