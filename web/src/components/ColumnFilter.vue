<script setup lang="ts">
import { computed } from 'vue'
import { ChevronDown } from 'lucide-vue-next'
import AppSelect from './AppSelect.vue'

interface ColumnFilterOption {
  value: string
  label: string
}

const props = withDefaults(
  defineProps<{
    modelValue: string
    options: ColumnFilterOption[]
    /** 列显示名，如「状态」 */
    label: string
    /** 可访问名称，如「按状态筛选」 */
    ariaLabel: string
    /** 默认（未筛选）选项文案，如「全部状态」；省略时用「全部{label}」 */
    allLabel?: string
  }>(),
  { allLabel: '' },
)

const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const allText = computed(() => props.allLabel || `全部${props.label}`)
const selectedLabel = computed(
  () => props.options.find((option) => option.value === props.modelValue)?.label ?? '',
)
const active = computed(() => props.modelValue !== '' && selectedLabel.value !== '')
const selectOptions = computed(() => [
  { value: '', label: allText.value },
  ...props.options.map((option) => ({ value: option.value, label: option.label })),
])

function onUpdate(value: string | number): void {
  emit('update:modelValue', String(value))
}
</script>

<template>
  <span
    class="col-filter"
    :class="{ active }"
    :title="active ? `${ariaLabel}：${selectedLabel}` : ariaLabel"
    @click.stop
  >
    <AppSelect
      variant="bare"
      :model-value="modelValue"
      :options="selectOptions"
      :aria-label="ariaLabel"
      @update:model-value="onUpdate"
    >
      <template #trigger>
        <span v-if="active" class="cf-dot" aria-hidden="true" />
        <span class="cf-text">
          {{ label }}<template v-if="active"> · {{ selectedLabel }}</template>
        </span>
        <ChevronDown class="cf-chevron" :size="10" :stroke-width="2" aria-hidden="true" />
      </template>
    </AppSelect>
  </span>
</template>

<style scoped>
.col-filter {
  display: inline-flex;
  align-items: center;
  max-width: 100%;
  min-width: 0;
  margin: -4px 0 -4px -6px;
  vertical-align: middle;
}

.col-filter :deep(.as-trigger) {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  max-width: 100%;
  min-width: 0;
  padding: 0 6px;
  border-radius: var(--radius-pill);
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-3);
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--dur-2) var(--ease),
    border-color var(--dur-2) var(--ease),
    color var(--dur-2) var(--ease);
}

.col-filter :deep(.as-trigger:hover:not(:disabled)) {
  background: var(--surface-hover);
  color: var(--text-2);
}

.col-filter :deep(.as-trigger:focus-visible) {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}

.col-filter.active :deep(.as-trigger) {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent-line);
}

.col-filter.active :deep(.as-trigger:hover:not(:disabled)) {
  color: var(--accent-hover);
  background: var(--accent-soft);
  border-color: var(--accent-line);
}

.cf-dot {
  width: 5px;
  height: 5px;
  flex: none;
  border-radius: 50%;
  background: currentColor;
}

.cf-text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}

.cf-chevron {
  flex: none;
  opacity: 0.85;
}
</style>
