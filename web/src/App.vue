<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppSidebar from './components/AppSidebar.vue'
import AppTopbar from './components/AppTopbar.vue'
import DialogHost from './components/DialogHost.vue'
import ToastHost from './components/ToastHost.vue'
import { authBus } from './api/client'
import { toast } from './lib/toast'
import { checkHealth } from './lib/health'
import { streamStatus } from './lib/realtime'

const route = useRoute()
const router = useRouter()
const sidebarOpen = ref(false)

const SIDEBAR_COLLAPSED_KEY = 'asp.sidebar-collapsed'

function readSidebarCollapsed(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1'
  } catch {
    return false
  }
}

function writeSidebarCollapsed(value: boolean): void {
  try {
    window.localStorage.setItem(SIDEBAR_COLLAPSED_KEY, value ? '1' : '0')
  } catch {
    // 本地存储不可用时仅在当前会话生效
  }
}

const sidebarCollapsed = ref(readSidebarCollapsed())

watch(sidebarCollapsed, (value) => writeSidebarCollapsed(value))

const showChrome = () => route.name !== 'connect'

function onExpired() {
  toast.warning('登录状态已失效', '访问令牌已被清除，请重新连接服务。')
  if (route.name !== 'connect') {
    void router.replace({ name: 'connect', query: { next: route.fullPath } })
  }
}

function syncTitle() {
  const title = (route.meta.title as string | undefined) ?? '控制台'
  document.title = `${title} · Agent SSH Proxy`
}

watch(
  () => route.fullPath,
  () => {
    sidebarOpen.value = false
    syncTitle()
  },
  { immediate: true },
)

// Re-check /healthz at startup and whenever the realtime stream (re)connects.
watch(streamStatus, (status, previous) => {
  if (status === 'connected' && previous !== 'connected') void checkHealth()
})

onMounted(() => {
  authBus.addEventListener('expired', onExpired)
  void checkHealth()
})

onBeforeUnmount(() => {
  authBus.removeEventListener('expired', onExpired)
})
</script>

<template>
  <div v-if="showChrome()" class="app-shell" :class="{ 'is-collapsed': sidebarCollapsed }">
    <AppSidebar
      :open="sidebarOpen"
      :collapsed="sidebarCollapsed"
      @close="sidebarOpen = false"
    />
    <div class="app-main">
      <AppTopbar
        :collapsed="sidebarCollapsed"
        @toggle-menu="sidebarOpen = !sidebarOpen"
        @toggle-collapse="sidebarCollapsed = !sidebarCollapsed"
      />
      <main class="app-content" data-testid="page-content">
        <RouterView v-slot="{ Component }">
          <Transition name="route-fade" mode="out-in">
            <component :is="Component" />
          </Transition>
        </RouterView>
      </main>
    </div>
  </div>
  <RouterView v-else />
  <ToastHost />
  <DialogHost />
</template>

<style scoped>
.app-shell {
  display: grid;
  grid-template-columns: var(--sidebar-w) minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  grid-template-areas: "sidebar main";
  height: 100dvh;
  min-height: 0;
  overflow: hidden;
  transition: grid-template-columns var(--dur-2) var(--ease);
}

.app-shell.is-collapsed {
  grid-template-columns: var(--sidebar-w-collapsed) minmax(0, 1fr);
}

.app-main {
  grid-area: main;
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  height: 100%;
  overflow: hidden;
}

@media (max-width: 900px) and (min-width: 621px) {
  .app-shell,
  .app-shell.is-collapsed {
    grid-template-columns: var(--sidebar-w-collapsed) minmax(0, 1fr);
  }
}

@media (max-width: 620px) {
  .app-shell,
  .app-shell.is-collapsed {
    grid-template-columns: minmax(0, 1fr);
    grid-template-areas: "main";
  }
}
</style>
