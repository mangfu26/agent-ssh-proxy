<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Fingerprint,
  KeyRound,
  Loader2,
  Pencil,
  PlugZap,
  Plus,
  RefreshCw,
  Search,
  Server,
  ShieldCheck,
  SquareTerminal,
  StickyNote,
  Trash2,
} from 'lucide-vue-next'
import EmptyState from '../components/EmptyState.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LoadingBlock from '../components/LoadingBlock.vue'
import HostDialog from '../components/HostDialog.vue'
import ProfileDialog from '../components/ProfileDialog.vue'
import CopyButton from '../components/CopyButton.vue'
import { api } from '../api/endpoints'
import type { Credential, Host, HostInput, Profile, ProfileInput } from '../api/types'
import { ApiError } from '../api/client'
import { confirmAction } from '../lib/dialogs'
import { errorMessage, toast } from '../lib/toast'
import { testProfileInteractive, testResultMessage } from '../lib/trust'
import { formatDateTime, relativeTime, shortId } from '../lib/format'
import { useResync, useStreamEvent } from '../lib/realtime'

const route = useRoute()
const router = useRouter()

const hosts = ref<Host[]>([])
const profiles = ref<Profile[]>([])
const credentials = ref<Credential[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const profilesError = ref('')
const search = ref('')

const hostDialogOpen = ref(false)
const editingHost = ref<Host | null>(null)
const hostSaving = ref(false)
const hostError = ref('')

const profileDialogOpen = ref(false)
const profileHost = ref<Host | null>(null)
const editingProfile = ref<Profile | null>(null)
const profileSaving = ref(false)
const profileError = ref('')

const testing = ref<string[]>([])
const opening = ref<string[]>([])
const deletingHost = ref<string | null>(null)

const credentialMap = computed(() => new Map(credentials.value.map((c) => [c.id, c])))

const filteredHosts = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return hosts.value
  return hosts.value.filter(
    (host) =>
      host.name.toLowerCase().includes(q) ||
      host.address.toLowerCase().includes(q) ||
      (host.notes ?? '').toLowerCase().includes(q),
  )
})

function profilesFor(hostId: string): Profile[] {
  return profiles.value.filter((profile) => profile.host_id === hostId)
}

function credentialName(id: string): string {
  const credential = credentialMap.value.get(id)
  return credential ? credential.name : shortId(id)
}

function credentialType(id: string): string {
  const credential = credentialMap.value.get(id)
  return credential?.type === 'password' ? '密码' : '私钥'
}

function isTesting(id: string): boolean {
  return testing.value.includes(id)
}

function isOpening(id: string): boolean {
  return opening.value.includes(id)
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

function upsertProfile(profile: Profile): void {
  const next = profiles.value.filter((item) => item.id !== profile.id)
  next.push(profile)
  profiles.value = next.sort(byCreatedAsc)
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

async function loadAll(silent = false) {
  if (refreshing.value) {
    pendingReload = true
    return
  }
  refreshing.value = true
  if (!silent) loading.value = true
  loadError.value = ''
  profilesError.value = ''
  const epochAtStart = eventEpoch
  const results = await Promise.allSettled([api.listHosts(), api.listProfiles(), api.listCredentials()])
  const [h, p, c] = results
  if (h.status === 'fulfilled') hosts.value = [...h.value].sort(byCreatedAsc)
  else loadError.value = errorMessage(h.reason)
  if (p.status === 'fulfilled') profiles.value = [...p.value].sort(byCreatedAsc)
  else profilesError.value = errorMessage(p.reason)
  if (c.status === 'fulfilled') credentials.value = [...c.value].sort(byCreatedAsc)
  else toast.warning('凭据列表加载失败', errorMessage(c.reason))
  loading.value = false
  refreshing.value = false
  if (eventEpoch !== epochAtStart) pendingReload = true
  if (pendingReload) {
    pendingReload = false
    void loadAll(true)
  }
}

useStreamEvent<Host>(['host.created', 'host.updated'], (host) => {
  markEvent()
  upsertHost(host)
  if (editingHost.value?.id === host.id) editingHost.value = host
})
useStreamEvent<{ id: string }>('host.deleted', (payload) => {
  markEvent()
  hosts.value = hosts.value.filter((host) => host.id !== payload.id)
  profiles.value = profiles.value.filter((profile) => profile.host_id !== payload.id)
  if (editingHost.value?.id === payload.id) {
    editingHost.value = null
    hostDialogOpen.value = false
  }
  if (profileHost.value?.id === payload.id) {
    profileHost.value = null
    editingProfile.value = null
    profileDialogOpen.value = false
  }
})
useStreamEvent<Profile>(['profile.created', 'profile.updated'], (profile) => {
  markEvent()
  upsertProfile(profile)
})
useStreamEvent<{ id: string }>('profile.deleted', (payload) => {
  markEvent()
  profiles.value = profiles.value.filter((profile) => profile.id !== payload.id)
  if (editingProfile.value?.id === payload.id) {
    editingProfile.value = null
    profileDialogOpen.value = false
  }
})
useStreamEvent<Credential>(['credential.created', 'credential.updated'], (credential) => {
  markEvent()
  upsertCredential(credential)
})
useStreamEvent<{ id: string }>('credential.deleted', (payload) => {
  markEvent()
  credentials.value = credentials.value.filter((credential) => credential.id !== payload.id)
})
useResync(() => {
  void loadAll(true)
})

function openCreateHost() {
  editingHost.value = null
  hostError.value = ''
  hostDialogOpen.value = true
}

function openEditHost(host: Host) {
  editingHost.value = host
  hostError.value = ''
  hostDialogOpen.value = true
}

async function saveHost(input: HostInput) {
  if (hostSaving.value) return
  hostSaving.value = true
  hostError.value = ''
  try {
    if (editingHost.value) {
      await api.updateHost(editingHost.value.id, input)
      toast.success('主机已更新', input.name)
    } else {
      await api.createHost(input)
      toast.success('主机已创建', '请继续添加连接身份并测试指纹。')
    }
    hostDialogOpen.value = false
    await loadAll(true)
  } catch (err) {
    hostError.value = errorMessage(err)
  } finally {
    hostSaving.value = false
  }
}

async function removeHost(host: Host) {
  const accepted = await confirmAction({
    title: '删除主机',
    message: `确定删除主机「${host.name}」吗？`,
    detail: `地址 ${host.address}:${host.port}。该主机下的连接身份可能随之失效，相关终端将无法继续使用。此操作不可撤销。`,
    confirmText: '删除主机',
    danger: true,
  })
  if (!accepted) return
  deletingHost.value = host.id
  try {
    await api.deleteHost(host.id)
    toast.success('主机已删除', host.name)
    await loadAll(true)
  } catch (err) {
    toast.error('删除主机失败', errorMessage(err))
  } finally {
    deletingHost.value = null
  }
}

function openCreateProfile(host: Host) {
  profileHost.value = host
  editingProfile.value = null
  profileError.value = ''
  profileDialogOpen.value = true
}

function openEditProfile(profile: Profile) {
  const host = hosts.value.find((item) => item.id === profile.host_id) ?? null
  profileHost.value = host
  editingProfile.value = profile
  profileError.value = ''
  profileDialogOpen.value = true
}

async function saveProfile(input: ProfileInput) {
  if (profileSaving.value) return
  profileSaving.value = true
  profileError.value = ''
  try {
    if (editingProfile.value) {
      await api.updateProfile(editingProfile.value.id, input)
      toast.success('连接身份已更新', input.name)
    } else {
      await api.createProfile(input)
      toast.success('连接身份已添加', '建议立即测试连接以确认主机指纹。')
    }
    profileDialogOpen.value = false
    await loadAll(true)
  } catch (err) {
    profileError.value = errorMessage(err)
  } finally {
    profileSaving.value = false
  }
}

async function removeProfile(profile: Profile) {
  const accepted = await confirmAction({
    title: '删除连接身份',
    message: `确定删除「${profile.name}」（${profile.username}）吗？`,
    detail: '删除后该身份无法再创建终端，已有终端的状态以服务端为准。',
    confirmText: '删除身份',
    danger: true,
  })
  if (!accepted) return
  try {
    await api.deleteProfile(profile.id)
    toast.success('连接身份已删除', profile.name)
    await loadAll(true)
  } catch (err) {
    toast.error('删除连接身份失败', errorMessage(err))
  }
}

async function testProfile(profile: Profile) {
  if (isTesting(profile.id) || isOpening(profile.id)) return
  testing.value = [...testing.value, profile.id]
  try {
    const host = hosts.value.find((item) => item.id === profile.host_id)
    const result = await testProfileInteractive(profile, host)
    if (result.ok) {
      toast.success('连接测试通过', testResultMessage(result.data))
      await loadAll(true)
    }
  } catch (err) {
    toast.error('连接测试失败', errorMessage(err))
  } finally {
    testing.value = testing.value.filter((id) => id !== profile.id)
  }
}

async function openTerminal(profile: Profile) {
  if (isTesting(profile.id) || isOpening(profile.id)) return
  opening.value = [...opening.value, profile.id]
  try {
    const host = hosts.value.find((item) => item.id === profile.host_id)
    const tested = await testProfileInteractive(profile, host)
    if (!tested.ok) {
      if (tested.cancelled) toast.info('已取消创建终端', '未确认主机指纹，终端未创建。')
      return
    }
    const terminal = await api.createTerminal({ profile_id: profile.id })
    toast.success('终端已创建', `${profile.name} · ${host ? `${host.address}:${host.port}` : ''}`)
    await router.push({ path: '/terminals', query: { select: terminal.id } })
  } catch (err) {
    if (err instanceof ApiError && err.status === 409) {
      toast.warning('无法创建终端', err.message)
    } else {
      toast.error('创建终端失败', errorMessage(err))
    }
  } finally {
    opening.value = opening.value.filter((id) => id !== profile.id)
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
  await loadAll()
  if (route.query.new === '1') {
    openCreateHost()
    clearNewQuery()
  }
})
</script>

<template>
  <div class="hosts-view">
    <div class="toolbar hosts-toolbar">
      <div class="toolbar-group hosts-toolbar-left">
        <div class="search-box input-pill-wrap">
          <Search :size="14" class="input-pill-icon" />
          <input
            v-model="search"
            class="input input-pill search-input"
            placeholder="搜索名称、地址或备注…"
            aria-label="搜索主机"
          />
        </div>
        <span class="pill muted">{{ hosts.length }} 台主机</span>
        <span class="pill muted">{{ profiles.length }} 个连接身份</span>
      </div>
      <div class="toolbar-group">
        <button
          type="button"
          class="btn btn-ghost btn-sm"
          aria-label="刷新"
          :disabled="refreshing"
          @click="loadAll(true)"
        >
          <RefreshCw :size="13" :class="{ spin: refreshing }" />
          刷新
        </button>
        <button type="button" class="btn btn-primary btn-sm" @click="openCreateHost">
          <Plus :size="14" /> 添加主机
        </button>
      </div>
    </div>

    <ErrorNote v-if="loadError" :message="loadError" detail="无法获取主机列表。" retryable @retry="loadAll()" />
    <div v-if="profilesError" class="profiles-error">
      <ErrorNote :message="`连接身份列表加载失败：${profilesError}`" retryable @retry="loadAll()" />
    </div>

    <div v-if="loading" class="card">
      <LoadingBlock label="正在加载主机与连接身份…" />
    </div>

    <template v-else-if="!loadError">
      <EmptyState
        v-if="hosts.length === 0"
        title="还没有任何主机"
        description="先添加一个 SSH 目标，再创建连接身份（用户名 + 凭据）。测试连接时会要求确认主机指纹。"
      >
        <template #icon><Server :size="22" /></template>
        <template #action>
          <button type="button" class="btn" @click="openCreateHost">
            <Plus :size="14" /> 添加第一台主机
          </button>
          <RouterLink to="/credentials" class="btn btn-ghost">先创建凭据</RouterLink>
        </template>
      </EmptyState>

      <EmptyState
        v-else-if="filteredHosts.length === 0"
        title="没有匹配的主机"
        description="尝试更换搜索关键词，或清空搜索条件。"
      >
        <template #icon><Search :size="22" /></template>
        <template #action>
          <button type="button" class="btn btn-ghost" @click="search = ''">清空搜索</button>
        </template>
      </EmptyState>

      <div v-else class="host-list">
        <article v-for="host in filteredHosts" :key="host.id" class="host-card card">
          <header class="host-head">
            <div class="host-icon"><Server :size="17" :stroke-width="1.7" /></div>
            <div class="host-title">
              <h2>{{ host.name }}</h2>
              <span class="host-addr mono">{{ host.address }}:{{ host.port }}</span>
            </div>
            <div class="host-tags">
              <span class="pill accent">{{ profilesFor(host.id).length }} 个身份</span>
              <span v-if="host.host_key" class="pill ok"><ShieldCheck :size="10" /> 指纹已记录</span>
              <span v-else class="pill muted"><Fingerprint :size="10" /> 指纹未验证</span>
            </div>
            <div class="host-actions">
              <button type="button" class="btn btn-ghost btn-sm" @click="openEditHost(host)">
                <Pencil :size="12" /> 编辑
              </button>
              <button
                type="button"
                class="btn btn-danger btn-sm"
                :disabled="deletingHost === host.id"
                @click="removeHost(host)"
              >
                <Loader2 v-if="deletingHost === host.id" :size="12" class="spin" />
                <Trash2 v-else :size="12" /> 删除
              </button>
            </div>
          </header>

          <div class="host-meta">
            <div class="fingerprint-line">
              <Fingerprint :size="13" />
              <span class="meta-label">主机指纹</span>
              <code v-if="host.host_key" class="fingerprint-value" :title="host.host_key">{{ host.host_key }}</code>
              <span v-else class="dim">尚未记录，需通过测试连接确认</span>
              <CopyButton v-if="host.host_key" :text="host.host_key" compact />
            </div>
            <div v-if="host.notes" class="notes-line">
              <StickyNote :size="13" />
              <span>{{ host.notes }}</span>
            </div>
            <div class="created-line">
              创建于 {{ formatDateTime(host.created_at) }} · {{ relativeTime(host.created_at) }}
            </div>
          </div>

          <section class="profiles-section">
            <div class="profiles-head">
              <h3><KeyRound :size="14" /> 连接身份</h3>
              <button type="button" class="btn btn-ghost btn-sm" @click="openCreateProfile(host)">
                <Plus :size="12" /> 添加身份
              </button>
            </div>

            <div v-if="profilesFor(host.id).length === 0" class="profiles-empty">
              <p>该主机还没有连接身份。添加用户名与凭据后，即可测试连接并创建终端。</p>
              <div class="profiles-empty-actions">
                <button type="button" class="btn btn-sm" @click="openCreateProfile(host)">
                  <Plus :size="12" /> 添加连接身份
                </button>
                <RouterLink v-if="credentials.length === 0" to="/credentials?new=1" class="btn btn-sm btn-ghost">
                  创建凭据
                </RouterLink>
              </div>
            </div>

            <div v-else class="table-wrap">
              <table class="data-table profiles-table">
                <thead>
                  <tr>
                    <th>身份</th>
                    <th class="col-tertiary">用户名</th>
                    <th>凭据</th>
                    <th class="col-tertiary">初始化</th>
                    <th class="col-secondary">创建时间</th>
                    <th class="cell-actions">操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="profile in profilesFor(host.id)" :key="profile.id">
                    <td>
                      <span class="profile-name">{{ profile.name }}</span>
                      <span class="profile-id mono">{{ shortId(profile.id) }}</span>
                    </td>
                    <td class="mono col-tertiary">{{ profile.username }}</td>
                    <td>
                      <span class="cred-cell">{{ credentialName(profile.credential_id) }}</span>
                      <span class="cred-type">{{ credentialType(profile.credential_id) }}</span>
                    </td>
                    <td class="col-tertiary">
                      <span v-if="profile.init_script" class="pill accent" title="已配置初始化脚本">已配置</span>
                      <span v-else class="dim">—</span>
                    </td>
                    <td class="dim tiny nowrap col-secondary">{{ formatDateTime(profile.created_at) }}</td>
                    <td class="cell-actions">
                      <button
                        type="button"
                        class="btn btn-ghost btn-sm"
                        :disabled="isTesting(profile.id) || isOpening(profile.id)"
                        title="测试连接并核对主机指纹"
                        @click="testProfile(profile)"
                      >
                        <Loader2 v-if="isTesting(profile.id)" :size="11" class="spin" />
                        <PlugZap v-else :size="11" />
                        测试
                      </button>
                      <button
                        type="button"
                        class="btn btn-sm"
                        :disabled="isOpening(profile.id) || isTesting(profile.id)"
                        title="测试连接后创建终端"
                        @click="openTerminal(profile)"
                      >
                        <Loader2 v-if="isOpening(profile.id)" :size="11" class="spin" />
                        <SquareTerminal v-else :size="11" />
                        终端
                      </button>
                      <button type="button" class="btn btn-ghost btn-sm" @click="openEditProfile(profile)">
                        <Pencil :size="11" /> 编辑
                      </button>
                      <button type="button" class="btn btn-danger btn-sm" @click="removeProfile(profile)">
                        <Trash2 :size="11" /> 删除
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </article>
      </div>
    </template>

    <HostDialog
      :open="hostDialogOpen"
      :host="editingHost"
      :pending="hostSaving"
      :error="hostError"
      @close="hostDialogOpen = false"
      @submit="saveHost"
    />

    <ProfileDialog
      :open="profileDialogOpen"
      :host="profileHost"
      :profile="editingProfile"
      :credentials="credentials"
      :pending="profileSaving"
      :error="profileError"
      @close="profileDialogOpen = false"
      @submit="saveProfile"
    />
  </div>
</template>

<style scoped>
.hosts-view {
  min-width: 0;
}

.hosts-toolbar {
  min-height: 40px;
  margin-bottom: 10px;
}

.hosts-toolbar-left {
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

.profiles-error {
  margin-bottom: 10px;
}

.host-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.host-card {
  min-width: 0;
  overflow: hidden;
}

.host-head {
  display: flex;
  align-items: center;
  gap: 8px 12px;
  padding: 12px 14px 10px;
  flex-wrap: wrap;
}

.host-icon {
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

.host-title {
  min-width: 0;
}

.host-title h2 {
  margin: 0;
  font-size: 14.5px;
  font-weight: 700;
  letter-spacing: -0.01em;
  color: var(--text-1);
  overflow-wrap: anywhere;
}

.host-addr {
  display: block;
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--text-2);
  overflow-wrap: anywhere;
}

.host-tags {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-left: 4px;
}

.host-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
  margin-left: auto;
}

.host-meta {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 0 14px 12px 60px;
}

.fingerprint-line,
.notes-line {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  font-size: 11.5px;
  color: var(--text-2);
}

.fingerprint-line svg,
.notes-line svg {
  flex: none;
  color: var(--text-3);
}

.meta-label {
  flex: none;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-3);
}

.fingerprint-value {
  min-width: 0;
  max-width: 560px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--font-mono);
  font-size: 11.5px;
  color: var(--text-2);
}

.notes-line span {
  min-width: 0;
  overflow-wrap: anywhere;
}

.created-line {
  padding-left: 20px;
  font-size: 11.5px;
  color: var(--text-3);
}

.profiles-section {
  border-top: 1px solid var(--line-1);
}

.profiles-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 14px;
  flex-wrap: wrap;
}

.profiles-head h3 {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-3);
}

.profiles-head h3 svg {
  color: var(--text-2);
}

.profiles-empty {
  padding: 4px 14px 14px 60px;
}

.profiles-empty p {
  margin: 0 0 9px;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--text-2);
}

.profiles-empty-actions {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.profiles-table td {
  padding-top: 7px;
  padding-bottom: 7px;
  font-size: 11.5px;
}

.profiles-table .cell-actions .btn + .btn {
  margin-left: 2px;
}

.profile-name {
  display: block;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-1);
  overflow-wrap: anywhere;
}

.profile-id {
  display: block;
  margin-top: 1px;
  font-size: 10px;
  color: var(--text-3);
}

.cred-cell {
  display: block;
  color: var(--text-2);
}

.cred-type {
  display: block;
  margin-top: 1px;
  font-size: 10px;
  color: var(--text-3);
}

@media (max-width: 760px) {
  .host-meta {
    padding-left: 14px;
  }
  .profiles-empty {
    padding-left: 14px;
  }
  .host-title {
    flex: 1 1 140px;
  }
  .host-tags {
    order: 4;
    width: 100%;
    margin-left: 0;
  }
  .host-actions {
    margin-left: auto;
  }
}
</style>
