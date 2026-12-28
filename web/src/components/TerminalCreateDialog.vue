<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Info, Loader2, SquareTerminal } from 'lucide-vue-next'
import AppModal from './AppModal.vue'
import AppSelect from './AppSelect.vue'
import type { Host, Profile } from '../api/types'

const props = withDefaults(
  defineProps<{
    open: boolean
    profiles: Profile[]
    hosts: Host[]
    pending?: boolean
    error?: string
  }>(),
  { pending: false, error: '' },
)

const emit = defineEmits<{
  close: []
  submit: [input: { profile_id: string; title?: string }]
}>()

const profileId = ref('')
const title = ref('')
const localError = ref('')

const hostMap = computed(() => new Map(props.hosts.map((host) => [host.id, host])))
const selected = computed(() => props.profiles.find((profile) => profile.id === profileId.value) ?? null)
const selectedHost = computed(() => (selected.value ? hostMap.value.get(selected.value.host_id) ?? null : null))
const groups = computed(() => {
  const map = new Map<string, Profile[]>()
  for (const profile of props.profiles) {
    const list = map.get(profile.host_id) ?? []
    list.push(profile)
    map.set(profile.host_id, list)
  }
  return [...map.entries()].map(([hostId, list]) => ({
    hostId,
    host: hostMap.value.get(hostId) ?? null,
    profiles: list,
  }))
})

const profileOptions = computed(() =>
  groups.value.flatMap((group) =>
    group.profiles.map((profile) => ({
      value: profile.id,
      label: `${profile.name} · ${profile.username}`,
      group: group.host?.name ?? group.hostId,
    })),
  ),
)

function onProfileChange(value: string | number): void {
  profileId.value = String(value)
}

watch(
  () => props.open,
  (open) => {
    if (!open) return
    profileId.value = props.profiles[0]?.id ?? ''
    title.value = ''
    localError.value = ''
  },
)

function submit() {
  if (props.pending) return
  localError.value = ''
  if (!profileId.value) {
    localError.value = '请选择连接身份。如无可用身份，请先到主机页添加。'
    return
  }
  emit('submit', {
    profile_id: profileId.value,
    title: title.value.trim() || undefined,
  })
}
</script>

<template>
  <AppModal
    :open="open"
    title="新建终端"
    subtitle="终端基于连接身份创建；创建前会测试连接，并由您确认主机指纹。"
    size="md"
    :busy="pending"
    @close="emit('close')"
  >
    <form class="form-stack" @submit.prevent="submit">
      <div v-if="profiles.length === 0" class="notice warn">
        <Info :size="15" />
        <div>
          还没有可用的连接身份。请先在
          <RouterLink to="/hosts" @click="emit('close')">主机页面</RouterLink>
          添加连接身份。
        </div>
      </div>

      <template v-else>
        <div class="field">
          <span class="field-label">连接身份 <span class="req">*</span></span>
          <AppSelect
            :model-value="profileId"
            variant="field"
            :options="profileOptions"
            :disabled="pending"
            aria-label="连接身份"
            @update:model-value="onProfileChange"
          />
        </div>

        <div v-if="selected" class="target-preview">
          <div class="preview-icon"><SquareTerminal :size="15" /></div>
          <div class="preview-body">
            <strong class="mono">{{ selectedHost?.address }}:{{ selectedHost?.port }}</strong>
            <span>{{ selected.username }}@{{ selectedHost?.name ?? '未知主机' }} · {{ selected.name }}</span>
            <span class="tiny dim">指纹状态：{{ selectedHost?.host_key ? '已记录，测试时复核' : '未记录，首次连接需确认' }}</span>
          </div>
        </div>

        <label class="field">
          <span class="field-label">终端标题</span>
          <input v-model="title" class="input" placeholder="可选，例如：部署检查" maxlength="120" />
          <span class="field-hint">同一主机最多 10 个终端，具体上限以服务设置显示为准。</span>
        </label>

        <div class="notice info">
          <Info :size="15" />
          <div>
            终端创建后为异步命令执行环境，输出只读展示；本控制台不提供人类交互式终端接管。
          </div>
        </div>
      </template>

      <p v-if="localError || error" class="field-error" role="alert">{{ localError || error }}</p>

      <div class="form-actions">
        <button type="button" class="btn btn-ghost" :disabled="pending" @click="emit('close')">取消</button>
        <button type="submit" class="btn btn-primary" :disabled="pending || profiles.length === 0">
          <Loader2 v-if="pending" :size="14" class="spin" />
          <SquareTerminal v-else :size="14" />
          {{ pending ? '测试并创建…' : '测试并创建终端' }}
        </button>
      </div>
    </form>
  </AppModal>
</template>

<style scoped>
.target-preview {
  display: flex;
  gap: 10px;
  padding: 10px 12px;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
}
.preview-icon {
  width: 28px;
  height: 28px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  border-radius: var(--radius-8);
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid var(--accent-line);
}
.preview-body {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.preview-body strong {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-1);
  overflow-wrap: anywhere;
}
.preview-body span {
  font-size: 11px;
  color: var(--text-2);
  overflow-wrap: anywhere;
}
.preview-body .tiny {
  color: var(--text-3);
}

.form-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  padding-top: 2px;
}
</style>
