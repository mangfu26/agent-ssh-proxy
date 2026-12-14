import { ref } from 'vue'

export type ToastKind = 'success' | 'error' | 'info' | 'warning'

export interface ToastItem {
  id: number
  kind: ToastKind
  title: string
  message?: string
}

const toasts = ref<ToastItem[]>([])
let nextId = 1

export function useToasts() {
  return toasts
}

export function dismissToast(id: number): void {
  toasts.value = toasts.value.filter((item) => item.id !== id)
}

export function pushToast(kind: ToastKind, title: string, message?: string): number {
  const id = nextId++
  toasts.value = [...toasts.value, { id, kind, title, message }]
  const ttl = kind === 'error' ? 8000 : kind === 'warning' ? 6000 : 4200
  window.setTimeout(() => dismissToast(id), ttl)
  return id
}

export const toast = {
  success: (title: string, message?: string) => pushToast('success', title, message),
  error: (title: string, message?: string) => pushToast('error', title, message),
  info: (title: string, message?: string) => pushToast('info', title, message),
  warning: (title: string, message?: string) => pushToast('warning', title, message),
}

export function errorMessage(err: unknown): string {
  if (err instanceof Error) return err.message
  if (typeof err === 'string') return err
  return '发生未知错误'
}
