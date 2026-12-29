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
import AppSelect from '../components/AppSelect.vue'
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
  { value: '', label: '全部类型' },
  { value: 'password', label: '密码' },
  { value: 'private_key', label: '私钥' },
]

const typeFilterModel = computed({
  get: () => typeFilter.value,
  set: (value: string | number) => {
    typeFilter.value = String(value)
  },
})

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
        <AppSelect
          v-model="typeFilterModel"
          class="cred-type-filter"
          variant="compact"
          :options="typeFilterOptions"
          aria-label="按类型筛选"
        />
        <button v-if="hasFilters" type="button" class="btn btn-ghost btn-sm bar-reset" @click="clearFilters">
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

      <div class="cred-body" :aria-busy="loading || refreshing ? 'true' : undefined">
        <ErrorNote v-if="loadError" :message="loadError" detail="无法获取凭据列表。" retryable @retry="load()" />
        <Transition v-else name="switch" mode="out-in">
          <div v-if="loading" key="loading" class="cred-list cred-skeleton" aria-hidden="true">
            <article v-for="n in 6" :key="`sk-${n}`" class="card cred-card sk-card">
              <header class="cred-head">
                <div class="skeleton sk-cred-icon" />
                <div class="cred-title sk-title">
                  <div class="skeleton-line sk-name" />
                  <div class="skeleton-line sk-hint" />
                </div>
                <div class="skeleton-line sk-pill" />
              </header>
              <div class="cred-meta">
                <div class="cred-meta-row">
                  <div class="skeleton-line sk-label" />
                  <div class="skeleton-line sk-value sk-id" />
                </div>
                <div class="cred-meta-row">
                  <div class="skeleton-line sk-label" />
                  <div class="skeleton-line sk-value sk-time" />
                </div>
              </div>
              <footer class="cred-actions">
                <div class="skeleton sk-btn" />
                <div class="skeleton sk-btn sk-btn-sm" />
              </footer>
            </article>
          </div>

          <div v-else-if="filtered.length" key="rows" class="cred-list">
            <article v-for="credential in filtered" :key="credential.id" class="card cred-card">
              <header class="cred-head">
                <span class="cred-icon">
                  <LockKeyhole v-if="credential.type === 'password'" :size="17" :stroke-width="1.7" aria-hidden="true" />
                  <FileKey2 v-else :size="17" :stroke-width="1.7" aria-hidden="true" />
                </span>
                <div class="cred-title">
                  <h2>{{ credential.name }}</h2>
                  <span class="cred-secret-hint">
                    <EyeOff :size="10" aria-hidden="true" /> 秘密已隐藏
                  </span>
                </div>
                <span class="pill cred-type-pill" :class="credential.type === 'private_key' ? 'solid' : 'muted'">
                  {{ credential.type === 'password' ? '密码' : '私钥' }}
                </span>
              </header>

              <div class="cred-meta">
                <div class="cred-meta-row">
                  <span class="meta-label">ID</span>
                  <span class="cred-id mono">{{ shortId(credential.id, 12) }}</span>
                  <CopyButton :text="credential.id" compact />
                </div>
                <div class="cred-meta-row">
                  <span class="meta-label">创建时间</span>
                  <span class="cred-rel">{{ relativeTime(credential.created_at) }}</span>
                  <span class="tiny dim mono cred-abs">{{ formatDateTime(credential.created_at) }}</span>
                </div>
              </div>

              <footer class="cred-actions">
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
              </footer>
            </article>
          </div>

          <div v-else key="empty" class="cred-list cred-empty">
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
        </Transition>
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
  min-width: 0;
  container-type: inline-size;
}

.credentials-page {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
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

.cred-type-filter {
  flex: none;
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

/* L4：允许换行，操作组独占一行靠右，搜索框自适应剩余宽度；类型筛选保持可见 */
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

/* ---------- 凭据卡片网格 ---------- */

.cred-body {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
}

.cred-list {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
  min-width: 0;
}

@container (min-width: 760px) {
  .cred-list {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@container (min-width: 1200px) {
  .cred-list {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

.cred-empty > * {
  grid-column: 1 / -1;
}

.cred-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow: hidden;
}

.cred-head {
  display: flex;
  align-items: center;
  gap: 8px 12px;
  padding: 12px 14px 10px;
  flex-wrap: wrap;
  min-width: 0;
}

.cred-icon {
  width: 34px;
  height: 34px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: var(--radius-12);
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid var(--accent-line);
}

.cred-title {
  flex: 1 1 140px;
  min-width: 0;
}

.cred-title h2 {
  margin: 0;
  font-size: 14.5px;
  font-weight: 700;
  letter-spacing: -0.01em;
  color: var(--text-1);
  overflow-wrap: anywhere;
}

.cred-secret-hint {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 2px;
  font-size: 11px;
  line-height: 1.3;
  color: var(--text-3);
}

.cred-type-pill {
  flex: none;
}

.cred-meta {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 0 14px 12px 60px;
  min-width: 0;
}

.cred-meta-row {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  min-width: 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--text-2);
}

.meta-label {
  flex: none;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-3);
}

.cred-id {
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: 11.5px;
  color: var(--text-2);
}

.cred-rel {
  font-size: 11.5px;
  color: var(--text-2);
}

.cred-abs {
  min-width: 0;
  overflow-wrap: anywhere;
}

.cred-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: auto;
  padding: 8px 14px;
  border-top: 1px solid var(--line-1);
}

/* ---------- 骨架屏 ---------- */

.sk-card {
  min-height: 148px;
}

.sk-cred-icon {
  width: 34px;
  height: 34px;
  flex: none;
  border-radius: var(--radius-12);
}

.sk-title {
  min-height: 36px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 6px;
}

.sk-name {
  width: 128px;
  height: 14px;
}

.sk-hint {
  width: 82px;
  height: 10px;
}

.sk-pill {
  width: 46px;
  height: 22px;
  border-radius: var(--radius-pill);
}

.sk-label {
  width: 34px;
  height: 10px;
}

.sk-value {
  height: 11px;
}

.sk-id {
  width: 118px;
}

.sk-time {
  width: 168px;
}

.sk-btn {
  width: 62px;
  height: 26px;
  border-radius: var(--radius-pill);
}

.sk-btn-sm {
  width: 54px;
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

/* ---------- 容器查询 ---------- */

@container (max-width: 760px) {
  .cred-meta {
    padding-left: 14px;
  }
}
</style>
