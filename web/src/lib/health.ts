import { computed, ref } from 'vue'
import { api } from '../api/endpoints'
import type { Health } from '../api/types'
import { streamStatus } from './realtime'

export const health = ref<Health | null>(null)
export const healthError = ref('')
export const healthCheckedAt = ref<Date | null>(null)

/** Online means the realtime stream is connected AND the last health check passed. */
export const serviceOnline = computed(
  () => streamStatus.value === 'connected' && Boolean(health.value) && !healthError.value,
)

export const serviceStatusLabel = computed(() => {
  switch (streamStatus.value) {
    case 'connected':
      if (healthError.value) return '健康检查失败'
      return health.value ? '服务在线' : '实时通道已连接'
    case 'connecting':
      return '连接中…'
    case 'reconnecting':
      return '连接中断，重连中…'
    default:
      return '未连接'
  }
})

export const serviceStatusTitle = computed(() => {
  switch (streamStatus.value) {
    case 'connected':
      if (healthError.value) return '健康检查失败'
      return health.value ? '服务在线' : '实时通道已连接'
    case 'connecting':
      return '正在连接'
    case 'reconnecting':
      return '连接中断'
    default:
      return '未连接'
  }
})

let inFlight = false

export async function checkHealth(): Promise<void> {
  if (inFlight) return
  inFlight = true
  try {
    health.value = await api.health()
    healthError.value = ''
  } catch (err) {
    healthError.value = err instanceof Error ? err.message : '健康检查失败'
  } finally {
    healthCheckedAt.value = new Date()
    inFlight = false
  }
}
