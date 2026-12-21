<script setup lang="ts">
import { computed } from 'vue'
import { terminalStatusMeta, taskStatusMeta, type Tone } from '../lib/status'
import type { TaskStatus, TerminalStatus } from '../api/types'

const props = withDefaults(
  defineProps<{
    status: string
    kind?: 'task' | 'terminal' | 'generic'
    label?: string
    tone?: Tone
    pulse?: boolean
  }>(),
  { kind: 'generic', pulse: false },
)

const meta = computed(() => {
  if (props.kind === 'task' && props.status in taskStatusMeta) {
    return taskStatusMeta[props.status as TaskStatus]
  }
  if (props.kind === 'terminal' && props.status in terminalStatusMeta) {
    return terminalStatusMeta[props.status as TerminalStatus]
  }
  return { label: props.label ?? props.status, tone: props.tone ?? 'neutral' }
})

const shownLabel = computed(() => props.label ?? meta.value.label)
const alive = computed(() => props.pulse && (meta.value.tone === 'running' || meta.value.tone === 'info'))
</script>

<template>
  <span class="status-badge" :class="[`tone-${meta.tone}`, { 'is-alive': alive }]">
    <span class="status-dot" aria-hidden="true" />
    <span>{{ shownLabel }}</span>
  </span>
</template>

<style scoped>
.status-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 22px;
  padding: 0 8px;
  border-radius: var(--radius-pill);
  border: 1px solid var(--line-1);
  background: var(--surface-2);
  color: var(--text-2);
  font-size: 11px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
}

.status-dot {
  width: 5px;
  height: 5px;
  flex: none;
  border-radius: var(--radius-pill);
  background: currentColor;
}

.tone-neutral {
  color: var(--text-2);
  background: var(--surface-2);
  border-color: var(--line-1);
}

.tone-info {
  color: var(--info);
  background: var(--info-soft);
  border-color: var(--info-line);
}

.tone-ok {
  color: var(--success);
  background: var(--success-soft);
  border-color: var(--success-line);
}

.tone-warn {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent-line);
}

.tone-danger {
  color: var(--danger);
  background: var(--danger-soft);
  border-color: var(--danger-line);
}

.tone-running {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent-line);
}

.tone-muted {
  color: var(--text-3);
  background: var(--surface-2);
  border-color: var(--line-1);
}
</style>
