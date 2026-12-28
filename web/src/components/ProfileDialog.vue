<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { KeyRound, Loader2, Save, UserRound } from 'lucide-vue-next'
import AppModal from './AppModal.vue'
import AppSelect from './AppSelect.vue'
import CopyButton from './CopyButton.vue'
import type { Credential, Host, Profile, ProfileInput } from '../api/types'

const props = withDefaults(
  defineProps<{
    open: boolean
    host: Host | null
    profile: Profile | null
    credentials: Credential[]
    pending?: boolean
    error?: string
  }>(),
  { pending: false, error: '' },
)

const emit = defineEmits<{ close: []; submit: [input: ProfileInput] }>()

const name = ref('')
const username = ref('')
const credentialId = ref('')
const initScript = ref('')
const localError = ref('')

const selectedCredential = computed(() =>
  props.credentials.find((credential) => credential.id === credentialId.value),
)

const credentialOptions = computed(() =>
  props.credentials.map((credential) => ({
    value: credential.id,
    label: `${credential.name} · ${credential.type === 'password' ? '密码' : '私钥'}`,
  })),
)

function onCredentialChange(value: string | number): void {
  credentialId.value = String(value)
}

watch(
  () => props.open,
  (open) => {
    if (!open) return
    name.value = props.profile?.name ?? ''
    username.value = props.profile?.username ?? ''
    credentialId.value = props.profile?.credential_id ?? props.credentials[0]?.id ?? ''
    initScript.value = props.profile?.init_script ?? ''
    localError.value = ''
  },
)

function submit() {
  if (props.pending || !props.host) return
  localError.value = ''
  if (!name.value.trim()) {
    localError.value = '请填写连接身份名称。'
    return
  }
  if (!username.value.trim()) {
    localError.value = '请填写 SSH 用户名。'
    return
  }
  if (!credentialId.value) {
    localError.value = '请选择一个凭据；如无可用凭据，请先到「凭据」页创建。'
    return
  }
  emit('submit', {
    name: name.value.trim(),
    host_id: props.host.id,
    username: username.value.trim(),
    credential_id: credentialId.value,
    init_script: initScript.value,
  })
}
</script>

<template>
  <AppModal
    :open="open"
    :title="profile ? '编辑连接身份' : '添加连接身份'"
    :subtitle="host ? `${host.name} · ${host.address}:${host.port}` : ''"
    size="md"
    :busy="pending"
    @close="emit('close')"
  >
    <form class="form-stack" @submit.prevent="submit">
      <div class="form-grid">
        <label class="field">
          <span class="field-label">身份名称 <span class="req">*</span></span>
          <input v-model="name" class="input" placeholder="例如：部署账号" maxlength="120" />
        </label>
        <label class="field">
          <span class="field-label">SSH 用户名 <span class="req">*</span></span>
          <input v-model="username" class="input mono" placeholder="root" autocomplete="off" spellcheck="false" />
        </label>
        <div class="field span-2">
          <span class="field-label">凭据 <span class="req">*</span></span>
          <AppSelect
            :model-value="credentialId"
            variant="field"
            :options="credentialOptions"
            :disabled="pending || credentials.length === 0"
            placeholder="暂无可用凭据"
            aria-label="凭据"
            @update:model-value="onCredentialChange"
          />
          <span class="field-hint">
            凭据在「凭据」页集中管理，编辑连接身份不会修改凭据秘密。
            <RouterLink to="/credentials?new=1">前往创建凭据</RouterLink>
          </span>
        </div>
        <label class="field span-2">
          <span class="field-label">初始化脚本</span>
          <textarea
            v-model="initScript"
            class="textarea code-area"
            rows="4"
            spellcheck="false"
            placeholder="连接建立后自动执行（可选）&#10;例如：cd /srv/app && export LANG=C"
          />
          <span class="field-hint">以服务端约定为准；留空则不执行额外初始化命令。</span>
        </label>
      </div>

      <div v-if="selectedCredential" class="cred-summary">
        <KeyRound :size="14" />
        <span>使用凭据</span>
        <strong>{{ selectedCredential.name }}</strong>
        <span class="badge accent">{{ selectedCredential.type === 'password' ? '密码' : '私钥' }}</span>
        <CopyButton :text="selectedCredential.id" compact />
      </div>

      <div class="notice warn">
        <UserRound :size="15" />
        <div>保存后建议立即测试连接：未知主机指纹必须人工确认，控制台不会自动信任。</div>
      </div>

      <p v-if="localError || error" class="field-error" role="alert">{{ localError || error }}</p>

      <div class="form-actions">
        <button type="button" class="btn btn-ghost" :disabled="pending" @click="emit('close')">取消</button>
        <button type="submit" class="btn btn-primary" :disabled="pending">
          <Loader2 v-if="pending" :size="14" class="spin" />
          <Save v-else :size="14" />
          {{ pending ? '保存中…' : profile ? '保存修改' : '添加身份' }}
        </button>
      </div>
    </form>
  </AppModal>
</template>

<style scoped>
.cred-summary {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  padding: 8px 10px;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
  font-size: 11.5px;
  color: var(--text-2);
}
.cred-summary svg {
  color: var(--accent);
  flex: none;
}
.cred-summary strong {
  color: var(--text-1);
  font-weight: 600;
  overflow-wrap: anywhere;
}
.form-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  padding-top: 2px;
}
</style>
