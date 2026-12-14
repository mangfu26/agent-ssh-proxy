<script setup lang="ts">
import { AlertTriangle, RefreshCw } from 'lucide-vue-next'

withDefaults(
  defineProps<{
    message: string
    detail?: string
    retryable?: boolean
    retryLabel?: string
  }>(),
  { detail: '', retryable: false, retryLabel: '重试' },
)

defineEmits<{ retry: [] }>()
</script>

<template>
  <div class="error-note" role="alert">
    <AlertTriangle :size="17" class="error-icon" />
    <div class="error-body">
      <p class="error-message">{{ message }}</p>
      <p v-if="detail" class="error-detail">{{ detail }}</p>
    </div>
    <button v-if="retryable" type="button" class="btn btn-sm btn-ghost error-retry" @click="$emit('retry')">
      <RefreshCw :size="13" />
      {{ retryLabel }}
    </button>
  </div>
</template>

<style scoped>
.error-note {
  display: flex;
  align-items: flex-start;
  gap: 11px;
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid rgba(251, 113, 133, 0.28);
  background: rgba(251, 113, 133, 0.07);
  color: #fecdd3;
  font-size: 12.5px;
}
.error-icon {
  flex-shrink: 0;
  margin-top: 1px;
  color: var(--danger);
}
.error-body {
  min-width: 0;
  flex: 1;
}
.error-message {
  margin: 0;
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.error-detail {
  margin: 4px 0 0;
  color: rgba(254, 205, 211, 0.7);
  font-size: 11.5px;
  line-height: 1.5;
}
.error-retry {
  flex-shrink: 0;
}
</style>
