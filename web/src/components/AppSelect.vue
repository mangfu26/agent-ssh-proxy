<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import type { CSSProperties } from 'vue'
import { Check, ChevronDown } from 'lucide-vue-next'

interface SelectOption {
  value: string | number
  label: string
  disabled?: boolean
  /** 分组标题；同一分组的连续选项渲染在同一 role="group" 内 */
  group?: string
}

interface SelectSegment {
  key: string
  label?: string
  items: { option: SelectOption; index: number }[]
}

const props = withDefaults(
  defineProps<{
    modelValue: string | number
    options: SelectOption[]
    ariaLabel?: string
    ariaLabelledby?: string
    variant?: 'field' | 'compact' | 'bare'
    disabled?: boolean
    placeholder?: string
  }>(),
  { ariaLabel: '', ariaLabelledby: '', variant: 'field', disabled: false, placeholder: '' },
)

const emit = defineEmits<{ 'update:modelValue': [value: string | number] }>()

const baseId = useId()
const listboxId = `${baseId}-listbox`

const triggerEl = ref<HTMLButtonElement | null>(null)
const menuEl = ref<HTMLElement | null>(null)

const open = ref(false)
const activeIndex = ref(-1)
const posReady = ref(false)
const pos = ref({ left: 0, top: 0, minWidth: 0, maxWidth: 0, maxHeight: 280 })

const selectedOption = computed(
  () => props.options.find((option) => option.value === props.modelValue) ?? null,
)
const displayLabel = computed(() => selectedOption.value?.label ?? props.placeholder)

const nameAttrs = computed<Record<string, string>>(() => {
  const attrs: Record<string, string> = {}
  if (props.ariaLabelledby) attrs['aria-labelledby'] = props.ariaLabelledby
  else if (props.ariaLabel) attrs['aria-label'] = props.ariaLabel
  return attrs
})

const segments = computed<SelectSegment[]>(() => {
  const out: SelectSegment[] = []
  props.options.forEach((option, index) => {
    const last = out[out.length - 1]
    if (option.group !== undefined) {
      if (last && last.label === option.group) {
        last.items.push({ option, index })
      } else {
        out.push({ key: `g-${index}`, label: option.group, items: [{ option, index }] })
      }
    } else {
      out.push({ key: `u-${index}`, items: [{ option, index }] })
    }
  })
  return out
})

function optionId(index: number): string {
  return `${baseId}-opt-${index}`
}

function groupLabelId(key: string): string {
  return `${baseId}-grp-${key}`
}

const activeOptionId = computed(() =>
  open.value && activeIndex.value >= 0 ? optionId(activeIndex.value) : undefined,
)

const menuStyle = computed<CSSProperties>(() => ({
  left: `${pos.value.left}px`,
  top: `${pos.value.top}px`,
  minWidth: `${pos.value.minWidth}px`,
  maxWidth: `${pos.value.maxWidth}px`,
  maxHeight: `${pos.value.maxHeight}px`,
  visibility: posReady.value ? 'visible' : 'hidden',
}))

function enabledIndexFrom(start: number, step: 1 | -1): number {
  const list = props.options
  let i = start
  while (i >= 0 && i < list.length) {
    if (!list[i]?.disabled) return i
    i += step
  }
  return -1
}

function firstEnabledIndex(): number {
  return enabledIndexFrom(0, 1)
}

function lastEnabledIndex(): number {
  return enabledIndexFrom(props.options.length - 1, -1)
}

function initialActiveIndex(): number {
  const selected = props.options.findIndex((option) => option.value === props.modelValue && !option.disabled)
  return selected >= 0 ? selected : firstEnabledIndex()
}

function scrollActiveIntoView(): void {
  void nextTick(() => {
    const menu = menuEl.value
    if (!menu) return
    const active = menu.querySelector<HTMLElement>('.as-option.active')
    active?.scrollIntoView({ block: 'nearest' })
  })
}

function viewportMetrics(triggerRect: DOMRect | null): { minWidth: number; maxWidth: number } {
  const vw = window.innerWidth
  const cap = Math.max(120, vw - 16)
  const minWidth = Math.min(triggerRect?.width ?? 0, cap)
  return { minWidth, maxWidth: Math.max(minWidth, Math.min(360, cap)) }
}

function positionMenu(): void {
  const trigger = triggerEl.value
  if (!trigger) return
  const rect = trigger.getBoundingClientRect()
  const vw = window.innerWidth
  const vh = window.innerHeight
  const margin = 8
  const gap = 4
  const { minWidth, maxWidth } = viewportMetrics(rect)
  const measured = menuEl.value?.getBoundingClientRect()
  const width = Math.min(Math.max(rect.width, measured?.width ?? rect.width), maxWidth)
  let left = rect.left
  if (left + width > vw - margin) left = vw - margin - width
  if (left < margin) left = margin

  const naturalHeight = Math.min(measured?.height ?? 0, 280)
  const spaceBelow = vh - rect.bottom - gap - margin
  const spaceAbove = rect.top - gap - margin
  let top: number
  let maxHeight: number
  if (spaceBelow >= naturalHeight || spaceBelow >= spaceAbove) {
    top = rect.bottom + gap
    maxHeight = Math.max(64, Math.min(280, spaceBelow))
  } else {
    maxHeight = Math.max(64, Math.min(280, spaceAbove))
    const height = Math.min(naturalHeight, maxHeight)
    top = Math.max(margin, rect.top - gap - height)
  }
  pos.value = { left, top, minWidth, maxWidth, maxHeight }
  posReady.value = true
}

function onDocPointerDown(event: Event): void {
  const target = event.target
  if (!(target instanceof Node)) return
  if (triggerEl.value?.contains(target) || menuEl.value?.contains(target)) return
  closeMenu()
}

function onWindowResize(): void {
  closeMenu()
}

function onPageScroll(event: Event): void {
  const target = event.target
  if (target instanceof Node && menuEl.value?.contains(target)) return
  closeMenu()
}

function attachListeners(): void {
  document.addEventListener('pointerdown', onDocPointerDown, true)
  window.addEventListener('resize', onWindowResize)
  window.addEventListener('scroll', onPageScroll, true)
}

function detachListeners(): void {
  document.removeEventListener('pointerdown', onDocPointerDown, true)
  window.removeEventListener('resize', onWindowResize)
  window.removeEventListener('scroll', onPageScroll, true)
}

function openMenu(): void {
  if (props.disabled || open.value) return
  const rect = triggerEl.value?.getBoundingClientRect() ?? null
  const { minWidth, maxWidth } = viewportMetrics(rect)
  posReady.value = false
  pos.value = {
    left: rect ? Math.max(8, rect.left) : 8,
    top: rect ? rect.bottom + 4 : 0,
    minWidth,
    maxWidth,
    maxHeight: 280,
  }
  activeIndex.value = initialActiveIndex()
  open.value = true
  attachListeners()
  void nextTick(() => {
    if (!open.value) return
    positionMenu()
    scrollActiveIntoView()
  })
}

function closeMenu(): void {
  open.value = false
  posReady.value = false
  activeIndex.value = -1
  detachListeners()
  resetTypeahead()
}

function toggle(): void {
  if (open.value) closeMenu()
  else openMenu()
}

function choose(option: SelectOption): void {
  if (option.disabled) return
  if (option.value !== props.modelValue) emit('update:modelValue', option.value)
  closeMenu()
  triggerEl.value?.focus()
}

function selectActive(): void {
  const option = props.options[activeIndex.value]
  if (!option || option.disabled) return
  choose(option)
}

function moveActive(step: 1 | -1): void {
  const list = props.options
  if (list.length === 0) return
  const current = activeIndex.value
  if (current < 0) {
    activeIndex.value = step > 0 ? firstEnabledIndex() : lastEnabledIndex()
  } else {
    const next = enabledIndexFrom(current + step, step)
    if (next >= 0) activeIndex.value = next
  }
  scrollActiveIntoView()
}

let typeBuffer = ''
let typeTimer: number | undefined

function resetTypeahead(): void {
  typeBuffer = ''
  if (typeTimer !== undefined) {
    window.clearTimeout(typeTimer)
    typeTimer = undefined
  }
}

function typeahead(char: string): void {
  const list = props.options
  if (list.length === 0) return
  typeBuffer += char.toLowerCase()
  if (typeTimer !== undefined) window.clearTimeout(typeTimer)
  typeTimer = window.setTimeout(() => {
    typeBuffer = ''
    typeTimer = undefined
  }, 500)
  const probe =
    typeBuffer.length > 1 && [...typeBuffer].every((c) => c === typeBuffer[0])
      ? typeBuffer[0] ?? ''
      : typeBuffer
  const total = list.length
  const start = activeIndex.value >= 0 ? activeIndex.value + 1 : 0
  for (let offset = 0; offset < total; offset += 1) {
    const i = (start + offset) % total
    const option = list[i]
    if (option && !option.disabled && option.label.toLowerCase().startsWith(probe)) {
      activeIndex.value = i
      scrollActiveIntoView()
      return
    }
  }
}

function onTriggerKeydown(event: KeyboardEvent): void {
  if (props.disabled) return
  const key = event.key
  if (!open.value) {
    if (key === 'ArrowDown' || key === 'ArrowUp' || key === 'Enter' || key === ' ') {
      event.preventDefault()
      openMenu()
    }
    return
  }
  if (key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    closeMenu()
    return
  }
  if (key === 'Tab') {
    closeMenu()
    return
  }
  if (key === 'ArrowDown') {
    event.preventDefault()
    moveActive(1)
    return
  }
  if (key === 'ArrowUp') {
    event.preventDefault()
    moveActive(-1)
    return
  }
  if (key === 'Home') {
    event.preventDefault()
    activeIndex.value = firstEnabledIndex()
    scrollActiveIntoView()
    return
  }
  if (key === 'End') {
    event.preventDefault()
    activeIndex.value = lastEnabledIndex()
    scrollActiveIntoView()
    return
  }
  if (key === 'Enter' || key === ' ') {
    event.preventDefault()
    selectActive()
    return
  }
  if (key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
    typeahead(key)
  }
}

watch(
  () =>
    props.options
      .map((option) => `${option.value}\u0000${option.label}\u0000${option.group ?? ''}\u0000${option.disabled ? '1' : '0'}`)
      .join('\u0001'),
  () => {
    if (open.value) closeMenu()
  },
)

watch(
  () => props.disabled,
  (value) => {
    if (value) closeMenu()
  },
)

onBeforeUnmount(() => {
  detachListeners()
  resetTypeahead()
})
</script>

<template>
  <span class="app-select" :class="[`variant-${variant}`, { 'is-open': open, 'is-disabled': disabled }]">
    <button
      ref="triggerEl"
      type="button"
      class="as-trigger"
      :disabled="disabled"
      aria-haspopup="listbox"
      :aria-expanded="open ? 'true' : 'false'"
      :aria-controls="open ? listboxId : undefined"
      :aria-activedescendant="activeOptionId"
      v-bind="nameAttrs"
      @click="toggle"
      @keydown="onTriggerKeydown"
    >
      <slot name="trigger" :open="open" :selected="selectedOption" :label="displayLabel">
        <span class="as-label" :class="{ 'is-placeholder': !selectedOption }">{{ displayLabel }}</span>
        <ChevronDown
          class="as-chevron"
          :size="variant === 'compact' ? 11 : 13"
          :stroke-width="2"
          aria-hidden="true"
        />
      </slot>
    </button>
    <Teleport to="body">
      <Transition name="as-pop">
        <div
          v-if="open"
          :id="listboxId"
          ref="menuEl"
          class="as-menu"
          role="listbox"
          v-bind="nameAttrs"
          :style="menuStyle"
        >
          <div
            v-for="segment in segments"
            :key="segment.key"
            class="as-seg"
            :role="segment.label ? 'group' : 'presentation'"
            :aria-labelledby="segment.label ? groupLabelId(segment.key) : undefined"
            @mousedown.prevent
          >
            <div v-if="segment.label" :id="groupLabelId(segment.key)" class="as-group-label">
              {{ segment.label }}
            </div>
            <div
              v-for="item in segment.items"
              :id="optionId(item.index)"
              :key="`${item.index}-${item.option.value}`"
              class="as-option"
              :class="{
                active: item.index === activeIndex,
                selected: item.option.value === modelValue,
                disabled: item.option.disabled,
              }"
              role="option"
              :aria-selected="item.option.value === modelValue ? 'true' : 'false'"
              :aria-disabled="item.option.disabled ? 'true' : undefined"
              @click="choose(item.option)"
            >
              <span class="as-option-label">{{ item.option.label }}</span>
              <Check
                v-if="item.option.value === modelValue"
                class="as-check"
                :size="13"
                :stroke-width="2"
                aria-hidden="true"
              />
            </div>
          </div>
        </div>
      </Transition>
    </Teleport>
  </span>
</template>

<style scoped>
.app-select {
  position: relative;
  display: inline-flex;
  min-width: 0;
  max-width: 100%;
  vertical-align: middle;
}

.variant-field {
  display: flex;
  width: 100%;
}

.as-trigger {
  display: inline-flex;
  align-items: center;
  min-width: 0;
  max-width: 100%;
  outline: none;
}

.variant-field .as-trigger,
.variant-compact .as-trigger {
  justify-content: space-between;
  gap: 6px;
  border: 1px solid var(--line-2);
  border-radius: var(--radius-12);
  background: var(--bg);
  color: var(--text-1);
  font-size: 12.5px;
  line-height: 1;
  text-align: left;
  transition:
    border-color var(--dur-2) var(--ease),
    box-shadow var(--dur-2) var(--ease),
    background-color var(--dur-2) var(--ease),
    color var(--dur-2) var(--ease);
}

.variant-field .as-trigger {
  width: 100%;
  height: 32px;
  padding: 0 10px;
}

.variant-field .as-trigger:hover:not(:disabled),
.variant-compact .as-trigger:hover:not(:disabled) {
  border-color: var(--line-3);
}

.variant-field .as-trigger:focus-visible,
.variant-compact .as-trigger:focus-visible,
.variant-field.is-open .as-trigger,
.variant-compact.is-open .as-trigger {
  outline: none;
  border-color: var(--accent);
  box-shadow: 0 0 0 3px var(--accent-soft);
  background: var(--surface-1);
}

.as-trigger:disabled {
  opacity: 0.48;
  cursor: not-allowed;
}

.variant-compact .as-trigger {
  height: 26px;
  padding: 0 8px 0 10px;
  gap: 4px;
  border-radius: var(--radius-pill);
  font-size: 11px;
  white-space: nowrap;
}

.as-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.as-label.is-placeholder {
  color: var(--text-3);
}

.as-chevron {
  flex: none;
  color: var(--text-3);
  transition: transform var(--dur-2) var(--ease);
}

.app-select.is-open .as-chevron {
  transform: rotate(180deg);
}

/* bare：触发器外观完全交给调用方（如 ColumnFilter），这里只做低优先级重置 */
:where(.variant-bare) .as-trigger {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: auto;
  min-width: 0;
  max-width: 100%;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  line-height: inherit;
  letter-spacing: inherit;
  text-transform: inherit;
  outline: none;
}

/* ---------- 弹层（Teleport 到 body，position: fixed 避免被滚动容器裁剪） ---------- */

.as-menu {
  position: fixed;
  z-index: 100;
  width: max-content;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 4px;
  border: 1px solid var(--line-2);
  border-radius: var(--radius-12);
  background: var(--surface-2);
  box-shadow: var(--shadow-float);
  color: var(--text-1);
}

.as-seg {
  min-width: 0;
}

.as-group-label {
  padding: 5px 8px 3px;
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.as-option {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 30px;
  padding: 0 8px;
  border-radius: var(--radius-8);
  color: var(--text-1);
  font-size: 12px;
  line-height: 1.35;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--dur-1) var(--ease),
    color var(--dur-1) var(--ease);
}

.as-option:not(.disabled):hover {
  background: var(--surface-hover);
}

.as-option.active {
  background: var(--surface-active);
}

.as-option.selected,
.as-option.selected.active {
  background: var(--accent-soft);
  color: var(--accent);
}

.as-option.disabled {
  opacity: 0.48;
  cursor: not-allowed;
}

.as-option-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}

.as-check {
  flex: none;
  color: var(--accent);
}

.as-pop-enter-active {
  transition:
    opacity var(--dur-2) var(--ease),
    transform var(--dur-2) var(--ease);
}

.as-pop-leave-active {
  transition:
    opacity var(--dur-1) var(--ease),
    transform var(--dur-1) var(--ease);
  pointer-events: none;
}

.as-pop-enter-from,
.as-pop-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
