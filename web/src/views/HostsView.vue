<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { CSSProperties } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ChevronDown,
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
import { useFitLadder } from '../lib/fit'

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

// 工具条按实测宽度在 L0–L4 间降级（CSS 见下方 [data-level] 规则）
const toolbarRef = ref<HTMLElement | null>(null)
useFitLadder(toolbarRef, { maxLevel: 4 })

// 连接身份浮层：同一时刻只打开一个主机，Teleport 到 body 避免被卡片裁剪
const profilePanelId = 'host-profiles-dialog'
const openProfileHostId = ref<string | null>(null)
const profileTriggerEl = ref<HTMLElement | null>(null)
const profilePanelEl = ref<HTMLElement | null>(null)
const profilePanelReady = ref(false)
const profilePanelPos = ref({ left: 0, top: 0, width: 440, maxHeight: 440 })
const profilePanelStyle = computed<CSSProperties>(() => ({
  left: `${profilePanelPos.value.left}px`,
  top: `${profilePanelPos.value.top}px`,
  width: `${profilePanelPos.value.width}px`,
  maxHeight: `${profilePanelPos.value.maxHeight}px`,
  visibility: profilePanelReady.value ? 'visible' : 'hidden',
}))
const openProfileHost = computed(
  () => hosts.value.find((host) => host.id === openProfileHostId.value) ?? null,
)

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
  if (openProfileHostId.value === payload.id) closeProfiles()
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

function positionProfilePanel(): void {
  const trigger = profileTriggerEl.value
  if (!trigger) return
  const rect = trigger.getBoundingClientRect()
  const vw = window.innerWidth
  const vh = window.innerHeight
  const margin = 8
  const gap = 6
  const maxWidth = Math.max(120, Math.min(460, vw - margin * 2))
  const width = Math.min(Math.max(440, rect.width), maxWidth)
  let left = rect.right - width
  if (left + width > vw - margin) left = vw - margin - width
  if (left < margin) left = margin

  const panel = profilePanelEl.value
  const measured = panel?.getBoundingClientRect().height ?? 0
  const naturalHeight = Math.min(measured || panel?.scrollHeight || 0, 440)
  const spaceBelow = vh - rect.bottom - gap - margin
  const spaceAbove = rect.top - gap - margin
  let top: number
  let maxHeight: number
  if (spaceBelow >= naturalHeight || spaceBelow >= spaceAbove) {
    top = rect.bottom + gap
    maxHeight = Math.max(64, Math.min(440, spaceBelow))
  } else {
    maxHeight = Math.max(64, Math.min(440, spaceAbove))
    const height = Math.min(naturalHeight, maxHeight)
    top = Math.max(margin, rect.top - gap - height)
  }
  profilePanelPos.value = { left, top, width, maxHeight }
  profilePanelReady.value = true
}

function onProfileDocPointerDown(event: Event): void {
  const target = event.target
  if (!(target instanceof Node)) return
  if (profileTriggerEl.value?.contains(target) || profilePanelEl.value?.contains(target)) return
  closeProfiles()
}

function onProfileWindowResize(): void {
  closeProfiles()
}

function onProfilePageScroll(event: Event): void {
  const target = event.target
  if (target instanceof Node && profilePanelEl.value?.contains(target)) return
  closeProfiles()
}

function onProfileKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Escape' || !openProfileHostId.value) return
  event.preventDefault()
  event.stopPropagation()
  closeProfiles(true)
}

function attachProfileListeners(): void {
  document.addEventListener('pointerdown', onProfileDocPointerDown, true)
  window.addEventListener('resize', onProfileWindowResize)
  window.addEventListener('scroll', onProfilePageScroll, true)
  document.addEventListener('keydown', onProfileKeydown, true)
}

function detachProfileListeners(): void {
  document.removeEventListener('pointerdown', onProfileDocPointerDown, true)
  window.removeEventListener('resize', onProfileWindowResize)
  window.removeEventListener('scroll', onProfilePageScroll, true)
  document.removeEventListener('keydown', onProfileKeydown, true)
}

function closeProfiles(restoreFocus = false): void {
  if (!openProfileHostId.value) {
    detachProfileListeners()
    return
  }
  openProfileHostId.value = null
  profilePanelReady.value = false
  detachProfileListeners()
  const trigger = profileTriggerEl.value
  profileTriggerEl.value = null
  if (restoreFocus) trigger?.focus()
}

function toggleProfiles(host: Host, event: MouseEvent): void {
  if (openProfileHostId.value === host.id) {
    closeProfiles(true)
    return
  }
  closeProfiles()
  const trigger = event.currentTarget instanceof HTMLElement ? event.currentTarget : null
  profileTriggerEl.value = trigger
  profilePanelReady.value = false
  if (trigger) {
    // 先用触发器的视口位置初始化尺寸，避免面板沿用上次打开时的宽度测量内容高度
    const rect = trigger.getBoundingClientRect()
    const vw = window.innerWidth
    const maxWidth = Math.max(120, Math.min(460, vw - 16))
    const width = Math.min(Math.max(440, rect.width), maxWidth)
    let left = rect.right - width
    if (left + width > vw - 8) left = vw - 8 - width
    if (left < 8) left = 8
    profilePanelPos.value = { left, top: rect.bottom + 6, width, maxHeight: 440 }
  }
  openProfileHostId.value = host.id
  attachProfileListeners()
  void nextTick(() => {
    if (!openProfileHostId.value) return
    positionProfilePanel()
    // 等定位后的 visibility: visible 落到 DOM 再聚焦面板，隐藏元素无法获得焦点
    void nextTick(() => {
      if (!openProfileHostId.value) return
      profilePanelEl.value?.focus()
    })
  })
}

function profileAdd(host: Host): void {
  closeProfiles()
  openCreateProfile(host)
}

function profileTest(profile: Profile): void {
  closeProfiles()
  void testProfile(profile)
}

function profileTerminal(profile: Profile): void {
  closeProfiles()
  void openTerminal(profile)
}

function profileEdit(profile: Profile): void {
  closeProfiles()
  openEditProfile(profile)
}

function profileRemove(profile: Profile): void {
  closeProfiles()
  void removeProfile(profile)
}

watch(
  () => route.fullPath,
  () => closeProfiles(),
)

watch(
  () => (openProfileHostId.value ? hosts.value.some((host) => host.id === openProfileHostId.value) : true),
  (exists) => {
    if (!exists) closeProfiles()
  },
)

onBeforeUnmount(() => {
  closeProfiles()
  detachProfileListeners()
})

onMounted(async () => {
  await loadAll()
  if (route.query.new === '1') {
    openCreateHost()
    clearNewQuery()
  }
})
</script>

<template>
  <div class="hosts-view" :aria-busy="loading ? 'true' : undefined">
    <div ref="toolbarRef" class="toolbar hosts-toolbar">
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
        <span class="pill muted count-hosts">{{ hosts.length }} 台主机</span>
        <span class="pill muted count-profiles">{{ profiles.length }} 个连接身份</span>
      </div>
      <div class="toolbar-group">
        <button
          type="button"
          class="btn btn-ghost btn-sm refresh-btn"
          aria-label="刷新"
          :disabled="refreshing"
          @click="loadAll(true)"
        >
          <RefreshCw :size="13" :class="{ spin: refreshing }" />
          <span class="refresh-label">刷新</span>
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

    <Transition name="switch" mode="out-in">
      <div v-if="loading" key="skeleton" class="host-skeleton" role="status" aria-busy="true">
        <span class="sr-only">正在加载主机与连接身份…</span>

        <article v-for="n in 3" :key="n" class="card host-card sk-card" aria-hidden="true">
          <header class="host-head">
            <div class="skeleton sk-host-icon" />
            <div class="host-title sk-title">
              <div class="skeleton-line sk-host-name" />
              <div class="skeleton-line sk-host-addr" />
            </div>
            <div class="skeleton sk-trigger" />
            <div class="host-sub">
              <div class="host-tags">
                <div class="skeleton-line sk-tag" />
              </div>
              <div class="host-actions sk-actions">
                <div class="skeleton sk-btn" />
                <div class="skeleton sk-btn sk-btn-sm" />
              </div>
            </div>
          </header>

          <div class="host-meta">
            <div class="sk-meta-line">
              <div class="skeleton-line sk-meta-label" />
              <div class="skeleton-line sk-meta-value" />
            </div>
            <div class="skeleton-line sk-created" />
          </div>
        </article>
      </div>

      <div v-else-if="!loadError" key="content" class="hosts-body">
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
              <button
                type="button"
                class="profile-trigger"
                :class="{ active: openProfileHostId === host.id }"
                aria-haspopup="dialog"
                :aria-expanded="openProfileHostId === host.id ? 'true' : 'false'"
                :aria-controls="openProfileHostId === host.id ? profilePanelId : undefined"
                @click="toggleProfiles(host, $event)"
              >
                <KeyRound :size="11" aria-hidden="true" />
                <span>{{ profilesFor(host.id).length }} 个身份</span>
                <ChevronDown :size="11" :stroke-width="2" aria-hidden="true" class="profile-chevron" />
              </button>
              <div class="host-sub">
                <div class="host-tags">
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
          </article>
        </div>
      </div>
    </Transition>

    <Teleport to="body">
      <section
        v-if="openProfileHost"
        :id="profilePanelId"
        ref="profilePanelEl"
        class="profile-panel"
        role="dialog"
        aria-label="连接身份"
        tabindex="-1"
        :style="profilePanelStyle"
      >
          <header class="profile-panel-head">
            <div class="profile-panel-title">
              <KeyRound :size="13" aria-hidden="true" />
              <span>连接身份 · {{ profilesFor(openProfileHost.id).length }}</span>
            </div>
            <button type="button" class="btn btn-ghost btn-sm" @click="profileAdd(openProfileHost)">
              <Plus :size="12" aria-hidden="true" /> 添加身份
            </button>
          </header>

          <div class="profile-panel-body">
            <div v-if="profilesFor(openProfileHost.id).length === 0" class="profiles-empty">
              <p>还没有连接身份，添加后即可测试连接并创建终端。</p>
              <div class="profiles-empty-actions">
                <button type="button" class="btn btn-sm" @click="profileAdd(openProfileHost)">
                  <Plus :size="12" aria-hidden="true" /> 添加连接身份
                </button>
                <RouterLink
                  v-if="credentials.length === 0"
                  to="/credentials?new=1"
                  class="btn btn-sm btn-ghost"
                  @click="closeProfiles()"
                >
                  创建凭据
                </RouterLink>
              </div>
            </div>

            <ul v-else class="profile-list">
              <li v-for="profile in profilesFor(openProfileHost.id)" :key="profile.id" class="profile-item">
                <div class="profile-item-head">
                  <div class="profile-ident">
                    <span class="profile-name">{{ profile.name }}</span>
                    <span class="profile-id mono">{{ shortId(profile.id) }}</span>
                  </div>
                  <div class="action-group profile-actions">
                    <button
                      type="button"
                      class="btn btn-ghost btn-sm"
                      :disabled="isTesting(profile.id) || isOpening(profile.id)"
                      title="测试连接并核对主机指纹"
                      @click="profileTest(profile)"
                    >
                      <Loader2 v-if="isTesting(profile.id)" :size="11" class="spin" />
                      <PlugZap v-else :size="11" aria-hidden="true" />
                      测试
                    </button>
                    <button
                      type="button"
                      class="btn btn-sm"
                      :disabled="isOpening(profile.id) || isTesting(profile.id)"
                      title="测试连接后创建终端"
                      @click="profileTerminal(profile)"
                    >
                      <Loader2 v-if="isOpening(profile.id)" :size="11" class="spin" />
                      <SquareTerminal v-else :size="11" aria-hidden="true" />
                      终端
                    </button>
                    <button type="button" class="btn btn-ghost btn-sm" @click="profileEdit(profile)">
                      <Pencil :size="11" aria-hidden="true" /> 编辑
                    </button>
                    <button type="button" class="btn btn-danger btn-sm" @click="profileRemove(profile)">
                      <Trash2 :size="11" aria-hidden="true" /> 删除
                    </button>
                  </div>
                </div>
                <div class="profile-fields">
                  <div class="pf-row">
                    <span class="pf-label">用户名</span>
                    <span class="pf-value mono">{{ profile.username }}</span>
                  </div>
                  <div class="pf-row">
                    <span class="pf-label">凭据</span>
                    <span class="pf-value">
                      {{ credentialName(profile.credential_id) }} · {{ credentialType(profile.credential_id) }}
                    </span>
                  </div>
                  <div class="pf-row">
                    <span class="pf-label">初始化</span>
                    <span class="pf-value">
                      <span v-if="profile.init_script" class="pill muted" title="已配置初始化脚本">已配置</span>
                      <span v-else class="dim">-</span>
                    </span>
                  </div>
                  <div class="pf-row">
                    <span class="pf-label">创建时间</span>
                    <span class="pf-value dim">{{ formatDateTime(profile.created_at) }}</span>
                  </div>
                </div>
              </li>
            </ul>
          </div>
      </section>
    </Teleport>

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
  container-type: inline-size;
}

.hosts-toolbar {
  min-height: 40px;
  margin-bottom: 10px;
  flex-wrap: nowrap;
  gap: 8px 10px;
}

.hosts-toolbar .toolbar-group {
  flex-wrap: nowrap;
}

.hosts-toolbar > .toolbar-group:last-child {
  margin-left: auto;
  flex: none;
}

.hosts-toolbar-left {
  flex: 1 1 auto;
  min-width: 0;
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

.refresh-label {
  display: inline;
}

.profiles-error {
  margin-bottom: 10px;
}

/* 骨架 → 内容：新内容淡入 + 上移 4px，旧内容快速淡出 */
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

/* ---------- 工具条实测宽度降级（L0 → L4） ---------- */

.hosts-toolbar[data-level='1'] .hosts-toolbar-left {
  gap: 4px;
}

.hosts-toolbar[data-level='1'] .search-box,
.hosts-toolbar[data-level='2'] .search-box {
  flex-basis: 200px;
  max-width: 240px;
}

.hosts-toolbar[data-level='2'] .count-profiles,
.hosts-toolbar[data-level='3'] .count-profiles,
.hosts-toolbar[data-level='4'] .count-profiles {
  display: none;
}

.hosts-toolbar[data-level='2'] .refresh-label,
.hosts-toolbar[data-level='3'] .refresh-label,
.hosts-toolbar[data-level='4'] .refresh-label {
  display: none;
}

.hosts-toolbar[data-level='2'] .refresh-btn,
.hosts-toolbar[data-level='3'] .refresh-btn,
.hosts-toolbar[data-level='4'] .refresh-btn {
  width: 26px;
  padding: 0;
  gap: 0;
}

.hosts-toolbar[data-level='3'] .count-hosts,
.hosts-toolbar[data-level='4'] .count-hosts {
  display: none;
}

.hosts-toolbar[data-level='3'] .search-box,
.hosts-toolbar[data-level='4'] .search-box {
  flex-basis: 140px;
  max-width: 180px;
  min-width: 120px;
}

.hosts-toolbar[data-level='4'] {
  flex-wrap: wrap;
  row-gap: 6px;
}

.hosts-toolbar[data-level='4'] .hosts-toolbar-left {
  flex: 1 1 160px;
}

.hosts-toolbar[data-level='4'] .search-box {
  flex: 1 1 140px;
  max-width: 320px;
  min-width: 0;
}

/* ---------- 主机卡片（容器宽度响应式网格） ---------- */

.host-list,
.host-skeleton {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 12px;
}

@container (min-width: 760px) {
  .host-list,
  .host-skeleton {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@container (min-width: 1200px) {
  .host-list,
  .host-skeleton {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

.host-card {
  min-width: 0;
  overflow: hidden;
}

.host-head {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 8px 12px;
  padding: 12px 14px 10px;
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

.profile-trigger {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  flex: none;
  height: 22px;
  padding: 0 8px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
  color: var(--text-2);
  font-size: 11px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  transition:
    background-color var(--dur-2) var(--ease),
    border-color var(--dur-2) var(--ease),
    color var(--dur-2) var(--ease);
}

.profile-trigger:hover {
  background: var(--surface-hover);
  border-color: var(--line-3);
  color: var(--text-1);
}

.profile-trigger.active {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent-line);
}

.profile-chevron {
  flex: none;
  color: var(--text-3);
  transition: transform var(--dur-2) var(--ease);
}

.profile-trigger.active .profile-chevron {
  transform: rotate(180deg);
  color: var(--accent);
}

.host-sub {
  grid-column: 1 / -1;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px 8px;
  flex-wrap: wrap;
  min-width: 0;
}

.host-tags {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  min-width: 0;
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
  min-width: 0;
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

/* ---------- 连接身份浮层（Teleport 到 body，避免被卡片裁剪） ---------- */

.profile-panel {
  position: fixed;
  z-index: 100;
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow: hidden;
  border: 1px solid var(--line-2);
  border-radius: var(--radius-16);
  background: var(--surface-2);
  box-shadow: var(--shadow-float);
  color: var(--text-1);
  outline: none;
  animation: profile-pop-in var(--dur-2) var(--ease);
}

@keyframes profile-pop-in {
  from {
    opacity: 0;
    transform: translateY(-4px);
  }
  to {
    opacity: 1;
    transform: none;
  }
}

.profile-panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex: none;
  padding: 8px 10px 8px 12px;
  border-bottom: 1px solid var(--line-1);
}

.profile-panel-title {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-3);
}

.profile-panel-title svg {
  flex: none;
  color: var(--text-2);
}

.profile-panel-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 6px 10px 8px;
}

.profiles-empty {
  padding: 6px 2px 8px;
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

.profile-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
}

.profile-item {
  min-width: 0;
  padding: 9px 2px;
  border-bottom: 1px solid var(--line-1);
}

.profile-item:last-child {
  border-bottom: none;
  padding-bottom: 4px;
}

.profile-item-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 6px 8px;
  flex-wrap: wrap;
  min-width: 0;
}

.profile-ident {
  flex: 1 1 140px;
  min-width: 0;
}

.profile-name {
  display: block;
  font-size: 12.5px;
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

.action-group {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 4px;
}

.profile-actions {
  flex: none;
  max-width: 100%;
}

.profile-fields {
  display: flex;
  flex-direction: column;
  gap: 3px;
  margin-top: 7px;
  min-width: 0;
}

.pf-row {
  display: flex;
  align-items: baseline;
  gap: 7px;
  min-width: 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--text-2);
}

.pf-label {
  flex: none;
  width: 46px;
  font-size: 10.5px;
  font-weight: 600;
  color: var(--text-3);
}

.pf-value {
  min-width: 0;
  overflow-wrap: anywhere;
}

/* ---------- 骨架屏 ---------- */

.sk-host-icon {
  width: 34px;
  height: 34px;
  flex: none;
  border-radius: var(--radius-12);
}

.sk-title {
  min-height: 41px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 7px;
}

.sk-host-name {
  width: 132px;
  height: 14px;
}

.sk-host-addr {
  width: 96px;
  height: 10px;
}

.sk-trigger {
  width: 92px;
  height: 22px;
  border-radius: var(--radius-pill);
}

.sk-tag {
  width: 84px;
  height: 22px;
  border-radius: var(--radius-pill);
}

.sk-actions {
  gap: 4px;
}

.sk-btn {
  width: 62px;
  height: 26px;
  border-radius: var(--radius-pill);
}

.sk-btn-sm {
  width: 54px;
}

.sk-meta-line {
  display: flex;
  align-items: center;
  gap: 7px;
  min-height: 18px;
}

.sk-meta-label {
  width: 48px;
  height: 10px;
}

.sk-meta-value {
  width: 180px;
  height: 11px;
}

.sk-created {
  width: 168px;
  height: 10px;
  margin-left: 20px;
}

/* ---------- 容器查询（按页面自身宽度，不依赖视口断点） ---------- */

@container (max-width: 760px) {
  .host-meta {
    padding-left: 14px;
  }
  .sk-created {
    margin-left: 0;
  }
}
</style>
