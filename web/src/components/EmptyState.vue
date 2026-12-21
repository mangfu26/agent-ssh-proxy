<script setup lang="ts">
import { Inbox } from 'lucide-vue-next'

withDefaults(
  defineProps<{
    title: string
    description?: string
    compact?: boolean
  }>(),
  { description: '', compact: false },
)
</script>

<template>
  <div class="empty-state" :class="{ compact }">
    <div class="empty-icon" aria-hidden="true">
      <slot name="icon">
        <Inbox :size="16" :stroke-width="1.7" />
      </slot>
    </div>
    <h3>{{ title }}</h3>
    <p v-if="description">{{ description }}</p>
    <div v-if="$slots.action" class="empty-action">
      <slot name="action" />
    </div>
  </div>
</template>

<style scoped>
.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 18px 14px;
  text-align: center;
  border-radius: var(--radius-12);
  border: 1px dashed var(--line-2);
  background: var(--bg);
}

.empty-state.compact {
  padding: 12px 10px;
  border-style: solid;
  border-color: var(--line-1);
}

.empty-icon {
  width: 34px;
  height: 34px;
  flex: none;
  display: grid;
  place-items: center;
  margin-bottom: 4px;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-2);
  background: var(--surface-2);
  color: var(--text-3);
}

h3 {
  margin: 0;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-1);
}

p {
  margin: 0;
  max-width: 44ch;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--text-2);
}

.empty-action {
  margin-top: 8px;
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  justify-content: center;
}
</style>
