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
        <ShieldAlert :size="17" :stroke-width="1.7" :class="trustState.changed ? 'icon-danger' : 'icon-warn'" />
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
        <ShieldCheck :size="15" :stroke-width="1.7" />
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
        :class="confirmState?.danger ? 'btn-danger-solid' : 'btn-primary'"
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
  font-size: 13px;
  line-height: 1.65;
  color: var(--text-1);
}

.confirm-detail {
  margin: 10px 0 0;
  padding: 8px 10px;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-2);
}

.trust-target {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  margin-bottom: 10px;
  padding: 10px 12px;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
}

.icon-danger {
  flex-shrink: 0;
  margin-top: 1px;
  color: var(--danger);
}

.icon-warn {
  flex-shrink: 0;
  margin-top: 1px;
  color: var(--accent);
}

.trust-address {
  margin: 0;
  font-family: var(--font-mono);
  font-size: 12px;
  font-weight: 600;
  color: var(--text-1);
  overflow-wrap: anywhere;
}

.trust-profile {
  margin: 4px 0 0;
  font-size: 11.5px;
  color: var(--text-2);
}

.fingerprint-block {
  margin-bottom: 8px;
  padding: 9px 11px;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
}

.fingerprint-block.old {
  border-color: var(--line-1);
  background: var(--surface-2);
}

.fingerprint-label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 6px;
  font-size: 10.5px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-3);
}

.fingerprint-block code {
  display: block;
  font-family: var(--font-mono);
  font-size: 11.5px;
  line-height: 1.6;
  color: var(--text-1);
  overflow-wrap: anywhere;
  user-select: all;
}

.fingerprint-block.old code {
  color: var(--text-2);
}

.trust-warning {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-top: 10px;
  padding: 8px 10px;
  border-radius: var(--radius-12);
  border: 1px solid var(--accent-line);
  background: var(--accent-soft);
  color: var(--text-2);
}

.trust-warning svg {
  flex-shrink: 0;
  margin-top: 2px;
  color: var(--accent);
}

.trust-warning p {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.6;
  color: var(--text-2);
}
</style>
