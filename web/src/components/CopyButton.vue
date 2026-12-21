<script setup lang="ts">
import { ref } from 'vue'
import { Check, Copy } from 'lucide-vue-next'
import { toast } from '../lib/toast'

const props = withDefaults(
  defineProps<{
    text: string
    label?: string
    compact?: boolean
    disabled?: boolean
  }>(),
  { label: '', compact: false, disabled: false },
)

const copied = ref(false)

async function copy() {
  if (!props.text) return
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(props.text)
    } else {
      const area = document.createElement('textarea')
      area.value = props.text
      area.setAttribute('readonly', '')
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.appendChild(area)
      area.select()
      const ok = document.execCommand('copy')
      document.body.removeChild(area)
      if (!ok) throw new Error('copy failed')
    }
    copied.value = true
    window.setTimeout(() => (copied.value = false), 1600)
  } catch {
    toast.error('复制失败', '浏览器不允许访问剪贴板，请手动选择复制。')
  }
}
</script>

<template>
  <button
    type="button"
    class="btn btn-ghost copy-btn"
    :class="{ compact, 'is-copied': copied }"
    :disabled="disabled || !text"
    :title="label || '复制'"
    :aria-label="copied ? '已复制' : label || '复制'"
    @click="copy"
  >
    <Check v-if="copied" :size="13" />
    <Copy v-else :size="13" />
    <span v-if="label && !compact">{{ copied ? '已复制' : label }}</span>
  </button>
</template>

<style scoped>
.copy-btn {
  color: var(--text-2);
}

.copy-btn:hover:not(:disabled) {
  color: var(--text-1);
}

.copy-btn.compact {
  width: 26px;
  height: 26px;
  padding: 0;
  border-radius: var(--radius-pill);
  display: inline-grid;
  place-items: center;
}

.copy-btn.is-copied {
  color: var(--success);
}
</style>
