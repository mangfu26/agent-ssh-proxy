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
    <AlertTriangle :size="16" :stroke-width="1.7" class="error-icon" />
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
  gap: 8px;
  padding: 8px 10px;
  border-radius: var(--radius-12);
  border: 1px solid var(--danger-line);
  background: var(--danger-soft);
  color: var(--text-2);
  font-size: 12px;
  line-height: 1.55;
}

.error-icon {
  flex-shrink: 0;
  margin-top: 2px;
  color: var(--danger);
}

.error-body {
  flex: 1;
  min-width: 0;
}

.error-message {
  margin: 0;
  color: var(--text-1);
  line-height: 1.55;
  overflow-wrap: anywhere;
}

.error-detail {
  margin: 3px 0 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--text-2);
  overflow-wrap: anywhere;
}

.error-retry {
  flex-shrink: 0;
}
</style>
