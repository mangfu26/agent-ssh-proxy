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
  gap: 6px;
  padding: 3px 9px 3px 8px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.4;
  letter-spacing: 0.01em;
  border: 1px solid transparent;
  white-space: nowrap;
}

.status-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  box-shadow: 0 0 0 2px color-mix(in srgb, currentColor 18%, transparent);
}

.is-alive .status-dot {
  animation: badge-pulse 1.6s ease-out infinite;
}

@keyframes badge-pulse {
  0% {
    box-shadow: 0 0 0 0 color-mix(in srgb, currentColor 45%, transparent);
  }
  70% {
    box-shadow: 0 0 0 5px color-mix(in srgb, currentColor 0%, transparent);
  }
  100% {
    box-shadow: 0 0 0 0 color-mix(in srgb, currentColor 0%, transparent);
  }
}

.tone-neutral {
  color: var(--text);
  background: rgba(139, 161, 182, 0.12);
  border-color: rgba(139, 161, 182, 0.22);
}
.tone-info {
  color: #7dd3fc;
  background: rgba(56, 189, 248, 0.12);
  border-color: rgba(56, 189, 248, 0.24);
}
.tone-ok {
  color: #5eead4;
  background: rgba(45, 212, 191, 0.11);
  border-color: rgba(45, 212, 191, 0.24);
}
.tone-warn {
  color: #fcd34d;
  background: rgba(251, 191, 36, 0.1);
  border-color: rgba(251, 191, 36, 0.26);
}
.tone-danger {
  color: #fda4af;
  background: rgba(251, 113, 133, 0.12);
  border-color: rgba(251, 113, 133, 0.28);
}
.tone-running {
  color: var(--accent);
  background: rgba(34, 211, 238, 0.1);
  border-color: rgba(34, 211, 238, 0.3);
}
.tone-muted {
  color: var(--faint);
  background: rgba(92, 113, 134, 0.1);
  border-color: rgba(92, 113, 134, 0.22);
}
</style>
