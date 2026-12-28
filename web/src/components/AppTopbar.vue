<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Menu, PanelLeftClose, PanelLeftOpen, ShieldCheck, Waves } from 'lucide-vue-next'
import SegmentedControl from './SegmentedControl.vue'
import { health, healthCheckedAt, healthError, serviceOnline, serviceStatusLabel } from '../lib/health'
import { streamStatus } from '../lib/realtime'
import { motion, setMotion, setTheme, theme } from '../lib/theme'
import { useFitLadder } from '../lib/fit'

withDefaults(defineProps<{ collapsed?: boolean }>(), { collapsed: false })
defineEmits<{ 'toggle-menu': []; 'toggle-collapse': [] }>()

const route = useRoute()
const title = computed(() => (route.meta.title as string | undefined) ?? '控制台')
const online = serviceOnline
const healthLabel = serviceStatusLabel
const reconnecting = computed(
  () => streamStatus.value === 'reconnecting' || streamStatus.value === 'connecting',
)
const version = computed(() => health.value?.version?.replace(/^v/, '') ?? '')
const checked = computed(() => {
  if (!healthCheckedAt.value) return ''
  return healthCheckedAt.value.toLocaleTimeString('zh-CN', { hour12: false })
})
const chipTitle = computed(() => {
  const parts: string[] = [healthLabel.value]
  if (healthError.value) parts.push(healthError.value)
  if (healthCheckedAt.value) parts.push(`最近健康检查 ${checked.value}`)
  return parts.join(' · ')
})

const motionLabel = computed(() =>
  motion.value === 'reduced' ? '动效已降低，点击恢复标准动效' : '动效标准，点击降低动效',
)

const themeOptions: { value: string; label: string }[] = [
  { value: 'dark', label: '暗' },
  { value: 'light', label: '亮' },
]

function onThemeChange(value: string) {
  if (value === 'dark' || value === 'light') setTheme(value)
}

function toggleMotion() {
  setMotion(motion.value === 'reduced' ? 'full' : 'reduced')
}

// 顶栏按实测宽度在 L0–L4 间降级（不换行），各级样式见下方 [data-level] 规则
const topbarEl = ref<HTMLElement | null>(null)
useFitLadder(topbarEl, { maxLevel: 4 })
</script>

<template>
  <header ref="topbarEl" class="topbar">
    <div class="topbar-left">
      <button type="button" class="icon-btn menu-btn" aria-label="打开导航" @click="$emit('toggle-menu')">
        <Menu :size="17" :stroke-width="1.6" aria-hidden="true" />
      </button>
      <button
        type="button"
        class="icon-btn collapse-btn"
        :aria-label="collapsed ? '展开导航' : '折叠导航'"
        :title="collapsed ? '展开导航' : '折叠导航'"
        @click="$emit('toggle-collapse')"
      >
        <PanelLeftOpen v-if="collapsed" :size="16" :stroke-width="1.6" aria-hidden="true" />
        <PanelLeftClose v-else :size="16" :stroke-width="1.6" aria-hidden="true" />
      </button>
      <div class="crumb">
        <span class="crumb-root">Agent SSH Proxy</span>
        <span class="crumb-sep" aria-hidden="true">/</span>
        <span class="crumb-current">{{ title }}</span>
      </div>
    </div>

    <div class="topbar-right">
      <div
        class="pill conn-chip"
        :class="{ offline: !online, reconnecting }"
        :title="chipTitle"
        :aria-label="chipTitle"
      >
        <span class="pill-dot" aria-hidden="true" />
        <span class="conn-label">{{ healthLabel }}</span>
        <span v-if="version" class="conn-version mono">v{{ version }}</span>
      </div>

      <div class="pill secure-chip" title="API 请求使用 Bearer 令牌，仅保存在当前标签页" aria-label="令牌已启用">
        <ShieldCheck :size="12" :stroke-width="1.6" aria-hidden="true" />
        <span class="secure-text">令牌已启用</span>
      </div>

      <SegmentedControl
        class="theme-seg"
        :model-value="theme"
        :options="themeOptions"
        :ariaLabel="'界面主题'"
        @update:model-value="onThemeChange"
      />

      <button
        type="button"
        class="motion-chip"
        :aria-label="motionLabel"
        :title="motionLabel"
        @click="toggleMotion"
      >
        <Waves class="motion-icon" :size="14" :stroke-width="1.6" aria-hidden="true" />
        <span class="motion-text"
          ><span class="motion-prefix">动效 · </span>{{ motion === 'reduced' ? '降低' : '标准' }}</span
        >
      </button>
    </div>
  </header>
</template>

<style scoped>
.topbar {
  position: sticky;
  top: 0;
  z-index: 30;
  flex: none;
  height: var(--topbar-h);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 0 16px;
  background: var(--surface-1);
  border-bottom: 1px solid var(--line-1);
  min-width: 0;
}

.topbar-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 0 0 auto;
  min-width: 0;
}

.topbar-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: none;
  min-width: 0;
}

.menu-btn {
  display: none;
}

.collapse-btn {
  color: var(--text-2);
}

.collapse-btn:hover:not(:disabled) {
  color: var(--text-1);
}

.crumb {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  white-space: nowrap;
}

.crumb-root {
  color: var(--text-3);
  white-space: nowrap;
}

.crumb-sep {
  color: var(--text-3);
}

.crumb-current {
  color: var(--text-1);
  font-weight: 600;
  white-space: nowrap;
}

.conn-chip {
  color: var(--success);
  background: var(--success-soft);
  border-color: var(--success-line);
}

.conn-chip.offline {
  color: var(--danger);
  background: var(--danger-soft);
  border-color: var(--danger-line);
}

.conn-chip.reconnecting {
  color: var(--accent);
  background: var(--accent-soft);
  border-color: var(--accent-line);
}

.conn-label {
  max-width: 110px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.conn-version {
  padding-left: 5px;
  border-left: 1px solid var(--line-1);
  color: var(--text-3);
  font-family: var(--font-mono);
  font-size: 10px;
  line-height: 1;
}

.secure-chip {
  color: var(--text-2);
  background: var(--surface-2);
  border-color: var(--line-1);
}

.theme-seg {
  flex: none;
}

.theme-seg :deep(.seg-btn) {
  padding: 0 9px;
}

.motion-chip {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  height: 24px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: var(--radius-pill);
  background: transparent;
  color: var(--text-2);
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  transition:
    background-color var(--dur-2) var(--ease),
    color var(--dur-2) var(--ease),
    transform var(--dur-1) var(--ease);
}

.motion-chip:hover {
  background: var(--surface-hover);
  color: var(--text-1);
}

.motion-chip:active {
  transform: scale(0.97);
}

.motion-icon {
  display: none;
  flex: none;
}

.motion-text {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}

/* ---------- 响应式阶梯（L0 完整 → L4 最紧凑，最后一级作为兜底不溢出） ---------- */

/* L1：收紧内边距与间距，隐藏「动效 · 」前缀 */
.topbar[data-level="1"],
.topbar[data-level="2"],
.topbar[data-level="3"],
.topbar[data-level="4"] {
  padding: 0 12px;
  gap: 8px;
}

.topbar[data-level="1"] .topbar-right,
.topbar[data-level="2"] .topbar-right,
.topbar[data-level="3"] .topbar-right,
.topbar[data-level="4"] .topbar-right {
  gap: 4px;
}

.topbar[data-level="1"] .motion-prefix,
.topbar[data-level="2"] .motion-prefix,
.topbar[data-level="3"] .motion-prefix,
.topbar[data-level="4"] .motion-prefix {
  display: none;
}

/* L2：安全胶囊收为盾牌图标；隐藏面包屑根与版本号 */
.topbar[data-level="2"] .crumb-root,
.topbar[data-level="2"] .crumb-sep,
.topbar[data-level="3"] .crumb-root,
.topbar[data-level="3"] .crumb-sep,
.topbar[data-level="4"] .crumb-root,
.topbar[data-level="4"] .crumb-sep {
  display: none;
}

.topbar[data-level="2"] .conn-version,
.topbar[data-level="3"] .conn-version,
.topbar[data-level="4"] .conn-version {
  display: none;
}

.topbar[data-level="2"] .secure-text,
.topbar[data-level="3"] .secure-text,
.topbar[data-level="4"] .secure-text {
  display: none;
}

.topbar[data-level="2"] .secure-chip,
.topbar[data-level="3"] .secure-chip,
.topbar[data-level="4"] .secure-chip {
  width: 24px;
  padding: 0;
  justify-content: center;
}

/* L3：连接状态只留圆点；动效胶囊只留图标 */
.topbar[data-level="3"] .conn-label,
.topbar[data-level="4"] .conn-label {
  display: none;
}

.topbar[data-level="3"] .conn-chip,
.topbar[data-level="4"] .conn-chip {
  width: 24px;
  padding: 0;
  justify-content: center;
}

.topbar[data-level="3"] .motion-text,
.topbar[data-level="4"] .motion-text {
  display: none;
}

.topbar[data-level="3"] .motion-icon,
.topbar[data-level="4"] .motion-icon {
  display: inline-block;
}

.topbar[data-level="3"] .motion-chip,
.topbar[data-level="4"] .motion-chip {
  width: 24px;
  padding: 0;
}

/* L4：隐藏面包屑，顶栏保留菜单、状态点、安全图标、主题与动效 */
.topbar[data-level="4"] .crumb {
  display: none;
}

@media (max-width: 900px) {
  .collapse-btn {
    display: none;
  }
}

@media (max-width: 620px) {
  .topbar {
    padding: 0 10px;
    gap: 8px;
  }
  .menu-btn {
    display: inline-grid;
  }
  .topbar-right {
    gap: 4px;
  }
  .conn-label {
    max-width: 72px;
  }
  .theme-seg :deep(.seg-btn) {
    padding: 0 8px;
  }
  .motion-chip {
    padding: 0 6px;
  }
}
</style>
