<script setup lang="ts">
import { ref, watch } from 'vue'
import { Fingerprint, Loader2, Save, Server } from 'lucide-vue-next'
import AppModal from './AppModal.vue'
import type { Host, HostInput } from '../api/types'

const props = withDefaults(
  defineProps<{
    open: boolean
    host: Host | null
    pending?: boolean
    error?: string
  }>(),
  { pending: false, error: '' },
)

const emit = defineEmits<{ close: []; submit: [input: HostInput] }>()

const name = ref('')
const address = ref('')
const port = ref('22')
const notes = ref('')
const localError = ref('')

watch(
  () => props.open,
  (open) => {
    if (!open) return
    name.value = props.host?.name ?? ''
    address.value = props.host?.address ?? ''
    port.value = String(props.host?.port ?? 22)
    notes.value = props.host?.notes ?? ''
    localError.value = ''
  },
)

function submit() {
  if (props.pending) return
  localError.value = ''
  if (!name.value.trim()) {
    localError.value = '请填写主机名称。'
    return
  }
  if (!address.value.trim()) {
    localError.value = '请填写主机地址（IP 或域名）。'
    return
  }
  const portNumber = Number(port.value)
  if (!Number.isInteger(portNumber) || portNumber < 1 || portNumber > 65535) {
    localError.value = '端口必须是 1–65535 之间的整数。'
    return
  }
  emit('submit', {
    name: name.value.trim(),
    address: address.value.trim(),
    port: portNumber,
    notes: notes.value.trim(),
  })
}
</script>

<template>
  <AppModal
    :open="open"
    :title="host ? '编辑主机' : '添加主机'"
    subtitle="主机只保存连接地址；用户名与凭据在「连接身份」中单独管理。"
    size="md"
    :busy="pending"
    @close="emit('close')"
  >
    <form class="form-stack" @submit.prevent="submit">
      <div class="form-grid host-form-grid">
        <label class="field">
          <span class="field-label">主机名称 <span class="req">*</span></span>
          <input v-model="name" class="input" placeholder="例如：生产 Web 节点" maxlength="120" />
        </label>
        <label class="field">
          <span class="field-label">端口 <span class="req">*</span></span>
          <input v-model="port" class="input mono" inputmode="numeric" placeholder="22" />
        </label>
        <label class="field span-2">
          <span class="field-label">地址 <span class="req">*</span></span>
          <input v-model="address" class="input mono" placeholder="10.0.0.12 或 example.internal" spellcheck="false" />
          <span class="field-hint">支持 IP 或域名，不包含用户名与端口。</span>
        </label>
        <label class="field span-2">
          <span class="field-label">备注</span>
          <textarea v-model="notes" class="textarea" rows="3" placeholder="用途、所属环境等（可选）" />
        </label>
      </div>

      <div v-if="host" class="host-key-row">
        <div class="host-key-head">
          <Fingerprint :size="14" />
          <span>已记录的 SSH 主机指纹</span>
        </div>
        <code>{{ host.host_key || '尚未记录，首次测试连接并确认后会写入' }}</code>
        <p>指纹由测试连接自动记录，不能在此手动编辑；指纹变更会要求重新确认。</p>
      </div>

      <div v-else class="notice info">
        <Server :size="15" />
        <div>保存后请在主机卡片里添加连接身份，并通过测试连接确认 SSH 主机指纹。</div>
      </div>

      <p v-if="localError || error" class="field-error" role="alert">{{ localError || error }}</p>

      <div class="form-actions">
        <button type="button" class="btn btn-ghost" :disabled="pending" @click="emit('close')">取消</button>
        <button type="submit" class="btn btn-primary" :disabled="pending">
          <Loader2 v-if="pending" :size="14" class="spin" />
          <Save v-else :size="14" />
          {{ pending ? '保存中…' : host ? '保存修改' : '创建主机' }}
        </button>
      </div>
    </form>
  </AppModal>
</template>

<style scoped>
.host-form-grid {
  grid-template-columns: minmax(0, 1fr) 92px;
}
.host-key-row {
  padding: 10px 12px;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
}
.host-key-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-2);
  margin-bottom: 6px;
}
.host-key-head svg {
  color: var(--accent);
}
.host-key-row code {
  display: block;
  font-family: var(--font-mono);
  font-size: 11px;
  line-height: 1.55;
  color: var(--text-1);
  overflow-wrap: anywhere;
}
.host-key-row p {
  margin: 6px 0 0;
  font-size: 10.5px;
  color: var(--text-3);
  line-height: 1.55;
}

.form-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  padding-top: 2px;
}

@media (max-width: 560px) {
  .host-form-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .host-form-grid .span-2 {
    grid-column: auto;
  }
}
</style>
