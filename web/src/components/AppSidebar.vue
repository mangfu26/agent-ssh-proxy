<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import {
  Activity,
  KeyRound,
  LayoutDashboard,
  ListChecks,
  ScrollText,
  Server,
  Settings2,
  SquareTerminal,
  X,
} from 'lucide-vue-next'
import { health, healthError, serviceOnline, serviceStatusTitle } from '../lib/health'
import { streamStatus } from '../lib/realtime'

defineProps<{ open: boolean }>()
defineEmits<{ close: [] }>()

const route = useRoute()

const items = [
  { to: '/overview', label: '概览', icon: LayoutDashboard, hint: '运行态势', testId: 'nav-overview' },
  { to: '/hosts', label: '主机', icon: Server, hint: '连接身份与指纹', testId: 'nav-hosts' },
  { to: '/credentials', label: '凭据', icon: KeyRound, hint: '密码与私钥', testId: 'nav-credentials' },
  { to: '/terminals', label: '终端', icon: SquareTerminal, hint: '执行命令', testId: 'nav-terminals' },
  { to: '/tasks', label: '任务', icon: ListChecks, hint: '命令与输出', testId: 'nav-tasks' },
  { to: '/audit', label: '审计', icon: ScrollText, hint: '操作记录', testId: 'nav-audit' },
  { to: '/settings', label: '设置与接入', icon: Settings2, hint: 'MCP 与令牌', testId: 'nav-settings' },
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
const reconnecting = computed(
  () => streamStatus.value === 'reconnecting' || streamStatus.value === 'connecting',
)
</script>

<template>
  <div class="sidebar-backdrop" :class="{ visible: open }" @click="$emit('close')" />
  <aside class="sidebar" :class="{ open }">
    <div class="brand">
      <div class="brand-mark">
        <Activity :size="19" :stroke-width="2.2" />
      </div>
      <div class="brand-text">
        <strong>Agent SSH Proxy</strong>
        <span>运维控制台</span>
      </div>
      <button type="button" class="icon-btn sidebar-close" aria-label="关闭导航" @click="$emit('close')">
        <X :size="17" />
      </button>
    </div>

    <nav class="nav">
      <p class="nav-label">控制台</p>
      <RouterLink
        v-for="item in items"
        :key="item.to"
        :to="item.to"
        class="nav-item"
        :class="{ active: isActive(item.to) }"
        :data-testid="item.testId"
        @click="$emit('close')"
      >
        <component :is="item.icon" :size="17" :stroke-width="1.9" />
        <span class="nav-text">{{ item.label }}</span>
        <span class="nav-hint">{{ item.hint }}</span>
      </RouterLink>
    </nav>

    <div class="sidebar-foot">
      <div class="side-status" :class="{ offline: !online, reconnecting }">
        <span class="dot" />
        <div>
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
  background: linear-gradient(180deg, rgba(10, 16, 23, 0.98), rgba(7, 11, 16, 0.98));
  border-right: 1px solid var(--line);
  z-index: 40;
}

.brand {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 20px 18px 18px;
}

.brand-mark {
  width: 35px;
  height: 35px;
  flex-shrink: 0;
  border-radius: 10px;
  display: grid;
  place-items: center;
  color: #052026;
  background: linear-gradient(135deg, var(--accent), var(--accent-2));
  box-shadow: 0 0 22px rgba(34, 211, 238, 0.22);
}

.brand-text {
  min-width: 0;
  display: flex;
  flex-direction: column;
  line-height: 1.25;
}
.brand-text strong {
  font-size: 13.5px;
  letter-spacing: -0.01em;
  white-space: nowrap;
}
.brand-text span {
  font-size: 10.5px;
  color: var(--faint);
  letter-spacing: 0.12em;
  margin-top: 3px;
}

.sidebar-close {
  display: none;
  margin-left: auto;
}

.nav {
  flex: 1;
  padding: 8px 11px;
  overflow-y: auto;
}

.nav-label {
  font-size: 10px;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: var(--faint);
  margin: 10px 10px 8px;
}

.nav-item {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 10px;
  margin-bottom: 3px;
  border-radius: 9px;
  color: var(--muted);
  text-decoration: none;
  font-size: 13px;
  transition: background 0.14s ease, color 0.14s ease;
}

.nav-item:hover {
  color: var(--text);
  background: rgba(255, 255, 255, 0.035);
}

.nav-item.active {
  color: var(--text);
  background: linear-gradient(90deg, rgba(34, 211, 238, 0.13), rgba(34, 211, 238, 0.03));
  box-shadow: inset 0 0 0 1px rgba(34, 211, 238, 0.13);
}
.nav-item.active::before {
  content: '';
  position: absolute;
  left: -11px;
  top: 8px;
  bottom: 8px;
  width: 2px;
  border-radius: 2px;
  background: linear-gradient(180deg, var(--accent), var(--accent-2));
  box-shadow: 0 0 10px rgba(34, 211, 238, 0.5);
}
.nav-item.active svg {
  color: var(--accent);
}

.nav-text {
  flex: none;
}

.nav-hint {
  margin-left: auto;
  font-size: 9.5px;
  color: var(--faint);
  opacity: 0;
  transition: opacity 0.14s ease;
  white-space: nowrap;
}
.nav-item:hover .nav-hint {
  opacity: 0.85;
}

.sidebar-foot {
  padding: 14px 15px 17px;
  border-top: 1px solid var(--line);
}

.side-status {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 9px 10px;
  border-radius: 9px;
  background: rgba(45, 212, 191, 0.05);
  border: 1px solid rgba(45, 212, 191, 0.12);
}
.side-status.offline {
  background: rgba(251, 113, 133, 0.05);
  border-color: rgba(251, 113, 133, 0.16);
}
.side-status .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--ok);
  box-shadow: 0 0 0 3px rgba(52, 211, 153, 0.12);
  flex-shrink: 0;
}
.side-status.offline .dot {
  background: var(--danger);
  box-shadow: 0 0 0 3px rgba(251, 113, 133, 0.12);
}
.side-status.reconnecting .dot {
  background: var(--warn);
  box-shadow: 0 0 0 3px rgba(251, 191, 36, 0.14);
}
.side-status div {
  display: flex;
  flex-direction: column;
  line-height: 1.35;
}
.side-status strong {
  font-size: 11.5px;
  font-weight: 600;
}
.side-status span:not(.dot) {
  font-size: 10px;
  color: var(--faint);
}

.side-note {
  margin: 12px 3px 0;
  font-size: 10px;
  line-height: 1.6;
  color: var(--faint);
}

.sidebar-backdrop {
  display: none;
}

@media (max-width: 960px) {
  .sidebar {
    position: fixed;
    left: 0;
    top: 0;
    transform: translateX(-102%);
    transition: transform 0.2s cubic-bezier(0.2, 0.8, 0.3, 1);
    box-shadow: 30px 0 60px rgba(0, 0, 0, 0.45);
  }
  .sidebar.open {
    transform: translateX(0);
  }
  .sidebar-close {
    display: grid;
  }
  .sidebar-backdrop.visible {
    display: block;
    position: fixed;
    inset: 0;
    z-index: 35;
    background: rgba(3, 6, 10, 0.6);
    backdrop-filter: blur(2px);
  }
  .nav-hint {
    display: none;
  }
}
</style>
