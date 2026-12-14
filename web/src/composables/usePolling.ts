import { onBeforeUnmount, onMounted } from 'vue'

export interface PollingOptions {
  /** Interval in milliseconds, or a function returning the next interval. */
  interval: number | (() => number)
  /** Run immediately on start. Defaults to false (the caller usually loads first). */
  immediate?: boolean
  /** Skip ticks while the document is hidden. Defaults to true. */
  pauseWhenHidden?: boolean
}

export interface PollingHandle {
  start: () => void
  stop: () => void
  trigger: (delay?: number) => void
  isRunning: () => boolean
}

/**
 * setTimeout-chain polling with an in-flight guard, so a slow request can never
 * overlap with the next tick. Cleans up automatically on unmount.
 */
export function usePolling(task: () => Promise<unknown> | unknown, options: PollingOptions): PollingHandle {
  let timer: number | undefined
  let active = false
  let inFlight = false
  let disposed = false

  const interval = () => (typeof options.interval === 'function' ? options.interval() : options.interval)
  const pauseWhenHidden = options.pauseWhenHidden !== false

  const schedule = (delay?: number) => {
    if (!active || disposed) return
    if (timer !== undefined) window.clearTimeout(timer)
    timer = window.setTimeout(run, delay ?? interval())
  }

  const run = async () => {
    timer = undefined
    if (!active || disposed) return
    if (pauseWhenHidden && document.visibilityState === 'hidden') {
      schedule()
      return
    }
    if (inFlight) {
      schedule()
      return
    }
    inFlight = true
    try {
      await task()
    } catch {
      // Callers surface errors in their own state; polling must keep going.
    } finally {
      inFlight = false
      schedule()
    }
  }

  const onVisibility = () => {
    if (!active || disposed) return
    if (document.visibilityState === 'visible') schedule(200)
  }

  const start = () => {
    if (active || disposed) return
    active = true
    document.addEventListener('visibilitychange', onVisibility)
    if (options.immediate) schedule(0)
    else schedule()
  }

  const stop = () => {
    active = false
    if (timer !== undefined) window.clearTimeout(timer)
    timer = undefined
    document.removeEventListener('visibilitychange', onVisibility)
  }

  const trigger = (delay = 0) => {
    if (!active) return
    schedule(delay)
  }

  onMounted(() => {
    if (options.immediate) start()
  })

  onBeforeUnmount(() => {
    disposed = true
    stop()
  })

  return { start, stop, trigger, isRunning: () => active }
}
