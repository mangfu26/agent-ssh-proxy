<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import { X } from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    subtitle?: string
    size?: 'sm' | 'md' | 'lg'
    closeOnBackdrop?: boolean
    busy?: boolean
  }>(),
  { subtitle: '', size: 'md', closeOnBackdrop: true, busy: false },
)

const emit = defineEmits<{ close: [] }>()

const titleId = useId()
const panel = ref<HTMLElement | null>(null)
let previousFocus: HTMLElement | null = null

function close() {
  if (props.busy) return
  emit('close')
}

function onBackdrop(event: MouseEvent) {
  if (!props.closeOnBackdrop || props.busy) return
  if (event.target === event.currentTarget) close()
}

function onKeydown(event: KeyboardEvent) {
  if (!props.open) return
  if (event.key === 'Escape') {
    event.preventDefault()
    if (!props.busy) close()
    return
  }
  if (event.key !== 'Tab' || !panel.value) return
  const focusable = panel.value.querySelectorAll<HTMLElement>(
    'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
  )
  if (focusable.length === 0) {
    // busy 时所有操作可能都被禁用：把焦点留在对话框内
    event.preventDefault()
    panel.value.focus()
    return
  }
  const first = focusable[0]
  const last = focusable[focusable.length - 1]
  if (event.shiftKey && document.activeElement === first) {
    event.preventDefault()
    last.focus()
  } else if (!event.shiftKey && document.activeElement === last) {
    event.preventDefault()
    first.focus()
  }
}

watch(
  () => props.open,
  async (value) => {
    if (value) {
      previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
      document.body.classList.add('modal-open')
      window.addEventListener('keydown', onKeydown)
      await nextTick()
      panel.value?.focus()
    } else {
      document.body.classList.remove('modal-open')
      window.removeEventListener('keydown', onKeydown)
      previousFocus?.focus()
      previousFocus = null
    }
  },
)

onBeforeUnmount(() => {
  document.body.classList.remove('modal-open')
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <Teleport to="body">
    <Transition name="modal">
      <div v-if="open" class="modal-backdrop" @mousedown="onBackdrop">
        <section
          ref="panel"
          class="modal-panel"
          :class="[`size-${size}`, { 'is-busy': busy }]"
          role="dialog"
          aria-modal="true"
          :aria-labelledby="titleId"
          :aria-busy="busy ? 'true' : undefined"
          tabindex="-1"
        >
          <header class="modal-header">
            <div class="modal-heading">
              <h2 :id="titleId">{{ title }}</h2>
              <p v-if="subtitle">{{ subtitle }}</p>
            </div>
            <button
              type="button"
              class="icon-btn icon-btn-sm modal-close"
              aria-label="关闭"
              :disabled="busy"
              @click="close"
            >
              <X :size="15" :stroke-width="1.6" />
            </button>
          </header>
          <div class="modal-body">
            <slot />
          </div>
          <footer v-if="$slots.footer" class="modal-footer">
            <slot name="footer" />
          </footer>
        </section>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 90;
  display: grid;
  place-items: center;
  padding: 20px;
  background: var(--scrim);
  backdrop-filter: blur(3px);
  overflow-y: auto;
}

.modal-panel {
  width: 100%;
  max-width: 400px;
  max-height: calc(100dvh - 40px);
  display: flex;
  flex-direction: column;
  background: var(--dialog-bg);
  border: 1px solid var(--line-1);
  border-radius: var(--radius-18);
  box-shadow: var(--shadow-modal);
  outline: none;
  overflow: hidden;
}

.modal-panel.size-sm {
  max-width: 360px;
}

.modal-panel.size-md,
.modal-panel.size-lg {
  max-width: 400px;
}

.modal-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  padding: 14px 14px 8px 16px;
}

.modal-heading {
  min-width: 0;
}

.modal-header h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 700;
  line-height: 1.35;
  letter-spacing: -0.01em;
  color: var(--text-1);
}

.modal-header p {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.55;
  color: var(--text-2);
}

.modal-close {
  color: var(--text-3);
}

.modal-close:hover:not(:disabled) {
  color: var(--text-1);
}

.modal-body {
  padding: 4px 16px 14px;
  overflow-y: auto;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--text-2);
}

.modal-footer {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 10px 14px;
  border-top: 1px solid var(--line-1);
  background: var(--surface-1);
  border-radius: 0 0 var(--radius-18) var(--radius-18);
}

.modal-enter-active {
  transition: opacity var(--dur-3) var(--ease);
}

.modal-leave-active {
  transition: opacity var(--dur-2) var(--ease);
}

.modal-enter-from,
.modal-leave-to {
  opacity: 0;
}

.modal-enter-active .modal-panel {
  transition:
    opacity var(--dur-3) var(--ease),
    transform var(--dur-3) var(--ease);
}

.modal-leave-active .modal-panel {
  transition:
    opacity var(--dur-2) var(--ease),
    transform var(--dur-2) var(--ease);
}

.modal-enter-from .modal-panel,
.modal-leave-to .modal-panel {
  opacity: 0;
  transform: translateY(8px) scale(0.98);
}

@media (max-width: 560px) {
  .modal-backdrop {
    padding: 12px;
    align-items: end;
    justify-items: center;
  }
  .modal-panel {
    max-height: calc(100dvh - 24px);
  }
  .modal-header {
    padding: 12px 12px 8px 14px;
  }
  .modal-body {
    padding: 4px 14px 12px;
  }
  .modal-footer {
    padding: 10px 12px;
  }
}
</style>
