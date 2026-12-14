<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppSidebar from './components/AppSidebar.vue'
import AppTopbar from './components/AppTopbar.vue'
import DialogHost from './components/DialogHost.vue'
import ToastHost from './components/ToastHost.vue'
import { authBus } from './api/client'
import { toast } from './lib/toast'
import { startHealthPolling, stopHealthPolling } from './lib/health'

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

onMounted(() => {
  authBus.addEventListener('expired', onExpired)
  startHealthPolling()
})

onBeforeUnmount(() => {
  authBus.removeEventListener('expired', onExpired)
  stopHealthPolling()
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
