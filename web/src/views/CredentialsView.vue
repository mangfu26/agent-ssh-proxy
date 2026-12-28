<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import {
  EyeOff,
  FileKey2,
  FilterX,
  KeyRound,
  Loader2,
  LockKeyhole,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  Trash2,
} from 'lucide-vue-next'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import ColumnFilter from '../components/ColumnFilter.vue'
import CredentialDialog from '../components/CredentialDialog.vue'
import CopyButton from '../components/CopyButton.vue'
import { api } from '../api/endpoints'
import type { Credential, CredentialInput } from '../api/types'
import { confirmAction } from '../lib/dialogs'
import { errorMessage, toast } from '../lib/toast'
import { formatDateTime, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'
import { useFitLadder } from '../lib/fit'

const route = useRoute()
const router = useRouter()

const credentials = ref<Credential[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const search = ref('')
const typeFilter = ref('')

const dialogOpen = ref(false)
const editing = ref<Credential | null>(null)
const saving = ref(false)
const saveError = ref('')
const deleting = ref<string | null>(null)

// 工具条按实测宽度在 L0–L4 间降级（不换行），各级样式见下方 [data-level] 规则
const barEl = ref<HTMLElement | null>(null)
useFitLadder(barEl, { maxLevel: 4 })

const typeFilterOptions = [
  { value: 'password', label: '密码' },
  { value: 'private_key', label: '私钥' },
]

const hasFilters = computed(() => Boolean(typeFilter.value || search.value.trim()))

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return credentials.value.filter((credential) => {
    if (typeFilter.value && credential.type !== typeFilter.value) return false
    if (!q) return true
    return credential.name.toLowerCase().includes(q) || credential.type.includes(q)
  })
})

const passwordCount = computed(() => credentials.value.filter((c) => c.type === 'password').length)
const keyCount = computed(() => credentials.value.filter((c) => c.type === 'private_key').length)

const listEmpty = computed(() => !loading.value && filtered.value.length === 0)

function clearFilters(): void {
  search.value = ''
  typeFilter.value = ''
}

function byCreatedAsc(a: Credential, b: Credential): number {
  const diff = new Date(a.created_at).getTime() - new Date(b.created_at).getTime()
  if (diff !== 0) return diff
  return a.id.localeCompare(b.id)
}

function upsertCredential(credential: Credential): void {
  const next = credentials.value.filter((item) => item.id !== credential.id)
  next.push(credential)
  credentials.value = next.sort(byCreatedAsc)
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
    credentials.value = [...(await api.listCredentials())].sort(byCreatedAsc)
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

useStreamEvent<Credential>(['credential.created', 'credential.updated'], (credential) => {
  markEvent()
  upsertCredential(credential)
  if (editing.value?.id === credential.id && !dialogOpen.value) editing.value = credential
})
useStreamEvent<{ id: string }>('credential.deleted', (payload) => {
  markEvent()
  credentials.value = credentials.value.filter((credential) => credential.id !== payload.id)
  if (editing.value?.id === payload.id) {
    editing.value = null
    if (dialogOpen.value) {
      dialogOpen.value = false
      saveError.value = ''
    }
  }
})
useResync(() => {
  void load(true)
})

function openCreate() {
  editing.value = null
  saveError.value = ''
  dialogOpen.value = true
}

function openEdit(credential: Credential) {
  editing.value = credential
  saveError.value = ''
  dialogOpen.value = true
}

async function save(input: CredentialInput) {
  if (saving.value) return
  saving.value = true
  saveError.value = ''
  try {
    if (editing.value) {
      await api.updateCredential(editing.value.id, input)
      toast.success('凭据已更新', input.name)
    } else {
      await api.createCredential(input)
      toast.success('凭据已创建', '请在主机页面的连接身份中使用它。')
    }
    dialogOpen.value = false
    await load(true)
  } catch (err) {
    saveError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

async function remove(credential: Credential) {
  const accepted = await confirmAction({
    title: '删除凭据',
    message: `确定删除凭据「${credential.name}」吗？`,
    detail: '使用该凭据的连接身份在下次连接时将无法完成认证。已有终端不受此操作影响。此操作不可撤销。',
    confirmText: '删除凭据',
    danger: true,
  })
  if (!accepted) return
  deleting.value = credential.id
  try {
    await api.deleteCredential(credential.id)
    toast.success('凭据已删除', credential.name)
    await load(true)
  } catch (err) {
    toast.error('删除凭据失败', errorMessage(err))
  } finally {
    deleting.value = null
  }
}

function clearNewQuery() {
  if (route.query.new) {
    const query = { ...route.query }
    delete query.new
    void router.replace({ query })
  }
}

onMounted(async () => {
  await load()
  if (route.query.new === '1') {
    openCreate()
    clearNewQuery()
  }
})
</script>

<template>
  <div class="credentials-view">
    <div class="credentials-page">
      <div ref="barEl" class="filter-bar credentials-bar">
        <div class="bar-search">
          <Search :size="13" class="bar-search-icon" aria-hidden="true" />
          <input
            v-model="search"
            class="input bar-search-input"
            placeholder="搜索凭据名称…"
            aria-label="搜索凭据"
          />
        </div>
        <button
          v-if="hasFilters"
          type="button"
          class="btn btn-ghost btn-sm bar-reset"
          @click="clearFilters"
        >
          <FilterX :size="13" aria-hidden="true" /> 清除筛选
        </button>
        <div class="toolbar-group credentials-bar-right">
          <span class="pill muted cred-count">
            <LockKeyhole :size="10" aria-hidden="true" /> {{ passwordCount }} 个密码
          </span>
          <span class="pill muted cred-count">
            <FileKey2 :size="10" aria-hidden="true" /> {{ keyCount }} 个私钥
          </span>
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
          <button type="button" class="btn btn-primary btn-sm" @click="openCreate">
            <Plus :size="14" aria-hidden="true" /> 新建凭据
          </button>
        </div>
      </div>

      <div class="notice info secrets-notice">
        <ShieldCheck :size="16" aria-hidden="true" />
        <div><strong>秘密不会回显。</strong> 编辑时留空即保留原值，切换类型需提供新秘密。</div>
      </div>

      <div class="sr-only" role="status" aria-live="polite">
        {{ loading ? '正在加载凭据…' : refreshing ? '正在刷新凭据…' : '' }}
      </div>

      <ErrorNote v-if="loadError" :message="loadError" detail="无法获取凭据列表。" retryable @retry="load()" />

      <div
        v-else
        class="card table-panel"
        :class="{ 'is-empty': listEmpty }"
        :aria-busy="loading || refreshing"
      >
        <div class="table-wrap">
          <table class="data-table credentials-table">
            <thead>
              <tr>
                <th class="c-name">名称</th>
                <th class="c-type">
                  <ColumnFilter
                    v-model="typeFilter"
                    :options="typeFilterOptions"
                    label="类型"
                    ariaLabel="按类型筛选"
                    allLabel="全部类型"
                  />
                </th>
                <th class="c-id">ID</th>
                <th class="c-time">创建时间</th>
                <th class="c-actions cell-actions">操作</th>
              </tr>
            </thead>
            <Transition name="switch" mode="out-in">
              <tbody v-if="loading" key="loading" aria-hidden="true">
                <tr v-for="n in 6" :key="`sk-${n}`" class="skeleton-row">
                  <td>
                    <div class="skeleton-line sk-line w-60" />
                    <div class="skeleton-line sk-line sk-sub w-35" />
                  </td>
                  <td><div class="skeleton-line sk-line sk-pill" /></td>
                  <td><div class="skeleton-line sk-line w-80" /></td>
                  <td>
                    <div class="skeleton-line sk-line w-70" />
                    <div class="skeleton-line sk-line sk-sub w-55" />
                  </td>
                  <td class="cell-actions"><div class="skeleton-line sk-line w-70 sk-right" /></td>
                </tr>
              </tbody>
              <tbody v-else-if="filtered.length" key="rows">
                <tr v-for="credential in filtered" :key="credential.id">
                  <td>
                    <div class="cred-name-cell">
                      <span class="cred-icon" :class="credential.type">
                        <LockKeyhole v-if="credential.type === 'password'" :size="14" aria-hidden="true" />
                        <FileKey2 v-else :size="14" aria-hidden="true" />
                      </span>
                      <div class="cred-name-text">
                        <span class="cred-name">{{ credential.name }}</span>
                        <span class="cred-secret-hint">
                          <EyeOff :size="9" aria-hidden="true" /> 秘密已隐藏
                        </span>
                      </div>
                    </div>
                  </td>
                  <td>
                    <span class="pill" :class="credential.type === 'private_key' ? 'solid' : 'muted'">
                      {{ credential.type === 'password' ? '密码' : '私钥' }}
                    </span>
                  </td>
                  <td>
                    <span class="id-cell-wrap">
                      <span class="id-cell mono">{{ shortId(credential.id, 12) }}</span>
                      <CopyButton :text="credential.id" compact />
                    </span>
                  </td>
                  <td class="time-cell">
                    <span class="rel-time">{{ relativeTime(credential.created_at) }}</span>
                    <span class="tiny dim mono nowrap">{{ formatDateTime(credential.created_at) }}</span>
                  </td>
                  <td class="cell-actions">
                    <button type="button" class="btn btn-ghost btn-sm" @click="openEdit(credential)">
                      <Pencil :size="11" aria-hidden="true" /> 编辑
                    </button>
                    <button
                      type="button"
                      class="btn btn-danger btn-sm"
                      :disabled="deleting === credential.id"
                      @click="remove(credential)"
                    >
                      <Loader2 v-if="deleting === credential.id" :size="11" class="spin" aria-hidden="true" />
                      <Trash2 v-else :size="11" aria-hidden="true" /> 删除
                    </button>
                  </td>
                </tr>
              </tbody>
              <tbody v-else key="empty"></tbody>
            </Transition>
          </table>
        </div>

        <div v-if="listEmpty" class="table-empty">
          <EmptyState
            v-if="credentials.length === 0"
            compact
            title="还没有凭据"
            description="创建密码或私钥凭据后，即可在主机页面添加连接身份并通过测试连接验证。"
          >
            <template #icon><KeyRound :size="22" /></template>
            <template #action>
              <button type="button" class="btn btn-sm" @click="openCreate">
                <Plus :size="14" aria-hidden="true" /> 创建第一个凭据
              </button>
              <RouterLink to="/hosts" class="btn btn-ghost btn-sm">返回主机</RouterLink>
            </template>
          </EmptyState>
          <EmptyState
            v-else
            compact
            title="没有匹配的凭据"
            description="尝试更换类型或搜索关键词。"
          >
            <template #icon><Search :size="22" /></template>
            <template #action>
              <button type="button" class="btn btn-ghost btn-sm" @click="clearFilters">清除筛选</button>
            </template>
          </EmptyState>
        </div>
      </div>

      <CredentialDialog
        :open="dialogOpen"
        :credential="editing"
        :pending="saving"
        :error="saveError"
        @close="dialogOpen = false"
        @submit="save"
      />
    </div>
  </div>
</template>

<style scoped>
.credentials-view {
  flex: 1;
  min-height: 0;
  height: 100%;
  min-width: 0;
  display: flex;
  container-type: inline-size;
}

.credentials-page {
  flex: 1;
  width: 100%;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

/* ---------- 工具条：实测宽度阶梯（L0 完整 → L4 换行） ---------- */

.credentials-bar {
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
  width: 280px;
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

.credentials-bar .bar-search-input {
  width: 100%;
  padding-left: 28px;
}

.bar-reset {
  flex: none;
}

.credentials-bar-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: none;
  flex-wrap: nowrap;
  margin-left: auto;
}

.cred-count {
  white-space: nowrap;
}

/* L1：收紧内边距与间距，搜索框收窄到 240px */
.credentials-bar[data-level="1"],
.credentials-bar[data-level="2"],
.credentials-bar[data-level="3"],
.credentials-bar[data-level="4"] {
  padding: 6px 8px;
  gap: 6px;
}

.credentials-bar[data-level="1"] .bar-search {
  width: 240px;
}

/* L2：搜索框收窄到 200px，刷新按钮收为圆形图标（保留 aria-label/title） */
.credentials-bar[data-level="2"] .bar-search {
  width: 200px;
}

.credentials-bar[data-level="2"] .refresh-text,
.credentials-bar[data-level="3"] .refresh-text,
.credentials-bar[data-level="4"] .refresh-text {
  display: none;
}

.credentials-bar[data-level="2"] .refresh-btn,
.credentials-bar[data-level="3"] .refresh-btn,
.credentials-bar[data-level="4"] .refresh-btn {
  width: 26px;
  padding: 0;
}

/* L3：搜索框收窄到 160px，隐藏次要计数胶囊 */
.credentials-bar[data-level="3"] .bar-search {
  width: 160px;
}

.credentials-bar[data-level="3"] .cred-count,
.credentials-bar[data-level="4"] .cred-count {
  display: none;
}

/* L4：允许换行，操作组独占一行靠右，搜索框自适应剩余宽度 */
.credentials-bar[data-level="4"] {
  flex-wrap: wrap;
}

.credentials-bar[data-level="4"] .bar-search {
  width: auto;
  flex: 1 1 160px;
  min-width: 140px;
}

.credentials-bar[data-level="4"] .credentials-bar-right {
  flex: 1 1 100%;
  margin-left: 0;
  justify-content: flex-end;
}

.secrets-notice {
  flex: none;
}

/* ---------- 表格面板 ---------- */

.table-panel {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.table-panel.is-empty {
  flex: none;
}

.table-panel .table-wrap {
  flex: 1;
  min-height: 0;
  overflow: auto;
}

.credentials-table {
  width: 100%;
  min-width: 820px;
  table-layout: fixed;
  border-collapse: separate;
  border-spacing: 0;
}

.credentials-table thead th {
  position: sticky;
  top: 0;
  z-index: 2;
  background: var(--surface-1);
  border-bottom: 1px solid var(--line-1);
}

.credentials-table th.c-type {
  width: 104px;
}
.credentials-table th.c-id {
  width: 150px;
}
.credentials-table th.c-time {
  width: 140px;
}
.credentials-table th.c-actions {
  width: 140px;
  text-align: right;
}

.credentials-table tbody td {
  height: 38px;
  padding: 4px 10px;
  vertical-align: middle;
}

.table-empty {
  padding: 10px;
}

/* ---------- 单元格 ---------- */

.cred-name-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.cred-icon {
  width: 28px;
  height: 28px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: var(--radius-8);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
  color: var(--text-2);
}

.cred-name-text {
  min-width: 0;
}

.cred-name {
  display: block;
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.3;
  color: var(--text-1);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.cred-secret-hint {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 1px;
  font-size: 10px;
  line-height: 1.2;
  color: var(--text-3);
}

.id-cell-wrap {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  min-width: 0;
}

.id-cell {
  font-size: 11px;
  color: var(--text-2);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.time-cell span {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
}

.time-cell .rel-time {
  font-size: 11px;
  line-height: 1.3;
  color: var(--text-2);
  white-space: nowrap;
}

.time-cell .tiny {
  margin-top: 1px;
  line-height: 1.3;
}

.credentials-table .cell-actions .btn + .btn {
  margin-left: 2px;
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
  width: 46px;
  height: 20px;
  border-radius: var(--radius-pill);
}

.sk-right {
  margin-left: auto;
}

.w-35 {
  width: 35%;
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
.w-80 {
  width: 80%;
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
  .credentials-page {
    flex: none;
  }
  .table-panel {
    flex: none;
    max-height: 55vh;
  }
}
</style>
