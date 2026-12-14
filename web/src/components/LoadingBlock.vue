<script setup lang="ts">
import { Loader2 } from 'lucide-vue-next'

withDefaults(defineProps<{ label?: string; rows?: number }>(), { label: '加载中…', rows: 0 })
</script>

<template>
  <div class="loading-block" role="status" aria-live="polite">
    <Loader2 class="spin" :size="17" />
    <span>{{ label }}</span>
  </div>
</template>

<style scoped>
.loading-block {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 34px 16px;
  color: var(--muted);
  font-size: 12.5px;
}
</style>
