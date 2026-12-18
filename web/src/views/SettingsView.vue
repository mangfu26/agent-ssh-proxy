<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  Blocks,
  Clock3,
  Database,
  Eye,
  EyeOff,
  Info,
  KeyRound,
  Loader2,
  LogOut,
  Network,
  PlugZap,
  Power,
  RefreshCw,
  RotateCcw,
  Save,
  Server,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  TriangleAlert,
} from 'lucide-vue-next'
import PageHeader from '../components/PageHeader.vue'
import ErrorNote from '../components/ErrorNote.vue'
import LoadingBlock from '../components/LoadingBlock.vue'
import CopyButton from '../components/CopyButton.vue'
import { api } from '../api/endpoints'
import type { AutostartStatus, Settings, SettingsInput } from '../api/types'
import { ApiError, getToken } from '../api/client'
import { forgetToken } from '../lib/auth'
import {
  checkHealth,
  health,
  healthCheckedAt,
  healthError,
  serviceOnline,
  serviceStatusLabel,
} from '../lib/health'
import { useResync, useStreamEvent, streamStatus } from '../lib/realtime'
import { confirmAction } from '../lib/dialogs'
import { errorMessage, toast } from '../lib/toast'

const router = useRouter()

const settings = ref<Settings | null>(null)
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const tokenRevealed = ref(false)
const loggingOut = ref(false)

const token = computed(() => getToken() ?? '')
const maskedToken = '••••••••••••••••••••••••'

const mcpUrl = computed(() => {
  const endpoint = settings.value?.mcp_endpoint || '/mcp'
  if (/^https?:\/\//i.test(endpoint)) return endpoint
  const origin = window.location.origin
  return `${origin}${endpoint.startsWith('/') ? '' : '/'}${endpoint}`
})

const authorizationHeader = computed(() => `Bearer ${token.value}`)
const headersJson = computed(() =>
  JSON.stringify({ Authorization: authorizationHeader.value }, null, 2),
)

const configJson = computed(() =>
  JSON.stringify(
    {
      mcpServers: {
        'agent-ssh-proxy': {
          url: mcpUrl.value,
          headers: {
            Authorization: authorizationHeader.value,
          },
        },
      },
    },
    null,
    2,
  ),
)

const maskedConfigJson = computed(() =>
  JSON.stringify(
    {
      mcpServers: {
        'agent-ssh-proxy': {
          url: mcpUrl.value,
          headers: {
            Authorization: `Bearer ${tokenRevealed.value ? token.value : '••••••••••••'}`,
          },
        },
      },
    },
    null,
    2,
  ),
)

const loginLink = computed(() => {
  if (!token.value) return ''
  return `${window.location.origin}${window.location.pathname}#token=${encodeURIComponent(token.value)}`
})

const online = serviceOnline
const statusLabel = serviceStatusLabel
const statusPillText = computed(() => {
  switch (streamStatus.value) {
    case 'connected':
      if (healthError.value) return '检查失败'
      return health.value ? '在线' : '检测中'
    case 'connecting':
      return '连接中'
    case 'reconnecting':
      return '重连中'
    default:
      return '离线'
  }
})
const healthTime = computed(() =>
  healthCheckedAt.value ? healthCheckedAt.value.toLocaleTimeString('zh-CN', { hour12: false }) : '—',
)

const readOnlyFields = computed(() => {
  const value = settings.value
  return [
    { label: '监听地址', key: 'listen', value: value?.listen ?? '—', icon: Network },
    { label: '数据目录', key: 'data_dir', value: value?.data_dir ?? '—', icon: Database },
    { label: 'MCP 端点', key: 'mcp_endpoint', value: value?.mcp_endpoint ?? '—', icon: PlugZap },
    { label: '服务版本', key: 'version', value: value?.version ?? '—', icon: Server },
  ]
})

type RuntimeSettingsKey = 'idle_timeout_minutes' | 'max_terminals_per_host' | 'task_output_limit_mib'

interface RuntimeField {
  key: RuntimeSettingsKey
  label: string
  min: number
  max: number
  unit: string
  hint: string
}

const runtimeFields: RuntimeField[] = [
  {
    key: 'idle_timeout_minutes',
    label: '空闲回收超时',
    min: 1,
    max: 10080,
    unit: '分钟',
    hint: '终端空闲超过该时长后可能被回收。范围 1–10080 分钟。',
  },
  {
    key: 'max_terminals_per_host',
    label: '每主机终端上限',
    min: 1,
    max: 100,
    unit: '个',
    hint: '单台主机同时存在的终端数量上限。范围 1–100。',
  },
  {
    key: 'task_output_limit_mib',
    label: '单任务输出上限',
    min: 1,
    max: 1024,
    unit: 'MiB',
    hint: '超出后只保留尾部输出并标记截断。范围 1–1024 MiB。',
  },
]

const runtimeForm = ref<Record<RuntimeSettingsKey, string>>({
  idle_timeout_minutes: '',
  max_terminals_per_host: '',
  task_output_limit_mib: '',
})
const runtimeErrors = ref<Partial<Record<RuntimeSettingsKey, string>>>({})
const runtimeSaveError = ref('')
const settingsSaving = ref(false)

function syncRuntimeForm(value: Settings) {
  runtimeForm.value = {
    idle_timeout_minutes: String(value.idle_timeout_minutes),
    max_terminals_per_host: String(value.max_terminals_per_host),
    task_output_limit_mib: String(value.task_output_limit_mib),
  }
  runtimeErrors.value = {}
  runtimeSaveError.value = ''
}

const runtimeDirty = computed(() => {
  const current = settings.value
  if (!current) return false
  return runtimeFields.some(
    (field) => runtimeForm.value[field.key].trim() !== String(current[field.key]),
  )
})

async function saveRuntimeSettings() {
  const current = settings.value
  if (settingsSaving.value || !current) return
  const errors: Partial<Record<RuntimeSettingsKey, string>> = {}
  const patch: SettingsInput = {}
  for (const field of runtimeFields) {
    const raw = runtimeForm.value[field.key].trim()
    if (!raw) {
      errors[field.key] = `请填写${field.label}。`
      continue
    }
    const parsed = Number(raw)
    if (!Number.isInteger(parsed) || parsed < field.min || parsed > field.max) {
      errors[field.key] = `${field.label}必须是 ${field.min}–${field.max} 之间的整数。`
      continue
    }
    if (parsed !== current[field.key]) patch[field.key] = parsed
  }
  runtimeErrors.value = errors
  runtimeSaveError.value = ''
  if (Object.keys(errors).length > 0) {
    toast.warning('运行时设置未保存', '请先修正标红的输入值。')
    return
  }
  if (Object.keys(patch).length === 0) {
    toast.info('没有需要保存的修改', '运行时设置与当前服务端一致。')
    return
  }
  settingsSaving.value = true
  try {
    const updated = await api.updateSettings(patch)
    settings.value = updated
    syncRuntimeForm(updated)
    toast.success('运行时设置已保存', '空闲超时与终端上限立即生效；输出上限对之后提交的任务生效。')
  } catch (err) {
    runtimeSaveError.value = errorMessage(err)
  } finally {
    settingsSaving.value = false
  }
}

const AUTOSTART_MECHANISM_LABELS: Record<string, string> = {
  'windows-run-key': 'Windows 登录时自动启动（注册表 Run 键，隐藏窗口）',
  'macos-launch-agent': 'macOS 登录时自动启动（LaunchAgent）',
  'linux-systemd-user': 'Linux 登录时自动启动（systemd 用户服务）',
  'linux-xdg-autostart': 'Linux 桌面登录时自动启动（XDG autostart）',
}
const LOOPBACK_HOSTS = new Set(['127.0.0.1', '::1', 'localhost'])

function listenHost(listen: string): string {
  const value = listen.trim()
  if (value.startsWith('[')) {
    const end = value.indexOf(']')
    return end > 0 ? value.slice(1, end) : ''
  }
  const firstColon = value.indexOf(':')
  const lastColon = value.lastIndexOf(':')
  if (firstColon === -1) return value
  if (firstColon !== lastColon) return value
  return value.slice(0, firstColon)
}

const autostart = ref<AutostartStatus | null>(null)
const autostartEnabled = ref(false)
const autostartSaving = ref(false)
const autostartLoadError = ref('')

const listenIsLoopback = computed(() => {
  const current = settings.value
  if (!current) return true
  return LOOPBACK_HOSTS.has(listenHost(current.listen).toLowerCase())
})

const autostartMechanismLabel = computed(() => {
  const mechanism = autostart.value?.mechanism
  if (!mechanism) return ''
  return AUTOSTART_MECHANISM_LABELS[mechanism] ?? mechanism
})

const autostartCommand = computed(() => {
  const current = autostart.value
  if (!current) return ''
  return current.command || current.current_command || ''
})

const autostartStateTitle = computed(() => {
  const current = autostart.value
  if (!current) return ''
  if (!current.supported) return '当前环境不支持自启动'
  return current.enabled ? '已开启自启动' : '未开启自启动'
})

const autostartBadge = computed(() => {
  const current = autostart.value
  if (!current) return { text: '', cls: '' }
  if (!current.supported) return { text: '不支持', cls: 'warn' }
  if (current.stale) return { text: '注册已过期', cls: 'warn' }
  if (current.enabled) return { text: '已开启', cls: 'accent' }
  return { text: '未开启', cls: '' }
})

function syncAutostart(value: AutostartStatus | null) {
  autostart.value = value
  autostartEnabled.value = value?.enabled ?? false
}

async function loadAutostart() {
  autostartLoadError.value = ''
  try {
    syncAutostart(await api.autostart())
  } catch (err) {
    autostartLoadError.value = errorMessage(err)
  }
}

function autostartFailure(err: unknown): { title: string; message: string } {
  const code = err instanceof ApiError ? err.code : undefined
  const detail = errorMessage(err)
  if (code === 'autostart_unsupported') {
    return { title: '当前环境不支持自启动', message: autostart.value?.reason?.trim() || detail }
  }
  if (code === 'autostart_transient_executable') {
    return {
      title: '无法开启自启动',
      message: '当前以 go run 临时二进制运行，请用正式构建的二进制启动后再开启',
    }
  }
  return { title: '自启动操作失败', message: detail }
}

async function setAutostart(desired: boolean) {
  if (autostartSaving.value) return
  autostartSaving.value = true
  try {
    const updated = await api.updateAutostart({ enabled: desired })
    syncAutostart(updated)
    if (desired) {
      toast.success('自启动已开启', '下次登录系统时将自动启动本服务。')
    } else {
      toast.success('自启动已关闭', '已移除登录自启动注册。')
    }
  } catch (err) {
    const failure = autostartFailure(err)
    toast.error(failure.title, failure.message)
    autostartEnabled.value = autostart.value?.enabled ?? false
    try {
      syncAutostart(await api.autostart())
    } catch (refreshErr) {
      autostartLoadError.value = errorMessage(refreshErr)
    }
  } finally {
    autostartSaving.value = false
  }
}

function onAutostartToggle(event: Event) {
  const target = event.target
  if (!(target instanceof HTMLInputElement)) return
  void setAutostart(target.checked)
}

function repairAutostart() {
  void setAutostart(true)
}

let eventEpoch = 0
let pendingReload = false
let pendingPreserveDraft = false

async function load(silent = false, preserveDraft = false) {
  if (refreshing.value) {
    pendingReload = true
    if (preserveDraft) pendingPreserveDraft = true
    return
  }
  refreshing.value = true
  if (!silent) loading.value = true
  loadError.value = ''
  autostartLoadError.value = ''
  const epochAtStart = eventEpoch
  try {
    const [settingsResult, autostartResult] = await Promise.allSettled([
      api.settings(),
      api.autostart(),
    ])
    if (settingsResult.status === 'fulfilled') {
      const wasDirty = runtimeDirty.value
      settings.value = settingsResult.value
      if (!preserveDraft || !wasDirty) syncRuntimeForm(settingsResult.value)
    } else {
      loadError.value = errorMessage(settingsResult.reason)
    }
    if (autostartResult.status === 'fulfilled') {
      syncAutostart(autostartResult.value)
    } else {
      autostartLoadError.value = errorMessage(autostartResult.reason)
    }
  } finally {
    loading.value = false
    refreshing.value = false
    if (eventEpoch !== epochAtStart) {
      pendingReload = true
      if (preserveDraft) pendingPreserveDraft = true
    }
    if (pendingReload) {
      pendingReload = false
      const preserve = pendingPreserveDraft
      pendingPreserveDraft = false
      void load(true, preserve)
    }
  }
}

useStreamEvent<Settings>('settings.updated', (payload) => {
  eventEpoch += 1
  const wasDirty = runtimeDirty.value
  settings.value = payload
  if (!wasDirty) syncRuntimeForm(payload)
})
useStreamEvent<AutostartStatus>('autostart.updated', (payload) => {
  eventEpoch += 1
  if (!payload || typeof payload.enabled !== 'boolean') return
  autostartLoadError.value = ''
  syncAutostart(payload)
})
useResync(() => {
  void load(true, true)
})

async function refreshAll() {
  await Promise.allSettled([load(true), checkHealth()])
}

async function logout() {
  const accepted = await confirmAction({
    title: '退出登录',
    message: '确定清除当前标签页中的访问令牌并退出吗？',
    detail: '令牌只保存在本标签页的 sessionStorage，清除后需要重新输入令牌或使用带 token 的访问链接。',
    confirmText: '退出登录',
    danger: true,
  })
  if (!accepted) return
  loggingOut.value = true
  forgetToken()
  toast.info('已退出控制台', '访问令牌已清除。')
  await router.replace('/connect')
  loggingOut.value = false
}

onMounted(async () => {
  await Promise.allSettled([load(), checkHealth()])
})
</script>

<template>
  <div class="settings-view">
    <PageHeader
      eyebrow="Configuration"
      title="设置与接入"
      description="查看服务端设置、调整运行时参数，并获取 MCP 客户端接入所需的信息。"
    >
      <template #actions>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="refreshing" @click="refreshAll">
          <RefreshCw :size="13" :class="{ spin: refreshing }" />
          刷新
        </button>
      </template>
    </PageHeader>

    <ErrorNote v-if="loadError" :message="loadError" detail="无法读取服务设置。" retryable @retry="load()" />

    <div v-if="loading" class="card">
      <LoadingBlock label="正在读取服务设置…" />
    </div>

    <template v-else-if="settings">
      <section class="status-grid">
        <div class="card service-card">
          <div class="service-head">
            <div class="service-icon" :class="{ offline: !online }">
              <Server :size="18" />
            </div>
            <div>
              <h2>服务状态</h2>
              <p>{{ online ? '健康检查通过 · 实时事件流已连接' : statusLabel }}</p>
            </div>
            <span class="status-pill" :class="{ offline: !online }">
              <span class="dot" />
              {{ statusPillText }}
            </span>
          </div>
          <dl class="mini-stats">
            <div>
              <dt>版本</dt>
              <dd class="mono">{{ health?.version || settings.version || '—' }}</dd>
            </div>
            <div>
              <dt>最近检测</dt>
              <dd class="mono">{{ healthTime }}</dd>
            </div>
            <div>
              <dt>MCP 端点</dt>
              <dd class="mono">{{ settings.mcp_endpoint }}</dd>
            </div>
          </dl>
          <p v-if="healthError" class="health-error">{{ healthError }}</p>
          <p v-if="streamStatus === 'reconnecting'" class="health-error">
            实时事件流已中断，正在自动重连…
          </p>
          <p v-else-if="streamStatus === 'connecting'" class="health-error">正在建立实时事件流连接…</p>
        </div>

        <div class="card read-only-card">
          <div class="panel-header">
            <div>
              <h2 class="panel-title"><Settings2 :size="15" /> 服务设置</h2>
              <p class="panel-sub">监听地址、数据目录与版本由启动配置决定，界面不能修改。</p>
            </div>
            <span class="badge"><ShieldCheck :size="10" /> 只读</span>
          </div>
          <div class="settings-grid">
            <div v-for="field in readOnlyFields" :key="field.key" class="setting-row">
              <span class="setting-icon"><component :is="field.icon" :size="13" /></span>
              <div class="setting-body">
                <span class="setting-label">{{ field.label }}</span>
                <code class="setting-value">{{ field.value }}</code>
              </div>
              <CopyButton v-if="field.value !== '—'" :text="field.value" compact />
            </div>
          </div>
        </div>
      </section>

      <section class="card runtime-card">
        <div class="panel-header">
          <div>
            <h2 class="panel-title"><SlidersHorizontal :size="15" /> 运行时设置</h2>
            <p class="panel-sub">这三个参数可在界面调整，保存后立即写回服务端。</p>
          </div>
          <span class="badge accent">可保存</span>
        </div>

        <form class="runtime-body" @submit.prevent="saveRuntimeSettings">
          <div class="runtime-grid">
            <label v-for="field in runtimeFields" :key="field.key" class="field">
              <span class="field-label">{{ field.label }}</span>
              <span class="input-row">
                <input
                  v-model="runtimeForm[field.key]"
                  class="input mono"
                  type="text"
                  inputmode="numeric"
                  :aria-label="field.label"
                />
                <span class="runtime-unit">{{ field.unit }}</span>
              </span>
              <span class="field-hint">{{ field.hint }}</span>
              <span v-if="runtimeErrors[field.key]" class="field-error" role="alert">
                {{ runtimeErrors[field.key] }}
              </span>
            </label>
          </div>

          <ErrorNote
            v-if="runtimeSaveError"
            :message="runtimeSaveError"
            detail="服务端拒绝了本次修改，请按提示调整后重试；当前输入已保留。"
          />

          <p class="runtime-note">
            <Info :size="12" />
            空闲超时与终端上限立即生效，输出上限对之后提交的任务生效。
          </p>

          <div class="runtime-actions">
            <button type="submit" class="btn btn-primary btn-sm" :disabled="settingsSaving || !runtimeDirty">
              <Loader2 v-if="settingsSaving" :size="13" class="spin" />
              <Save v-else :size="13" />
              {{ settingsSaving ? '保存中…' : '保存修改' }}
            </button>
          </div>
        </form>
      </section>

      <section class="card autostart-card">
        <div class="panel-header">
          <div>
            <h2 class="panel-title"><Power :size="15" /> 自启动</h2>
            <p class="panel-sub">控制系统登录时是否自动启动本服务，注册信息由操作系统保存。</p>
          </div>
          <span v-if="autostart" class="badge" :class="autostartBadge.cls">{{ autostartBadge.text }}</span>
        </div>

        <div class="autostart-body">
          <ErrorNote
            v-if="autostartLoadError"
            :message="autostartLoadError"
            detail="无法读取自启动状态。"
            retryable
            @retry="loadAutostart()"
          />

          <LoadingBlock v-else-if="!autostart" label="正在读取自启动状态…" />

          <template v-else>
            <div class="autostart-control">
              <label class="switch" :class="{ disabled: !autostart.supported || autostartSaving }">
                <input
                  v-model="autostartEnabled"
                  class="switch-input"
                  type="checkbox"
                  aria-label="开启自启动"
                  :disabled="!autostart.supported || autostartSaving"
                  @change="onAutostartToggle"
                />
                <span class="switch-track"><span class="switch-thumb" /></span>
              </label>
              <div class="autostart-copy">
                <strong>{{ autostartStateTitle }}</strong>
                <span v-if="autostart.supported && autostartMechanismLabel">
                  {{ autostartMechanismLabel }}
                </span>
                <span v-else-if="!autostart.supported">
                  {{ autostart.reason || '未提供不支持原因' }}
                </span>
              </div>
              <Loader2 v-if="autostartSaving" :size="14" class="spin autostart-spin" />
            </div>

            <div v-if="autostart.stale && autostart.supported" class="notice warn autostart-stale">
              <TriangleAlert :size="15" />
              <div class="autostart-stale-body">
                <strong>自启动注册已过期（二进制位置或启动参数已变化）</strong>
                <button
                  type="button"
                  class="btn btn-sm autostart-fix"
                  :disabled="autostartSaving"
                  @click="repairAutostart"
                >
                  <RotateCcw :size="13" />
                  重新开启以修复
                </button>
              </div>
            </div>

            <div v-if="!listenIsLoopback" class="notice warn">
              <TriangleAlert :size="15" />
              <div>
                <p class="autostart-notice-line">当前监听非回环地址，开启自启动会在每次登录时持久化该网络暴露。</p>
                <p class="autostart-notice-detail">当前监听地址：<code>{{ settings.listen }}</code></p>
              </div>
            </div>

            <div v-if="autostart.mechanism === 'linux-systemd-user'" class="notice info">
              <Info :size="15" />
              <div>
                无登录会话的服务器需额外执行 <code>loginctl enable-linger</code>
                才能开机即启动（可能需管理员权限）
              </div>
            </div>

            <div v-if="autostartCommand" class="field">
              <div class="config-head">
                <span class="field-label">
                  {{ autostart.command ? '已注册命令' : '将注册的命令' }}
                  <span v-if="!autostart.command" class="badge">开启后将注册</span>
                </span>
                <CopyButton :text="autostartCommand" label="复制命令" />
              </div>
              <div class="code-block autostart-command">
                <pre>{{ autostartCommand }}</pre>
              </div>
            </div>
          </template>
        </div>
      </section>

      <section class="card mcp-card">
        <div class="panel-header">
          <div>
            <h2 class="panel-title"><PlugZap :size="15" /> MCP 接入</h2>
            <p class="panel-sub">使用服务端真实地址与当前访问令牌配置 MCP 客户端。</p>
          </div>
          <span class="badge accent">/mcp</span>
        </div>

        <div class="mcp-body">
          <div class="field">
            <span class="field-label">MCP 服务地址</span>
            <div class="copy-row">
              <code class="copy-value">{{ mcpUrl }}</code>
              <CopyButton :text="mcpUrl" label="复制地址" />
            </div>
            <span class="field-hint">地址由当前页面 origin 与服务的 mcp_endpoint 组合得出。</span>
          </div>

          <div class="field">
            <span class="field-label">
              访问令牌
              <span class="badge" :class="tokenRevealed ? 'warn' : ''">
                {{ tokenRevealed ? '已揭示' : '默认隐藏' }}
              </span>
            </span>
            <div class="copy-row token-row">
              <code class="copy-value token-value" :class="{ masked: !tokenRevealed }">
                {{ tokenRevealed ? token : maskedToken }}
              </code>
              <button type="button" class="btn btn-ghost btn-sm" @click="tokenRevealed = !tokenRevealed">
                <EyeOff v-if="tokenRevealed" :size="13" />
                <Eye v-else :size="13" />
                {{ tokenRevealed ? '隐藏' : '点击显示' }}
              </button>
              <CopyButton :text="token" label="复制令牌" />
            </div>
            <span class="field-hint warning-hint">
              <TriangleAlert :size="11" />
              令牌等同于服务访问权限。复制后请勿粘贴到不可信位置，界面不会向其他方发送令牌。
            </span>
          </div>

          <div class="field">
            <span class="field-label">鉴权 Headers</span>
            <div class="code-block headers-block">
              <pre>{{ tokenRevealed ? headersJson : headersJson.replace(token, maskedToken) }}</pre>
            </div>
          </div>

          <div class="field">
            <div class="config-head">
              <span class="field-label">MCP 客户端配置示例</span>
              <div class="config-actions">
                <CopyButton :text="configJson" label="复制配置（含令牌）" />
              </div>
            </div>
            <div class="code-block config-block">
              <pre>{{ maskedConfigJson }}</pre>
            </div>
            <span class="field-hint">
              通用示例：不同 MCP 客户端字段命名可能不同（如 <code>mcpServers</code> / <code>url</code> /
              <code>headers</code>），请按客户端文档调整。复制按钮写入的是真实令牌配置。
            </span>
          </div>

          <div class="login-link-row">
            <div>
              <span class="field-label">快捷登录链接</span>
              <span class="field-hint">打开链接会自动把 <code>#token=…</code> 存入 sessionStorage 并移除 hash。</span>
            </div>
            <div class="copy-row">
              <code class="copy-value">{{ tokenRevealed ? loginLink : loginLink.replace(token, maskedToken) }}</code>
              <CopyButton :text="loginLink" label="复制链接" />
            </div>
          </div>
        </div>
      </section>

      <div class="bottom-grid">
        <section class="card startup-card">
          <div class="panel-header">
            <h2 class="panel-title"><Info :size="15" /> 启动与安全说明</h2>
          </div>
          <ul class="startup-list">
            <li>
              <Network :size="13" />
              <div>
                <strong>监听与数据目录</strong>
                <p>
                  当前监听 <code>{{ settings.listen }}</code>，数据保存在
                  <code>{{ settings.data_dir }}</code>。这些值由服务启动配置决定，修改需调整部署配置并重启。
                </p>
              </div>
            </li>
            <li>
              <Clock3 :size="13" />
              <div>
                <strong>空闲与容量</strong>
                <p>
                  终端空闲 {{ settings.idle_timeout_minutes }} 分钟后可能被回收；每主机最多
                  {{ settings.max_terminals_per_host }} 个终端，达到上限时服务端会拒绝创建。单任务输出上限为
                  {{ settings.task_output_limit_mib }} MiB，超出部分只保留尾部并标记截断。
                </p>
              </div>
            </li>
            <li>
              <ShieldCheck :size="13" />
              <div>
                <strong>同源与令牌</strong>
                <p>
                  API 使用 Bearer 令牌鉴权并校验同源。令牌仅存于本标签页；静态页面本身不需要鉴权，但所有
                  <code>/api</code> 请求都会携带令牌。
                </p>
              </div>
            </li>
            <li>
              <Blocks :size="13" />
              <div>
                <strong>审批能力</strong>
                <p>审批状态为服务端扩展预留，当前 Web 控制台不提供审批操作，避免误以为可在此完成审批。</p>
              </div>
            </li>
          </ul>
          <div class="startup-foot">
            <TriangleAlert :size="12" />
            本页只有「运行时设置」可以保存；监听地址与数据目录由启动配置决定，修改需调整部署配置并重启服务。
          </div>
        </section>

        <section class="card logout-card">
          <div class="panel-header">
            <h2 class="panel-title"><LogOut :size="15" /> 会话与退出</h2>
          </div>
          <div class="logout-body">
            <div class="token-state">
              <KeyRound :size="15" />
              <div>
                <strong>当前标签页已连接</strong>
                <span>令牌保存在 sessionStorage，关闭标签页后自动失效。</span>
              </div>
            </div>
            <p class="logout-hint">退出会清除当前标签页的令牌，并返回连接页面。服务端不会因此失效。</p>
            <button type="button" class="btn btn-danger btn-block" :disabled="loggingOut" @click="logout">
              <Loader2 v-if="loggingOut" :size="14" class="spin" />
              <LogOut v-else :size="14" />
              清除令牌并退出
            </button>
          </div>
        </section>
      </div>
    </template>
  </div>
</template>

<style scoped>
.status-grid {
  display: grid;
  grid-template-columns: minmax(260px, 0.8fr) minmax(0, 1.35fr);
  gap: 14px;
  align-items: stretch;
  margin-bottom: 14px;
}

.service-card {
  padding: 16px 17px;
}
.service-head {
  display: flex;
  align-items: center;
  gap: 11px;
}
.service-icon {
  width: 35px;
  height: 35px;
  display: grid;
  place-items: center;
  border-radius: 9px;
  color: var(--ok);
  background: rgba(52, 211, 153, 0.07);
  border: 1px solid rgba(52, 211, 153, 0.18);
}
.service-icon.offline {
  color: var(--danger);
  background: rgba(251, 113, 133, 0.07);
  border-color: rgba(251, 113, 133, 0.2);
}
.service-head h2 {
  margin: 0;
  font-size: 13px;
  font-weight: 650;
}
.service-head p {
  margin: 3px 0 0;
  font-size: 10.5px;
  color: var(--faint);
}
.status-pill {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 10.5px;
  color: var(--ok);
  padding: 3px 9px;
  border-radius: 999px;
  border: 1px solid rgba(52, 211, 153, 0.22);
  background: rgba(52, 211, 153, 0.06);
}
.status-pill.offline {
  color: var(--danger);
  border-color: rgba(251, 113, 133, 0.24);
  background: rgba(251, 113, 133, 0.06);
}
.status-pill .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
}

.mini-stats {
  display: flex;
  gap: 16px;
  margin: 16px 0 0;
  padding-top: 13px;
  border-top: 1px solid var(--line);
  flex-wrap: wrap;
}
.mini-stats div {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.mini-stats dt {
  font-size: 9.5px;
  color: var(--faint);
}
.mini-stats dd {
  margin: 0;
  font-size: 11px;
  color: var(--muted);
}
.health-error {
  margin: 11px 0 0;
  font-size: 10.5px;
  color: #fda4af;
}

.read-only-card {
  min-width: 0;
}
.settings-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 1px;
  background: var(--line);
  border-radius: 0 0 var(--radius) var(--radius);
  overflow: hidden;
}
.setting-row {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 11px 14px;
  background: #0c141d;
  min-width: 0;
}
.setting-icon {
  width: 25px;
  height: 25px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  border-radius: 7px;
  color: var(--accent);
  background: rgba(34, 211, 238, 0.06);
  border: 1px solid rgba(34, 211, 238, 0.12);
}
.setting-body {
  min-width: 0;
  flex: 1;
}
.setting-label {
  display: block;
  font-size: 9.5px;
  color: var(--faint);
}
.setting-value {
  display: block;
  margin-top: 2px;
  font-family: var(--font-mono);
  font-size: 10.5px;
  color: var(--text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.runtime-card {
  margin-bottom: 14px;
}
.runtime-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 17px;
}
.runtime-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}
.runtime-unit {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--faint);
}
.runtime-note {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  margin: 0;
  font-size: 10.5px;
  line-height: 1.55;
  color: var(--faint);
}
.runtime-note svg {
  flex-shrink: 0;
  margin-top: 1px;
  color: var(--accent);
}
.runtime-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
@media (max-width: 860px) {
  .runtime-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

.autostart-card {
  margin-bottom: 14px;
}
.autostart-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 17px;
}
.autostart-control {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.autostart-copy {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.autostart-copy strong {
  font-size: 12.5px;
  font-weight: 650;
}
.autostart-copy span {
  font-size: 11px;
  color: var(--faint);
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.autostart-spin {
  flex-shrink: 0;
  color: var(--accent);
}
.switch {
  position: relative;
  display: inline-flex;
  flex-shrink: 0;
  width: 40px;
  height: 22px;
}
.switch-input {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  margin: 0;
  opacity: 0;
  cursor: pointer;
  z-index: 1;
}
.switch-track {
  display: flex;
  align-items: center;
  width: 100%;
  height: 100%;
  padding: 2px;
  border-radius: 999px;
  border: 1px solid var(--line-strong);
  background: rgba(139, 161, 182, 0.14);
  transition: background 0.14s ease, border-color 0.14s ease;
}
.switch-thumb {
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: var(--muted);
  transition: transform 0.14s ease, background 0.14s ease;
}
.switch-input:checked + .switch-track {
  background: rgba(34, 211, 238, 0.22);
  border-color: rgba(34, 211, 238, 0.55);
}
.switch-input:checked + .switch-track .switch-thumb {
  transform: translateX(18px);
  background: var(--accent);
}
.switch-input:focus-visible + .switch-track {
  outline: 2px solid rgba(34, 211, 238, 0.65);
  outline-offset: 2px;
}
.switch-input:disabled {
  cursor: not-allowed;
}
.switch-input:disabled + .switch-track {
  opacity: 0.45;
}
.autostart-stale-body {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  flex: 1;
  min-width: 0;
}
.autostart-fix {
  flex-shrink: 0;
  color: #fde68a;
  border-color: rgba(251, 191, 36, 0.4);
  background: rgba(251, 191, 36, 0.1);
}
.autostart-fix:hover:not(:disabled) {
  color: #fef3c7;
  background: rgba(251, 191, 36, 0.18);
  border-color: rgba(251, 191, 36, 0.55);
}
.autostart-notice-line {
  margin: 0;
  line-height: 1.55;
}
.autostart-notice-detail {
  margin: 4px 0 0;
  font-size: 11px;
  color: rgba(253, 230, 138, 0.75);
}
.autostart-notice-detail code,
.autostart-body .notice code {
  font-family: var(--font-mono);
  font-size: 10.5px;
}
.autostart-command {
  max-height: 140px;
}
.autostart-command pre {
  font-size: 10.5px;
}

.mcp-card {
  margin-bottom: 14px;
}
.mcp-body {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 17px;
}
.copy-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.copy-value {
  flex: 1;
  min-width: 160px;
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--text);
  background: rgba(6, 10, 15, 0.55);
  border: 1px solid var(--line);
  border-radius: 8px;
  padding: 8px 11px;
  overflow-wrap: anywhere;
}
.token-value {
  color: var(--accent);
}
.token-value.masked {
  color: var(--faint);
  letter-spacing: 0.12em;
}
.warning-hint {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  color: rgba(251, 191, 36, 0.8);
}
.warning-hint svg {
  flex-shrink: 0;
  margin-top: 2px;
}

.headers-block,
.config-block {
  max-height: 220px;
}
.headers-block pre,
.config-block pre {
  font-size: 10.5px;
}
.config-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 6px;
}
.config-actions {
  display: flex;
  gap: 6px;
}
.login-link-row {
  border-top: 1px solid var(--line);
  padding-top: 14px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.login-link-row code {
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--muted);
  background: rgba(139, 161, 182, 0.08);
  padding: 1px 4px;
  border-radius: 4px;
}
.field-hint code {
  font-family: var(--font-mono);
  font-size: 10px;
}

.bottom-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.5fr) minmax(260px, 0.8fr);
  gap: 14px;
  align-items: start;
}
.startup-list {
  list-style: none;
  margin: 0;
  padding: 14px 17px;
  display: flex;
  flex-direction: column;
  gap: 13px;
}
.startup-list li {
  display: flex;
  gap: 9px;
}
.startup-list svg {
  flex-shrink: 0;
  margin-top: 2px;
  color: var(--accent);
}
.startup-list strong {
  display: block;
  font-size: 11.5px;
  font-weight: 600;
}
.startup-list p {
  margin: 3px 0 0;
  font-size: 10.8px;
  line-height: 1.65;
  color: var(--muted);
}
.startup-list code {
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--accent);
  background: rgba(34, 211, 238, 0.06);
  padding: 1px 4px;
  border-radius: 4px;
  overflow-wrap: anywhere;
}
.startup-foot {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  padding: 10px 17px 14px;
  border-top: 1px solid var(--line);
  font-size: 10px;
  color: var(--faint);
  line-height: 1.55;
}
.startup-foot svg {
  flex-shrink: 0;
  margin-top: 1px;
  color: var(--warn);
}

.logout-body {
  padding: 16px;
}
.token-state {
  display: flex;
  gap: 9px;
  padding: 11px 12px;
  border-radius: 9px;
  border: 1px solid rgba(45, 212, 191, 0.15);
  background: rgba(45, 212, 191, 0.04);
}
.token-state svg {
  flex-shrink: 0;
  color: var(--accent-2);
}
.token-state strong {
  display: block;
  font-size: 11.5px;
  color: var(--text);
}
.token-state span {
  display: block;
  margin-top: 3px;
  font-size: 10px;
  color: var(--faint);
  line-height: 1.55;
}
.logout-hint {
  margin: 13px 0;
  font-size: 10.5px;
  line-height: 1.6;
  color: var(--faint);
}

@media (max-width: 1050px) {
  .status-grid,
  .bottom-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
@media (max-width: 620px) {
  .settings-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
