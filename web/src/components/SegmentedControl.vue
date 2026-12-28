<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

interface SegmentedOption {
  value: string
  label: string
}

const props = withDefaults(
  defineProps<{
    modelValue: string
    options: SegmentedOption[]
    ariaLabel: string
    size?: 'sm' | 'md'
  }>(),
  { size: 'md' },
)

const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

interface IndicatorRect {
  x: number
  y: number
  width: number
  height: number
}

const root = ref<HTMLElement | null>(null)
const ready = ref(false)
const rect = ref<IndicatorRect>({ x: 0, y: 0, width: 0, height: 0 })
let resizeObserver: ResizeObserver | null = null

const activeIndex = computed(() => props.options.findIndex((item) => item.value === props.modelValue))

const indicatorStyle = computed(() => ({
  width: `${rect.value.width}px`,
  height: `${rect.value.height}px`,
  transform: `translate(${rect.value.x}px, ${rect.value.y}px)`,
  opacity: ready.value ? '1' : '0',
}))

function measure(): void {
  const container = root.value
  if (!container) return
  const index = activeIndex.value
  const buttons = container.querySelectorAll<HTMLButtonElement>('.seg-btn')
  const target = index >= 0 ? buttons[index] : undefined
  if (!target) {
    ready.value = false
    return
  }
  rect.value = {
    x: target.offsetLeft,
    y: target.offsetTop,
    width: target.offsetWidth,
    height: target.offsetHeight,
  }
  ready.value = true
}

function select(value: string): void {
  if (value !== props.modelValue) emit('update:modelValue', value)
}

onMounted(() => {
  measure()
  void nextTick(measure)
  if (typeof ResizeObserver !== 'undefined' && root.value) {
    resizeObserver = new ResizeObserver(() => measure())
    resizeObserver.observe(root.value)
  }
  if (typeof document !== 'undefined' && document.fonts) {
    void document.fonts.ready.then(() => measure())
  }
})

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  resizeObserver = null
})

// 选中项变化或选项变化后重新对齐指示块（字重/内容不变，直接用按钮当前几何）
watch(
  () => props.modelValue,
  () => {
    void nextTick(measure)
  },
)
watch(
  () => props.options.map((item) => `${item.value}\u0000${item.label}`).join('\u0001'),
  () => {
    void nextTick(measure)
  },
)
</script>

<template>
  <div
    ref="root"
    class="segmented seg-control"
    :class="[`size-${size}`, { 'is-ready': ready }]"
    role="group"
    :aria-label="ariaLabel"
  >
    <span class="seg-indicator" :style="indicatorStyle" aria-hidden="true" />
    <button
      v-for="option in options"
      :key="option.value"
      type="button"
      class="seg-btn"
      :class="{ 'is-active': option.value === modelValue }"
      :aria-pressed="option.value === modelValue"
      @click="select(option.value)"
    >
      {{ option.label }}
    </button>
  </div>
</template>

<style scoped>
.seg-control {
  position: relative;
}

.seg-indicator {
  position: absolute;
  left: 0;
  top: 0;
  z-index: 0;
  border-radius: var(--radius-pill);
  background: var(--segment-active-bg);
  box-shadow: var(--segment-active-shadow);
  pointer-events: none;
  opacity: 0;
}

.seg-control.is-ready .seg-indicator {
  transition:
    transform var(--dur-2) var(--ease),
    width var(--dur-2) var(--ease),
    height var(--dur-2) var(--ease);
}

.seg-control .seg-btn {
  background: transparent;
  box-shadow: none;
}

.seg-control .seg-btn.is-active,
.seg-control .seg-btn[aria-pressed="true"] {
  background: transparent;
  box-shadow: none;
  color: var(--text-1);
}

.seg-control.size-sm .seg-btn {
  height: 22px;
  padding: 0 8px;
  font-size: 11px;
}
</style>
