<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  EyeOff,
  FileKey2,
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
import LoadingBlock from '../components/LoadingBlock.vue'
import CredentialDialog from '../components/CredentialDialog.vue'
import CopyButton from '../components/CopyButton.vue'
import { api } from '../api/endpoints'
import type { Credential, CredentialInput } from '../api/types'
import { confirmAction } from '../lib/dialogs'
import { errorMessage, toast } from '../lib/toast'
import { formatDateTime, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'

const route = useRoute()
const router = useRouter()

const credentials = ref<Credential[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const search = ref('')

const dialogOpen = ref(false)
const editing = ref<Credential | null>(null)
const saving = ref(false)
const saveError = ref('')
const deleting = ref<string | null>(null)

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return credentials.value
  return credentials.value.filter(
    (credential) =>
      credential.name.toLowerCase().includes(q) || credential.type.includes(q),
  )
})

const passwordCount = computed(() => credentials.value.filter((c) => c.type === 'password').length)
const keyCount = computed(() => credentials.value.filter((c) => c.type === 'private_key').length)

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
    <div class="toolbar credentials-toolbar">
      <div class="toolbar-group credentials-toolbar-left">
        <div class="search-box input-pill-wrap">
          <Search :size="14" class="input-pill-icon" />
          <input
            v-model="search"
            class="input input-pill search-input"
            placeholder="搜索凭据名称…"
            aria-label="搜索凭据"
          />
        </div>
        <span class="pill muted"><LockKeyhole :size="10" /> {{ passwordCount }} 个密码</span>
        <span class="pill muted"><FileKey2 :size="10" /> {{ keyCount }} 个私钥</span>
      </div>
      <div class="toolbar-group">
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
        <button type="button" class="btn btn-primary btn-sm" @click="openCreate">
          <Plus :size="14" /> 新建凭据
        </button>
      </div>
    </div>

    <div class="notice info secrets-notice">
      <ShieldCheck :size="16" />
      <div>
        <strong>秘密不会回显。</strong>
        编辑凭据时所有秘密字段留空即保留原值；切换类型则必须提供新的密码或私钥。凭据仅可由服务端用于建立 SSH 连接。
      </div>
    </div>

    <ErrorNote v-if="loadError" :message="loadError" detail="无法获取凭据列表。" retryable @retry="load()" />

    <div v-if="loading" class="card">
      <LoadingBlock label="正在加载凭据…" />
    </div>

    <template v-else-if="!loadError">
      <EmptyState
        v-if="credentials.length === 0"
        title="还没有凭据"
        description="创建密码或私钥凭据后，即可在主机页面添加连接身份并通过测试连接验证。"
      >
        <template #icon><KeyRound :size="22" /></template>
        <template #action>
          <button type="button" class="btn" @click="openCreate">
            <Plus :size="14" /> 创建第一个凭据
          </button>
          <RouterLink to="/hosts" class="btn btn-ghost">返回主机</RouterLink>
        </template>
      </EmptyState>

      <EmptyState
        v-else-if="filtered.length === 0"
        title="没有匹配的凭据"
        description="尝试更换搜索关键词。"
      >
        <template #icon><Search :size="22" /></template>
        <template #action>
          <button type="button" class="btn btn-ghost" @click="search = ''">清空搜索</button>
        </template>
      </EmptyState>

      <div v-else class="card table-panel">
        <div class="table-wrap">
          <table class="data-table credentials-table">
            <thead>
              <tr>
                <th>名称</th>
                <th>类型</th>
                <th class="col-secondary">ID</th>
                <th class="col-tertiary">创建时间</th>
                <th class="cell-actions">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="credential in filtered" :key="credential.id">
                <td>
                  <div class="cred-name-cell">
                    <span class="cred-icon" :class="credential.type">
                      <LockKeyhole v-if="credential.type === 'password'" :size="14" />
                      <FileKey2 v-else :size="14" />
                    </span>
                    <div class="cred-name-text">
                      <span class="cred-name">{{ credential.name }}</span>
                      <span class="cred-secret-hint">
                        <EyeOff :size="9" /> 秘密已隐藏
                      </span>
                    </div>
                  </div>
                </td>
                <td>
                  <span class="pill" :class="credential.type === 'private_key' ? 'accent' : 'muted'">
                    {{ credential.type === 'password' ? '密码' : '私钥' }}
                  </span>
                </td>
                <td class="col-secondary">
                  <span class="id-cell-wrap">
                    <span class="id-cell mono">{{ shortId(credential.id, 12) }}</span>
                    <CopyButton :text="credential.id" compact />
                  </span>
                </td>
                <td class="time-cell col-tertiary">
                  <span class="rel-time">{{ relativeTime(credential.created_at) }}</span>
                  <span class="tiny dim mono nowrap">{{ formatDateTime(credential.created_at) }}</span>
                </td>
                <td class="cell-actions">
                  <button type="button" class="btn btn-ghost btn-sm" @click="openEdit(credential)">
                    <Pencil :size="11" /> 编辑
                  </button>
                  <button
                    type="button"
                    class="btn btn-danger btn-sm"
                    :disabled="deleting === credential.id"
                    @click="remove(credential)"
                  >
                    <Loader2 v-if="deleting === credential.id" :size="11" class="spin" />
                    <Trash2 v-else :size="11" /> 删除
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <CredentialDialog
      :open="dialogOpen"
      :credential="editing"
      :pending="saving"
      :error="saveError"
      @close="dialogOpen = false"
      @submit="save"
    />
  </div>
</template>

<style scoped>
.credentials-view {
  min-width: 0;
}

.credentials-toolbar {
  min-height: 40px;
  margin-bottom: 10px;
}

.credentials-toolbar-left {
  flex: 1 1 auto;
}

.search-box {
  position: relative;
  flex: 1 1 220px;
  max-width: 320px;
  min-width: 180px;
}

.search-input {
  height: 32px;
  min-height: 32px;
  font-size: 12px;
}

.secrets-notice {
  margin-bottom: 10px;
}

.table-panel {
  min-width: 0;
  overflow: hidden;
}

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

.cred-icon.private_key {
  border-color: var(--accent-line);
  background: var(--accent-soft);
  color: var(--accent);
}

.cred-name-text {
  min-width: 0;
}

.cred-name {
  display: block;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-1);
  overflow-wrap: anywhere;
}

.cred-secret-hint {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 2px;
  font-size: 10px;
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
}

.time-cell span {
  display: block;
}

.time-cell .rel-time {
  font-size: 11px;
  color: var(--text-2);
  white-space: nowrap;
}

.time-cell .tiny {
  margin-top: 1px;
}

.credentials-table .cell-actions .btn + .btn {
  margin-left: 2px;
}

@media (max-width: 560px) {
  .search-box {
    flex-basis: 100%;
    max-width: none;
  }
}
</style>
