<script setup lang="ts">
import { useRoute } from 'vue-router'
import {
  KeyRound,
  LayoutDashboard,
  ListChecks,
  ScrollText,
  Server,
  Settings2,
  SquareTerminal,
  X,
} from 'lucide-vue-next'

withDefaults(defineProps<{ open: boolean; collapsed?: boolean }>(), { collapsed: false })
defineEmits<{ close: [] }>()

const route = useRoute()

const items = [
  { to: '/overview', label: '概览', icon: LayoutDashboard, testId: 'nav-overview' },
  { to: '/hosts', label: '主机', icon: Server, testId: 'nav-hosts' },
  { to: '/credentials', label: '凭据', icon: KeyRound, testId: 'nav-credentials' },
  { to: '/terminals', label: '终端', icon: SquareTerminal, testId: 'nav-terminals' },
  { to: '/tasks', label: '任务', icon: ListChecks, testId: 'nav-tasks' },
  { to: '/audit', label: '审计', icon: ScrollText, testId: 'nav-audit' },
  { to: '/settings', label: '设置与接入', icon: Settings2, testId: 'nav-settings' },
]

function isActive(to: string): boolean {
  if (to === '/tasks') return route.path === '/tasks' || route.path.startsWith('/tasks/')
  return route.path === to || route.path.startsWith(`${to}/`)
}
</script>

<template>
  <div class="sidebar-backdrop" :class="{ visible: open }" @click="$emit('close')" />
  <aside class="sidebar" :class="{ open, 'is-collapsed': collapsed }">
    <div class="brand">
      <div class="brand-mark" role="img" aria-label="Agent SSH Proxy" title="Agent SSH Proxy">
        <SquareTerminal :size="13" :stroke-width="2" />
      </div>
      <div class="brand-text">
        <strong>Agent SSH Proxy</strong>
      </div>
      <button type="button" class="icon-btn icon-btn-sm sidebar-close" aria-label="关闭导航" @click="$emit('close')">
        <X :size="16" :stroke-width="1.6" />
      </button>
    </div>

    <nav class="nav" aria-label="主导航">
      <p class="nav-label">控制台</p>
      <RouterLink
        v-for="item in items"
        :key="item.to"
        :to="item.to"
        class="nav-item"
        :class="{ active: isActive(item.to) }"
        :data-testid="item.testId"
        :aria-label="item.label"
        :title="item.label"
        @click="$emit('close')"
      >
        <component :is="item.icon" :size="15" :stroke-width="1.6" />
        <span class="nav-text">{{ item.label }}</span>
      </RouterLink>
    </nav>

    <div class="sidebar-foot">
      <p class="side-note">所有操作均记录审计日志<br />令牌仅保存在当前标签页</p>
    </div>
  </aside>
</template>

<style scoped>
.sidebar {
  grid-area: sidebar;
  width: var(--sidebar-w);
  height: 100dvh;
  position: sticky;
  top: 0;
  display: flex;
  flex-direction: column;
  background: var(--surface-1);
  border-right: 1px solid var(--line-1);
  z-index: 40;
  overflow: hidden;
  transition: width var(--dur-2) var(--ease);
}

.brand {
  display: flex;
  align-items: center;
  gap: 0;
  padding: 12px 8px 10px 12px;
  transition: padding var(--dur-2) var(--ease);
}

.brand-mark {
  width: 22px;
  height: 22px;
  flex: none;
  border-radius: var(--radius-7);
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid var(--accent-line);
}

.brand-text {
  min-width: 0;
  flex: 0 1 auto;
  max-width: 140px;
  margin-left: 6px;
  display: flex;
  align-items: center;
  line-height: 1.25;
  overflow: hidden;
  white-space: nowrap;
  opacity: 1;
  transition:
    max-width var(--dur-2) var(--ease),
    margin-left var(--dur-2) var(--ease),
    opacity var(--dur-2) var(--ease);
}

.brand-text strong {
  font-size: 12px;
  font-weight: 700;
  letter-spacing: 0;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.sidebar-close {
  display: none;
  margin-left: auto;
}

.nav {
  flex: 1;
  padding: 4px 10px 10px;
  overflow-y: auto;
  overflow-x: hidden;
}

.nav-label {
  margin: 8px 9px 6px;
  max-height: 16px;
  overflow: hidden;
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--text-3);
  opacity: 1;
  transition:
    max-height var(--dur-2) var(--ease),
    margin var(--dur-2) var(--ease),
    opacity var(--dur-2) var(--ease);
}

.nav-item {
  display: flex;
  align-items: center;
  gap: 0;
  height: 30px;
  padding: 0 9px;
  margin-bottom: 2px;
  border-radius: var(--radius-pill);
  overflow: hidden;
  color: var(--text-2);
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1;
  text-decoration: none;
  white-space: nowrap;
  transition:
    background-color var(--dur-2) var(--ease),
    color var(--dur-2) var(--ease),
    padding var(--dur-2) var(--ease);
}

.nav-item:hover {
  background: var(--surface-hover);
  color: var(--text-1);
}

.nav-item.active {
  background: var(--accent-soft);
  color: var(--accent);
}

.nav-item.active svg {
  color: var(--accent);
}

.nav-item svg {
  flex: none;
}

.nav-text {
  flex: none;
  max-width: 140px;
  margin-left: 8px;
  overflow: hidden;
  white-space: nowrap;
  opacity: 1;
  transition:
    max-width var(--dur-2) var(--ease),
    margin-left var(--dur-2) var(--ease),
    opacity var(--dur-2) var(--ease);
}

.sidebar-foot {
  padding: 10px;
  border-top: 1px solid var(--line-1);
  transition:
    padding var(--dur-2) var(--ease),
    border-color var(--dur-2) var(--ease);
}

.side-note {
  margin: 0 3px;
  max-height: 40px;
  overflow: hidden;
  font-size: 10px;
  line-height: 1.55;
  color: var(--text-3);
  opacity: 1;
  transition:
    max-height var(--dur-2) var(--ease),
    margin var(--dur-2) var(--ease),
    opacity var(--dur-2) var(--ease);
}

.sidebar-backdrop {
  display: none;
}

/* 桌面可折叠图标栏（>900px）：宽度与内层文字/状态同步过渡 */
@media (min-width: 901px) {
  .sidebar.is-collapsed {
    width: var(--sidebar-w-collapsed);
  }
  .sidebar.is-collapsed .brand {
    padding: 12px 15px 10px;
  }
  .sidebar.is-collapsed .brand-text {
    max-width: 0;
    margin-left: 0;
    opacity: 0;
  }
  .sidebar.is-collapsed .nav-label {
    max-height: 0;
    margin-top: 0;
    margin-bottom: 0;
    opacity: 0;
  }
  .sidebar.is-collapsed .nav-item {
    padding: 0 8.5px;
  }
  .sidebar.is-collapsed .nav-text {
    max-width: 0;
    margin-left: 0;
    opacity: 0;
  }
  .sidebar.is-collapsed .sidebar-foot {
    padding: 0 10px;
    border-top-color: transparent;
  }
  .sidebar.is-collapsed .side-note {
    max-height: 0;
    margin: 0;
    opacity: 0;
  }
}

/* 621–900px：CSS 强制图标栏，不依赖用户折叠状态 */
@media (min-width: 621px) and (max-width: 900px) {
  .sidebar {
    width: var(--sidebar-w-collapsed);
  }
  .sidebar .brand {
    padding: 12px 15px 10px;
  }
  .sidebar .brand-text {
    max-width: 0;
    margin-left: 0;
    opacity: 0;
  }
  .sidebar .nav-label {
    max-height: 0;
    margin-top: 0;
    margin-bottom: 0;
    opacity: 0;
  }
  .sidebar .nav-item {
    padding: 0 8.5px;
  }
  .sidebar .nav-text {
    max-width: 0;
    margin-left: 0;
    opacity: 0;
  }
  .sidebar .sidebar-foot {
    padding: 0 10px;
    border-top-color: transparent;
  }
  .sidebar .side-note {
    max-height: 0;
    margin: 0;
    opacity: 0;
  }
}

/* ≤620px：固定 overlay 抽屉 */
@media (max-width: 620px) {
  .sidebar {
    position: fixed;
    left: 0;
    top: 0;
    width: min(220px, calc(100vw - 48px));
    height: 100dvh;
    transform: translateX(-102%);
    transition: transform var(--dur-3) var(--ease);
    z-index: 45;
    border-right: 1px solid var(--line-1);
    box-shadow: var(--shadow-modal);
  }
  .sidebar.open {
    transform: translateX(0);
  }
  .sidebar-close {
    display: inline-grid;
  }
  .sidebar-backdrop.visible {
    display: block;
    position: fixed;
    inset: 0;
    z-index: 35;
    background: var(--scrim);
  }
}
</style>
