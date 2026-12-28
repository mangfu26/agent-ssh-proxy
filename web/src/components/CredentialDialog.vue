<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Eye, EyeOff, FileKey2, KeyRound, Loader2, LockKeyhole, Save, Upload } from 'lucide-vue-next'
import AppModal from './AppModal.vue'
import type { Credential, CredentialInput, CredentialType } from '../api/types'

const props = withDefaults(
  defineProps<{
    open: boolean
    credential: Credential | null
    pending?: boolean
    error?: string
  }>(),
  { pending: false, error: '' },
)

const emit = defineEmits<{ close: []; submit: [input: CredentialInput] }>()

const name = ref('')
const type = ref<CredentialType>('password')
const password = ref('')
const privateKey = ref('')
const passphrase = ref('')
const showPassword = ref(false)
const showPassphrase = ref(false)
const fileLabel = ref('')
const localError = ref('')
const fileInput = ref<HTMLInputElement | null>(null)

const isEdit = computed(() => Boolean(props.credential))
const typeChanged = computed(() => Boolean(props.credential) && props.credential!.type !== type.value)

watch(
  () => props.open,
  (open) => {
    if (!open) return
    name.value = props.credential?.name ?? ''
    type.value = props.credential?.type ?? 'password'
    password.value = ''
    privateKey.value = ''
    passphrase.value = ''
    showPassword.value = false
    showPassphrase.value = false
    fileLabel.value = ''
    localError.value = ''
    if (fileInput.value) fileInput.value.value = ''
  },
)

function selectType(next: CredentialType) {
  if (type.value === next) return
  type.value = next
  localError.value = ''
}

async function onFile(event: Event) {
  const target = event.target as HTMLInputElement
  const file = target.files?.[0]
  if (!file) return
  if (file.size > 1024 * 1024) {
    localError.value = '私钥文件超过 1 MB，请确认文件是否正确。'
    target.value = ''
    return
  }
  try {
    privateKey.value = await file.text()
    fileLabel.value = `${file.name} · ${file.size} B`
    localError.value = ''
  } catch {
    localError.value = '读取私钥文件失败，请改为手动粘贴。'
  }
}

function submit() {
  if (props.pending) return
  localError.value = ''
  if (!name.value.trim()) {
    localError.value = '请填写凭据名称。'
    return
  }

  if (type.value === 'password') {
    if (!password.value) {
      localError.value = isEdit.value && !typeChanged.value ? '' : '请填写密码。'
      if (localError.value) return
    }
  } else {
    if (!privateKey.value.trim()) {
      localError.value = isEdit.value && !typeChanged.value ? '' : '请粘贴或上传私钥内容。'
      if (localError.value) return
    }
  }

  if (isEdit.value && typeChanged.value) {
    const hasNewSecret =
      type.value === 'password' ? Boolean(password.value) : Boolean(privateKey.value.trim())
    if (!hasNewSecret) {
      localError.value = '更改凭据类型时必须提供新的秘密（密码或私钥）。'
      return
    }
  }

  const input: CredentialInput = {
    name: name.value.trim(),
    type: type.value,
  }
  if (type.value === 'password') {
    if (password.value) input.password = password.value
  } else if (privateKey.value.trim()) {
    // A replacement key is always submitted with its passphrase, even when the
    // field is empty: that explicit '' clears a passphrase stored for the old
    // (often encrypted) key. Omitting it would keep the stale passphrase and
    // make the new, unencrypted key fail authentication.
    input.private_key = privateKey.value
    input.passphrase = passphrase.value
  } else if (passphrase.value) {
    // Key unchanged: only send a passphrase when the user typed one.
    input.passphrase = passphrase.value
  }
  emit('submit', input)
}
</script>

<template>
  <AppModal
    :open="open"
    :title="isEdit ? '编辑凭据' : '新建凭据'"
    subtitle="秘密只在上传时传输，服务端不会回传已保存的秘密内容。"
    size="md"
    :busy="pending"
    @close="emit('close')"
  >
    <form class="form-stack" @submit.prevent="submit">
      <label class="field">
        <span class="field-label">凭据名称 <span class="req">*</span></span>
        <input v-model="name" class="input" placeholder="例如：生产机 root 密码" maxlength="120" />
      </label>

      <div class="field">
        <span class="field-label">类型 <span class="req">*</span></span>
        <div class="type-cards">
          <button
            type="button"
            class="type-card"
            :class="{ selected: type === 'password' }"
            :aria-pressed="type === 'password'"
            :disabled="pending"
            @click="selectType('password')"
          >
            <LockKeyhole :size="16" />
            <span>
              <strong>密码</strong>
              <small>使用 SSH 密码认证</small>
            </span>
          </button>
          <button
            type="button"
            class="type-card"
            :class="{ selected: type === 'private_key' }"
            :aria-pressed="type === 'private_key'"
            :disabled="pending"
            @click="selectType('private_key')"
          >
            <FileKey2 :size="16" />
            <span>
              <strong>私钥</strong>
              <small>OpenSSH / PEM 格式私钥</small>
            </span>
          </button>
        </div>
        <span v-if="typeChanged" class="field-hint warn-text">
          类型已从「{{ credential?.type === 'password' ? '密码' : '私钥' }}」切换，必须提供新的秘密。
        </span>
      </div>

      <template v-if="type === 'password'">
        <label class="field">
          <span class="field-label">
            密码
            <span v-if="!isEdit || typeChanged" class="req">*</span>
          </span>
          <div class="input-row">
            <input
              v-model="password"
              class="input"
              :type="showPassword ? 'text' : 'password'"
              autocomplete="new-password"
              spellcheck="false"
              :placeholder="isEdit && !typeChanged ? '留空保持不变' : '输入 SSH 登录密码'"
            />
            <button
              type="button"
              class="icon-btn"
              :aria-label="showPassword ? '隐藏密码' : '显示密码'"
              @click="showPassword = !showPassword"
            >
              <EyeOff v-if="showPassword" :size="14" />
              <Eye v-else :size="14" />
            </button>
          </div>
          <span class="field-hint">密码不会被回显；编辑时留空表示保留原密码。</span>
        </label>
      </template>

      <template v-else>
        <div class="field">
          <span class="field-label">
            私钥内容
            <span v-if="!isEdit || typeChanged" class="req">*</span>
          </span>
          <div class="key-upload">
            <button type="button" class="btn btn-ghost btn-sm" :disabled="pending" @click="fileInput?.click()">
              <Upload :size="13" /> 上传私钥文件
            </button>
            <input
              ref="fileInput"
              type="file"
              class="file-input"
              accept=".pem,.key,.txt,.ppk,.openssh"
              @change="onFile"
            />
            <span v-if="fileLabel" class="file-label mono">{{ fileLabel }}</span>
            <span v-else class="field-hint">支持 PEM / OpenSSH 私钥文本，最大 1 MB。</span>
          </div>
          <textarea
            v-model="privateKey"
            class="textarea code-area key-area"
            rows="6"
            spellcheck="false"
            :placeholder="isEdit && !typeChanged ? '留空保持不变' : '-----BEGIN OPENSSH PRIVATE KEY-----'"
          />
          <span class="field-hint">
            私钥仅在提交时上传；编辑时留空表示保留原私钥。请勿上传带口令的加密私钥却不填写口令。
          </span>
        </div>

        <label class="field">
          <span class="field-label">私钥口令</span>
          <div class="input-row">
            <input
              v-model="passphrase"
              class="input"
              :type="showPassphrase ? 'text' : 'password'"
              autocomplete="new-password"
              spellcheck="false"
              :placeholder="
                isEdit && !typeChanged
                  ? privateKey.trim()
                    ? '新私钥无口令则留空（会清除旧口令）'
                    : '留空保持不变'
                  : '私钥口令（可选）'
              "
            />
            <button
              type="button"
              class="icon-btn"
              :aria-label="showPassphrase ? '隐藏口令' : '显示口令'"
              @click="showPassphrase = !showPassphrase"
            >
              <EyeOff v-if="showPassphrase" :size="14" />
              <Eye v-else :size="14" />
            </button>
          </div>
          <span class="field-hint">
            仅用于解密私钥，不会单独回显。替换私钥时口令留空表示新私钥无口令，会清除旧口令；不替换私钥则留空表示保持原口令。
          </span>
        </label>
      </template>

      <div class="notice">
        <KeyRound :size="15" />
        <div>
          <template v-if="isEdit">
            需要更换秘密时直接输入新值；所有秘密字段留空则保留原值。
          </template>
          <template v-else>
            创建后秘密不可在界面查看，只能整体替换。请确认来源可信。
          </template>
        </div>
      </div>

      <p v-if="localError || error" class="field-error" role="alert">{{ localError || error }}</p>

      <div class="form-actions">
        <button type="button" class="btn btn-ghost" :disabled="pending" @click="emit('close')">取消</button>
        <button type="submit" class="btn btn-primary" :disabled="pending">
          <Loader2 v-if="pending" :size="14" class="spin" />
          <Save v-else :size="14" />
          {{ pending ? '保存中…' : isEdit ? '保存修改' : '创建凭据' }}
        </button>
      </div>
    </form>
  </AppModal>
</template>

<style scoped>
.type-cards {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}
.type-card {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 10px;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-2);
  background: var(--surface-1);
  color: var(--text-2);
  text-align: left;
  transition:
    border-color var(--dur-2) var(--ease),
    background-color var(--dur-2) var(--ease),
    color var(--dur-2) var(--ease),
    transform var(--dur-1) var(--ease);
}
.type-card:hover:not(:disabled) {
  border-color: var(--line-3);
  color: var(--text-1);
}
.type-card:active:not(:disabled) {
  transform: scale(0.97);
}
.type-card:disabled {
  opacity: 0.48;
  cursor: not-allowed;
}
.type-card svg {
  flex-shrink: 0;
}
.type-card span {
  display: flex;
  flex-direction: column;
  line-height: 1.35;
  min-width: 0;
}
.type-card strong {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-1);
}
.type-card small {
  font-size: 10px;
  color: var(--text-3);
  margin-top: 2px;
}
.type-card.selected {
  border-color: var(--accent-line);
  background: var(--accent-soft);
  color: var(--accent);
}
.type-card.selected strong,
.type-card.selected small {
  color: var(--accent);
}

.warn-text {
  color: var(--accent);
}

.key-upload {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.file-input {
  display: none;
}
.file-label {
  font-size: 10.5px;
  color: var(--accent);
  overflow-wrap: anywhere;
}
.key-area {
  min-height: 130px;
}

.form-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  padding-top: 2px;
}
</style>
