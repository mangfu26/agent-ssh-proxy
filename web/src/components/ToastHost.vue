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
          <component :is="icons[item.kind]" :size="17" class="toast-icon" />
          <div class="toast-body">
            <p class="toast-title">{{ item.title }}</p>
            <p v-if="item.message" class="toast-message">{{ item.message }}</p>
          </div>
          <button type="button" class="toast-close" aria-label="关闭通知" @click="dismissToast(item.id)">
            <X :size="13" />
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>

<style scoped>
.toast-stack {
  position: fixed;
  top: 16px;
  right: 16px;
  z-index: 120;
  display: flex;
  flex-direction: column;
  gap: 9px;
  width: min(380px, calc(100vw - 32px));
  pointer-events: none;
}

.toast {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 12px 12px 12px 13px;
  border-radius: 11px;
  background: rgba(13, 21, 30, 0.97);
  border: 1px solid var(--line-strong);
  box-shadow: 0 18px 38px -18px rgba(0, 0, 0, 0.9);
  backdrop-filter: blur(10px);
  pointer-events: auto;
}

.toast-icon {
  flex-shrink: 0;
  margin-top: 1px;
}
.toast-success .toast-icon {
  color: var(--ok);
}
.toast-error .toast-icon {
  color: var(--danger);
}
.toast-warning .toast-icon {
  color: var(--warn);
}
.toast-info .toast-icon {
  color: var(--accent);
}

.toast-body {
  flex: 1;
  min-width: 0;
}
.toast-title {
  margin: 0;
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.5;
  color: var(--text);
}
.toast-message {
  margin: 3px 0 0;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--muted);
  overflow-wrap: anywhere;
}
.toast-close {
  flex-shrink: 0;
  border: none;
  background: none;
  color: var(--faint);
  padding: 2px;
  border-radius: 5px;
  cursor: pointer;
}
.toast-close:hover {
  color: var(--text);
}

.toast-enter-active,
.toast-leave-active {
  transition: all 0.22s ease;
}
.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateX(14px);
}
.toast-move {
  transition: transform 0.22s ease;
}
</style>
