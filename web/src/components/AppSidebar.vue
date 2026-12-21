<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import {
  Activity,
  KeyRound,
  LayoutDashboard,
  ListChecks,
  PanelLeftClose,
  PanelLeftOpen,
  ScrollText,
  Server,
  Settings2,
  SquareTerminal,
  X,
} from 'lucide-vue-next'
import { health, healthError, serviceOnline, serviceStatusTitle } from '../lib/health'
import { streamStatus } from '../lib/realtime'

withDefaults(defineProps<{ open: boolean; collapsed?: boolean }>(), { collapsed: false })
defineEmits<{ close: []; 'toggle-collapse': [] }>()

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

const online = serviceOnline
const statusTitle = serviceStatusTitle
const version = computed(() => health.value?.version ?? '')
const statusDetail = computed(() => {
  if (streamStatus.value === 'reconnecting') return '正在自动重连实时事件流…'
  if (streamStatus.value === 'connecting') return '正在建立实时连接…'
  if (streamStatus.value === 'offline') return '请登录后连接服务'
  if (healthError.value) return '健康检查失败'
  return version.value ? `v${version.value.replace(/^v/, '')}` : '实时事件流已连接'
})
const statusTip = computed(() => `${statusTitle.value} · ${statusDetail.value}`)
const reconnecting = computed(
  () => streamStatus.value === 'reconnecting' || streamStatus.value === 'connecting',
)
</script>

<template>
  <div class="sidebar-backdrop" :class="{ visible: open }" @click="$emit('close')" />
  <aside class="sidebar" :class="{ open, 'is-collapsed': collapsed }">
    <div class="brand">
      <div class="brand-mark" role="img" aria-label="Agent SSH Proxy" title="Agent SSH Proxy">
        <Activity :size="13" :stroke-width="2" />
      </div>
      <div class="brand-text">
        <strong>Agent SSH Proxy</strong>
        <span>运维控制台</span>
      </div>
      <button
        type="button"
        class="icon-btn icon-btn-sm collapse-btn"
        :aria-label="collapsed ? '展开导航' : '折叠导航'"
        :title="collapsed ? '展开导航' : '折叠导航'"
        @click="$emit('toggle-collapse')"
      >
        <PanelLeftOpen v-if="collapsed" :size="15" :stroke-width="1.6" />
        <PanelLeftClose v-else :size="15" :stroke-width="1.6" />
      </button>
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
      <div class="side-status" :class="{ offline: !online, reconnecting }" :title="statusTip" :aria-label="statusTip">
        <span class="dot" aria-hidden="true" />
        <div class="side-status-text">
          <strong>{{ statusTitle }}</strong>
          <span>{{ statusDetail }}</span>
        </div>
      </div>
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
}

.brand {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 12px 8px 10px 12px;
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
  flex: 1;
  display: flex;
  flex-direction: column;
  line-height: 1.25;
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

.brand-text span {
  margin-top: 2px;
  font-size: 10px;
  letter-spacing: 0.04em;
  color: var(--text-3);
  white-space: nowrap;
}

.collapse-btn {
  color: var(--text-3);
}

.collapse-btn:hover:not(:disabled) {
  color: var(--text-1);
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
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--text-3);
}

.nav-item {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 9px;
  margin-bottom: 2px;
  border-radius: var(--radius-pill);
  color: var(--text-2);
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1;
  text-decoration: none;
  white-space: nowrap;
  transition:
    background-color var(--dur-2) var(--ease),
    color var(--dur-2) var(--ease);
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
}

.sidebar-foot {
  padding: 10px;
  border-top: 1px solid var(--line-1);
}

.side-status {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding: 8px 9px;
  border-radius: var(--radius-12);
  background: var(--surface-2);
  border: 1px solid var(--line-1);
}

.side-status .dot {
  width: 6px;
  height: 6px;
  flex: none;
  border-radius: var(--radius-pill);
  background: var(--success);
}

.side-status.offline .dot {
  background: var(--danger);
}

.side-status.reconnecting .dot {
  background: var(--accent);
}

.side-status-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
  line-height: 1.35;
}

.side-status strong {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.side-status-text span {
  font-size: 10px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.side-note {
  margin: 8px 3px 0;
  font-size: 10px;
  line-height: 1.55;
  color: var(--text-3);
}

.sidebar-backdrop {
  display: none;
}

/* 桌面可折叠图标栏（>900px） */
@media (min-width: 901px) {
  .sidebar.is-collapsed {
    width: var(--sidebar-w-collapsed);
  }
  .sidebar.is-collapsed .brand {
    flex-direction: column;
    gap: 6px;
    padding: 10px 8px 8px;
  }
  .sidebar.is-collapsed .brand-text {
    display: none;
  }
  .sidebar.is-collapsed .collapse-btn {
    margin-left: 0;
  }
  .sidebar.is-collapsed .nav {
    padding: 4px 10px 8px;
  }
  .sidebar.is-collapsed .nav-label {
    display: none;
  }
  .sidebar.is-collapsed .nav-item {
    justify-content: center;
    width: 32px;
    padding: 0;
    margin-left: auto;
    margin-right: auto;
  }
  .sidebar.is-collapsed .nav-text {
    display: none;
  }
  .sidebar.is-collapsed .sidebar-foot {
    display: flex;
    justify-content: center;
    padding: 8px 10px 10px;
  }
  .sidebar.is-collapsed .side-status {
    width: 26px;
    height: 26px;
    padding: 0;
    justify-content: center;
  }
  .sidebar.is-collapsed .side-status-text {
    display: none;
  }
  .sidebar.is-collapsed .side-note {
    display: none;
  }
}

/* 621–900px：CSS 强制图标栏，不依赖用户折叠状态 */
@media (min-width: 621px) and (max-width: 900px) {
  .sidebar {
    width: var(--sidebar-w-collapsed);
  }
  .sidebar .brand {
    flex-direction: column;
    gap: 6px;
    padding: 10px 8px 8px;
  }
  .sidebar .brand-text {
    display: none;
  }
  .sidebar .collapse-btn {
    display: none;
  }
  .sidebar .nav {
    padding: 4px 10px 8px;
  }
  .sidebar .nav-label {
    display: none;
  }
  .sidebar .nav-item {
    justify-content: center;
    width: 32px;
    padding: 0;
    margin-left: auto;
    margin-right: auto;
  }
  .sidebar .nav-text {
    display: none;
  }
  .sidebar .sidebar-foot {
    display: flex;
    justify-content: center;
    padding: 8px 10px 10px;
  }
  .sidebar .side-status {
    width: 26px;
    height: 26px;
    padding: 0;
    justify-content: center;
  }
  .sidebar .side-status-text {
    display: none;
  }
  .sidebar .side-note {
    display: none;
  }
}

@media (max-width: 900px) {
  .collapse-btn {
    display: none;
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
