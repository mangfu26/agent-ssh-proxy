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
  <div v-if="showChrome()" class="app-shell">
    <AppSidebar :open="sidebarOpen" @close="sidebarOpen = false" />
    <div class="app-main">
      <AppTopbar @toggle-menu="sidebarOpen = !sidebarOpen" />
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
