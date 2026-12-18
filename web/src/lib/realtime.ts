import { getCurrentScope, onScopeDispose, ref, watch } from 'vue'
import {
  eventStream,
  onEvent,
  onRealtimeStatus,
  type RealtimeEvent,
  type RealtimeHandler,
  type RealtimeStatus,
} from '../api/events'
import { authVersion, authed } from './auth'

/** Shared connection status of the single SSE stream. */
export const streamStatus = ref<RealtimeStatus>('offline')
/** Last event id received from the stream (also updated by resync). */
export const lastEventId = ref<string | null>(null)

let initialized = false

/**
 * Wires the singleton SSE client to the auth state: connects after login or
 * token replacement, stops on logout / token expiry, and exposes shared state.
 * Call once from main.ts after bootstrapAuth().
 */
export function initRealtime(): void {
  if (initialized) return
  initialized = true

  onRealtimeStatus((status) => {
    streamStatus.value = status
  })
  onEvent('*', (_payload, event) => {
    if (event.id) lastEventId.value = event.id
  })

  let currentKey = ''
  watch(
    [authed, authVersion],
    ([isAuthed, version]) => {
      const key = isAuthed ? `on:${version}` : ''
      if (key === currentKey) return
      const wasOn = currentKey !== ''
      currentKey = key
      if (!key) eventStream.stop()
      else if (wasOn) eventStream.restart()
      else eventStream.start()
    },
    { immediate: true },
  )
}

/**
 * Subscribe to one or more realtime event types for the lifetime of the
 * current component scope. Returns an unsubscribe function as well.
 */
export function useStreamEvent<T = unknown>(
  type: string | string[],
  handler: RealtimeHandler<T>,
): () => void {
  const off = onEvent(type, handler)
  if (getCurrentScope()) onScopeDispose(off)
  return off
}

/**
 * Run a snapshot reload when the server (or a gapless reconnect fallback) asks
 * clients to resync. Bursts of resync signals are coalesced per component.
 */
export function useResync(handler: () => void, delay = 120): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined
  const off = onEvent('resync', () => {
    if (timer !== undefined) clearTimeout(timer)
    timer = setTimeout(() => {
      timer = undefined
      handler()
    }, delay)
  })
  const dispose = () => {
    off()
    if (timer !== undefined) {
      clearTimeout(timer)
      timer = undefined
    }
  }
  if (getCurrentScope()) onScopeDispose(dispose)
  return dispose
}

export type { RealtimeEvent, RealtimeStatus }
