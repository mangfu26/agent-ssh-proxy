import { ref } from 'vue'
import { api } from '../api/endpoints'
import type { Health } from '../api/types'

export const health = ref<Health | null>(null)
export const healthError = ref('')
export const healthCheckedAt = ref<Date | null>(null)

let timer: number | undefined
let inFlight = false
let started = false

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

export function startHealthPolling(): void {
  if (started) return
  started = true
  void checkHealth()
  timer = window.setInterval(() => {
    if (document.visibilityState === 'hidden') return
    void checkHealth()
  }, 30_000)
}

export function stopHealthPolling(): void {
  started = false
  if (timer) window.clearInterval(timer)
  timer = undefined
}
