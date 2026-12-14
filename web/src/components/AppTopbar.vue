<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { CircleDot, Menu, ShieldCheck } from 'lucide-vue-next'
import { health, healthCheckedAt, healthError } from '../lib/health'

defineEmits<{ 'toggle-menu': [] }>()

const route = useRoute()
const title = computed(() => (route.meta.title as string | undefined) ?? '控制台')
const online = computed(() => Boolean(health.value) && !healthError.value)
const healthLabel = computed(() => {
  if (healthError.value) return '服务不可达'
  if (!health.value) return '检测中'
  return '服务在线'
})
const version = computed(() => health.value?.version?.replace(/^v/, '') ?? '')
const checked = computed(() => {
  if (!healthCheckedAt.value) return ''
  return healthCheckedAt.value.toLocaleTimeString('zh-CN', { hour12: false })
})
</script>

<template>
  <header class="topbar">
    <div class="topbar-left">
      <button type="button" class="icon-btn menu-btn" aria-label="打开导航" @click="$emit('toggle-menu')">
        <Menu :size="18" />
      </button>
      <div class="crumb">
        <span class="crumb-root">Agent SSH Proxy</span>
        <span class="crumb-sep">/</span>
        <span class="crumb-current">{{ title }}</span>
      </div>
    </div>

    <div class="topbar-right">
      <div
        class="conn-chip"
        :class="{ offline: !online }"
        :title="healthCheckedAt ? `最近检测 ${checked}` : '正在检测服务状态'"
      >
        <CircleDot :size="12" />
        <span>{{ healthLabel }}</span>
        <span v-if="version" class="conn-version mono">v{{ version }}</span>
      </div>
      <div class="secure-chip" title="API 请求使用 Bearer 令牌，仅保存在当前标签页">
        <ShieldCheck :size="13" />
        <span class="secure-text">令牌已启用</span>
      </div>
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
  gap: 14px;
  padding: 0 26px;
  border-bottom: 1px solid var(--line);
  background: rgba(7, 11, 16, 0.82);
  backdrop-filter: blur(14px);
}

.topbar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.menu-btn {
  display: none;
}

.crumb {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  min-width: 0;
}
.crumb-root {
  color: var(--faint);
  white-space: nowrap;
}
.crumb-sep {
  color: var(--line-strong);
}
.crumb-current {
  color: var(--text);
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.topbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.conn-chip,
.secure-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 28px;
  padding: 0 10px;
  border-radius: 999px;
  border: 1px solid rgba(45, 212, 191, 0.2);
  background: rgba(45, 212, 191, 0.06);
  color: #5eead4;
  font-size: 11px;
  white-space: nowrap;
}

.conn-chip.offline {
  border-color: rgba(251, 113, 133, 0.25);
  background: rgba(251, 113, 133, 0.07);
  color: #fda4af;
}

.conn-version {
  color: var(--faint);
  font-size: 10px;
  padding-left: 6px;
  border-left: 1px solid rgba(255, 255, 255, 0.08);
}

.secure-chip {
  border-color: var(--line);
  background: rgba(139, 161, 182, 0.05);
  color: var(--muted);
}

@media (max-width: 960px) {
  .topbar {
    padding: 0 14px;
  }
  .menu-btn {
    display: grid;
  }
  .crumb-root,
  .crumb-sep {
    display: none;
  }
  .secure-text {
    display: none;
  }
  .secure-chip {
    padding: 0 8px;
  }
}
</style>
