<script setup lang="ts">
import { computed } from 'vue'
import { ShieldAlert, ShieldCheck } from 'lucide-vue-next'
import AppModal from './AppModal.vue'
import CopyButton from './CopyButton.vue'
import { dialogState, resolveDialog } from '../lib/dialogs'

const open = computed(() => dialogState.value !== null)
const confirmState = computed(() => (dialogState.value?.kind === 'confirm' ? dialogState.value : null))
const trustState = computed(() => (dialogState.value?.kind === 'trust' ? dialogState.value : null))

const title = computed(() => {
  if (confirmState.value) return confirmState.value.title
  if (trustState.value) return trustState.value.changed ? '主机指纹已变更' : '确认主机指纹'
  return ''
})

const subtitle = computed(() => {
  if (confirmState.value) return ''
  if (trustState.value) return '在信任指纹前，请通过独立渠道核对目标主机身份。'
  return ''
})

function close() {
  resolveDialog(false)
}

function accept() {
  resolveDialog(true)
}
</script>

<template>
  <AppModal :open="open" :title="title" :subtitle="subtitle" size="sm" @close="close">
    <template v-if="confirmState">
      <p class="confirm-message">{{ confirmState.message }}</p>
      <p v-if="confirmState.detail" class="confirm-detail">{{ confirmState.detail }}</p>
    </template>

    <template v-else-if="trustState">
      <div class="trust-target">
        <ShieldAlert :size="20" :class="trustState.changed ? 'icon-danger' : 'icon-warn'" />
        <div>
          <p class="trust-address">{{ trustState.address }}</p>
          <p class="trust-profile">连接身份：{{ trustState.profileName }}</p>
        </div>
      </div>

      <div class="fingerprint-block">
        <div class="fingerprint-label">
          <span>{{ trustState.changed ? '服务器新指纹' : '服务器指纹' }}</span>
          <CopyButton :text="trustState.fingerprint" compact />
        </div>
        <code>{{ trustState.fingerprint }}</code>
      </div>

      <div v-if="trustState.changed && trustState.previous" class="fingerprint-block old">
        <div class="fingerprint-label">
          <span>此前记录的指纹</span>
          <CopyButton :text="trustState.previous" compact />
        </div>
        <code>{{ trustState.previous }}</code>
      </div>

      <div class="trust-warning">
        <ShieldCheck :size="16" />
        <p v-if="trustState.changed">
          指纹变化可能意味着主机重装，也可能是中间人攻击。确认无误后再更新信任，控制台不会自动信任。
        </p>
        <p v-else>
          这是首次连接该主机。确认指纹与目标主机一致后再继续；控制台不会自动信任未知主机。
        </p>
      </div>
    </template>

    <template #footer>
      <button type="button" class="btn btn-ghost" @click="close">
        {{ confirmState?.cancelText ?? '取消' }}
      </button>
      <button
        type="button"
        class="btn"
        :class="confirmState?.danger ? 'btn-danger' : 'btn-primary'"
        @click="accept"
      >
        {{ confirmState?.confirmText ?? (trustState?.changed ? '确认更新指纹' : '确认并信任') }}
      </button>
    </template>
  </AppModal>
</template>

<style scoped>
.confirm-message {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.7;
  color: var(--text);
}
.confirm-detail {
  margin: 10px 0 0;
  font-size: 12px;
  line-height: 1.65;
  color: var(--muted);
  padding: 10px 12px;
  border-radius: 8px;
  background: rgba(139, 161, 182, 0.06);
  border: 1px solid var(--line);
}

.trust-target {
  display: flex;
  gap: 11px;
  align-items: flex-start;
  padding: 12px 13px;
  border-radius: 10px;
  border: 1px solid var(--line);
  background: rgba(251, 191, 36, 0.05);
  margin-bottom: 14px;
}
.icon-danger {
  color: var(--danger);
  flex-shrink: 0;
}
.icon-warn {
  color: var(--warn);
  flex-shrink: 0;
}
.trust-address {
  margin: 0;
  font-family: var(--font-mono);
  font-size: 13px;
  font-weight: 600;
  color: var(--text);
  overflow-wrap: anywhere;
}
.trust-profile {
  margin: 4px 0 0;
  font-size: 11.5px;
  color: var(--muted);
}

.fingerprint-block {
  margin-bottom: 10px;
  padding: 11px 12px;
  border-radius: 9px;
  background: rgba(34, 211, 238, 0.05);
  border: 1px solid rgba(34, 211, 238, 0.16);
}
.fingerprint-block.old {
  background: rgba(139, 161, 182, 0.05);
  border-color: var(--line);
}
.fingerprint-label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 10.5px;
  letter-spacing: 0.06em;
  color: var(--muted);
  margin-bottom: 7px;
}
.fingerprint-block code {
  display: block;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.6;
  color: var(--accent);
  overflow-wrap: anywhere;
  user-select: all;
}
.fingerprint-block.old code {
  color: var(--muted);
}

.trust-warning {
  display: flex;
  gap: 9px;
  align-items: flex-start;
  margin-top: 14px;
  color: var(--warn);
}
.trust-warning svg {
  flex-shrink: 0;
  margin-top: 1px;
}
.trust-warning p {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.65;
  color: rgba(252, 211, 77, 0.85);
}
</style>
