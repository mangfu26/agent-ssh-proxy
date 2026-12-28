<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(defineProps<{ label?: string; rows?: number }>(), {
  label: '加载中…',
  rows: 5,
})

const rowCount = computed(() => Math.max(1, Math.floor(props.rows)))
const rowWidths = ['100%', '88%', '94%', '76%', '90%', '82%', '96%']

function rowWidth(index: number): string {
  return rowWidths[index % rowWidths.length]
}
</script>

<template>
  <div class="loading-block" role="status" aria-busy="true" aria-live="polite">
    <span class="sr-only">{{ label }}</span>
    <div class="loading-rows" aria-hidden="true">
      <div v-for="index in rowCount" :key="index" class="skeleton loading-row" :style="{ width: rowWidth(index - 1) }" />
    </div>
  </div>
</template>

<style scoped>
.loading-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 8px 0;
}

.loading-rows {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.loading-row {
  height: 32px;
  border-radius: var(--radius-6);
  background: var(--skeleton-bg);
}
</style>
