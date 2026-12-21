<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { Menu, ShieldCheck } from 'lucide-vue-next'
import { health, healthCheckedAt, healthError, serviceOnline, serviceStatusLabel } from '../lib/health'
import { streamStatus } from '../lib/realtime'
import { motion, setMotion, setTheme, theme } from '../lib/theme'

defineEmits<{ 'toggle-menu': [] }>()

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

function toggleMotion() {
  setMotion(motion.value === 'reduced' ? 'full' : 'reduced')
}
</script>

<template>
  <header class="topbar">
    <div class="topbar-left">
      <button type="button" class="icon-btn menu-btn" aria-label="打开导航" @click="$emit('toggle-menu')">
        <Menu :size="17" :stroke-width="1.6" />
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
      >
        <span class="pill-dot" aria-hidden="true" />
        <span class="conn-label">{{ healthLabel }}</span>
        <span v-if="version" class="conn-version mono">v{{ version }}</span>
      </div>

      <div class="pill secure-chip" title="API 请求使用 Bearer 令牌，仅保存在当前标签页" aria-label="令牌已启用">
        <ShieldCheck :size="12" :stroke-width="1.6" />
        <span class="secure-text">令牌已启用</span>
      </div>

      <div class="segmented theme-seg" role="group" aria-label="界面主题">
        <button
          type="button"
          class="seg-btn"
          :class="{ 'is-active': theme === 'dark' }"
          :aria-pressed="theme === 'dark'"
          @click="setTheme('dark')"
        >
          暗
        </button>
        <button
          type="button"
          class="seg-btn"
          :class="{ 'is-active': theme === 'light' }"
          :aria-pressed="theme === 'light'"
          @click="setTheme('light')"
        >
          亮
        </button>
      </div>

      <button
        type="button"
        class="motion-chip"
        :aria-label="motionLabel"
        :title="motionLabel"
        @click="toggleMotion"
      >
        <span class="motion-prefix">动效 · </span>{{ motion === 'reduced' ? '降低' : '标准' }}
      </button>
    </div>
  </header>
</template>

<style scoped>
.topbar {
  position: sticky;
  top: 0;
  z-index: 30;
  height: var(--topbar-h);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 0 16px;
  background: var(--surface-1);
  border-bottom: 1px solid var(--line-1);
}

.topbar-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1 1 auto;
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

.crumb {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  font-size: 12px;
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
  overflow: hidden;
  text-overflow: ellipsis;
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

.theme-seg .seg-btn {
  padding: 0 9px;
}

.motion-chip {
  display: inline-flex;
  align-items: center;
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

@media (max-width: 900px) {
  .secure-text {
    display: none;
  }
  .secure-chip {
    width: 24px;
    padding: 0;
    justify-content: center;
  }
}

@media (max-width: 760px) {
  .conn-version {
    display: none;
  }
}

@media (max-width: 680px) {
  .motion-prefix {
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
  .theme-seg .seg-btn {
    padding: 0 8px;
  }
  .motion-chip {
    padding: 0 6px;
  }
}

@media (max-width: 540px) {
  .crumb-root,
  .crumb-sep {
    display: none;
  }
}
</style>
