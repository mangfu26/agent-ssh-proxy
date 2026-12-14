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
    <div class="empty-icon">
      <slot name="icon">
        <Inbox :size="22" :stroke-width="1.7" />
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
  text-align: center;
  padding: 46px 24px;
  border-radius: var(--radius);
  border: 1px dashed var(--line-strong);
  background: linear-gradient(180deg, rgba(17, 27, 37, 0.55), rgba(11, 17, 24, 0.25));
}

.empty-state.compact {
  padding: 26px 18px;
  border-style: solid;
  border-color: var(--line);
  background: rgba(11, 17, 24, 0.35);
}

.empty-icon {
  width: 46px;
  height: 46px;
  border-radius: 13px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: rgba(34, 211, 238, 0.08);
  border: 1px solid rgba(34, 211, 238, 0.18);
  margin-bottom: 14px;
}

h3 {
  font-size: 14.5px;
  font-weight: 600;
  margin: 0;
}

p {
  margin: 7px 0 0;
  max-width: 52ch;
  font-size: 12.5px;
  color: var(--muted);
  line-height: 1.65;
}

.empty-action {
  margin-top: 17px;
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  justify-content: center;
}
</style>
