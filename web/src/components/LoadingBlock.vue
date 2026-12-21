<script setup lang="ts">
withDefaults(defineProps<{ label?: string; rows?: number }>(), { label: '加载中…', rows: 0 })
</script>

<template>
  <div class="loading-block" role="status" aria-live="polite">
    <span class="spinner" aria-hidden="true" />
    <span>{{ label }}</span>
  </div>
</template>

<style scoped>
.loading-block {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 20px 12px;
  color: var(--text-2);
  font-size: 12px;
}
</style>
