<script setup lang="ts">
import { AlertCircle, CheckCircle2, Info, TriangleAlert, X } from 'lucide-vue-next'
import { dismissToast, useToasts } from '../lib/toast'

const toasts = useToasts()
const icons = {
  success: CheckCircle2,
  error: AlertCircle,
  warning: TriangleAlert,
  info: Info,
}
</script>

<template>
  <Teleport to="body">
    <div class="toast-stack" aria-live="polite">
      <TransitionGroup name="toast">
        <div v-for="item in toasts" :key="item.id" class="toast" :class="`toast-${item.kind}`">
          <span class="toast-icon-wrap" aria-hidden="true">
            <component :is="icons[item.kind]" :size="12" :stroke-width="1.8" class="toast-icon" />
          </span>
          <div class="toast-body">
            <p class="toast-title">{{ item.title }}</p>
            <p v-if="item.message" class="toast-message">{{ item.message }}</p>
          </div>
          <button
            type="button"
            class="toast-close"
            aria-label="关闭通知"
            title="关闭通知"
            @click="dismissToast(item.id)"
          >
            <X :size="12" :stroke-width="1.8" />
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>

<style scoped>
.toast-stack {
  position: fixed;
  right: 16px;
  bottom: 16px;
  z-index: 120;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 6px;
  width: min(360px, calc(100vw - 32px));
  pointer-events: none;
}

.toast {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  max-width: 100%;
  padding: 7px 8px 7px 7px;
  border-radius: var(--radius-18);
  border: 1px solid var(--line-2);
  background: var(--surface-3);
  box-shadow: var(--shadow-float);
  pointer-events: auto;
}

.toast-icon-wrap {
  width: 20px;
  height: 20px;
  flex: none;
  display: grid;
  place-items: center;
  border-radius: var(--radius-pill);
  background: var(--info-soft);
  color: var(--info);
  margin-top: 1px;
}

.toast-success .toast-icon-wrap {
  background: var(--success-soft);
  color: var(--success);
}

.toast-error .toast-icon-wrap {
  background: var(--danger-soft);
  color: var(--danger);
}

.toast-warning .toast-icon-wrap {
  background: var(--accent-soft);
  color: var(--accent);
}

.toast-info .toast-icon-wrap {
  background: var(--info-soft);
  color: var(--info);
}

.toast-icon {
  flex: none;
}

.toast-body {
  flex: 1;
  min-width: 0;
  padding-top: 1px;
}

.toast-title {
  margin: 0;
  font-size: 12px;
  font-weight: 600;
  line-height: 1.45;
  color: var(--text-1);
}

.toast-message {
  margin: 2px 0 0;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--text-2);
  overflow-wrap: anywhere;
}

.toast-close {
  flex: none;
  width: 24px;
  height: 24px;
  display: inline-grid;
  place-items: center;
  padding: 0;
  border: 0;
  border-radius: var(--radius-pill);
  background: transparent;
  color: var(--text-2);
  cursor: pointer;
  transition:
    background-color var(--dur-2) var(--ease),
    color var(--dur-2) var(--ease),
    transform var(--dur-1) var(--ease);
}

.toast-close:hover {
  background: var(--surface-hover);
  color: var(--text-1);
}

.toast-close:active {
  transform: scale(0.94);
}

.toast-enter-active {
  transition:
    opacity var(--dur-3) var(--ease),
    transform var(--dur-3) var(--ease);
}

.toast-leave-active {
  transition:
    opacity var(--dur-2) var(--ease),
    transform var(--dur-2) var(--ease);
}

.toast-enter-from {
  opacity: 0;
  transform: translateY(10px) scale(0.97);
}

.toast-leave-to {
  opacity: 0;
  transform: translateY(6px);
}

.toast-move {
  transition: transform var(--dur-2) var(--ease);
}
</style>
