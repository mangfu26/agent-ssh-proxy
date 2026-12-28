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
    <div class="empty-body">
      <h3>{{ title }}</h3>
      <p v-if="description">{{ description }}</p>
    </div>
    <div v-if="$slots.action" class="empty-action">
      <slot name="action" />
    </div>
  </div>
</template>

<style scoped>
.empty-state {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
  text-align: left;
}

.empty-state.compact {
  gap: 8px;
  padding: 8px 10px;
}

.empty-icon {
  width: 34px;
  height: 34px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: var(--radius-12);
  border: 1px solid var(--line-1);
  background: var(--surface-1);
  color: var(--text-3);
}

.empty-state.compact .empty-icon {
  width: 28px;
  height: 28px;
  border-radius: var(--radius-8);
}

.empty-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

h3 {
  margin: 0;
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.4;
  color: var(--text-1);
  overflow-wrap: anywhere;
}

p {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--text-2);
  overflow-wrap: anywhere;
}

.empty-action {
  flex: none;
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  justify-content: flex-end;
}

@media (max-width: 520px) {
  .empty-state {
    flex-wrap: wrap;
  }
  .empty-action {
    flex-basis: 100%;
    justify-content: flex-start;
    padding-left: 42px;
  }
  .empty-state.compact .empty-action {
    padding-left: 36px;
  }
}
</style>
