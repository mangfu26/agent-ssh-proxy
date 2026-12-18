import { expireSession, getToken } from './client'
import type {
  AuditEntry,
  AutostartStatus,
  Credential,
  Host,
  Profile,
  Settings,
  Task,
  Terminal,
} from './types'

export type RealtimeStatus = 'offline' | 'connecting' | 'connected' | 'reconnecting'

export interface RealtimeEvent<T = unknown> {
  id: string | null
  type: string
  data: T
}

export interface TaskOutputPayload {
  task_id: string
  offset: number
  data: string
  next_offset: number
}

export interface ResyncPayload {
  reason: string
}

export interface RealtimePayloadMap {
  'host.created': Host
  'host.updated': Host
  'host.deleted': { id: string }
  'credential.created': Credential
  'credential.updated': Credential
  'credential.deleted': { id: string }
  'profile.created': Profile
  'profile.updated': Profile
  'profile.deleted': { id: string }
  'settings.updated': Settings
  'autostart.updated': AutostartStatus
  'terminal.created': Terminal
  'terminal.updated': Terminal
  'terminal.deleted': { id: string }
  'task.created': Task
  'task.updated': Task
  'task.output': TaskOutputPayload
  'audit.created': AuditEntry
  resync: ResyncPayload
}

export type RealtimeEventType = keyof RealtimePayloadMap
export type RealtimeHandler<T = unknown> = (payload: T, event: RealtimeEvent<T>) => void
export type StatusListener = (status: RealtimeStatus) => void

const RECONNECT_BASE_MS = 500
const RECONNECT_MAX_MS = 20_000

interface SseFrame {
  id: string | null
  event: string
  data: string
}

/**
 * Incremental SSE frame parser. Handles chunk splits inside lines, CRLF/LF/CR
 * line endings, multi-line data, comment lines, frames without data, and the
 * id/event fields. UTF-8 decoding is done by the stream reader in stream mode,
 * so a multi-byte character split across chunks is decoded correctly.
 */
export class SseParser {
  private buffer = ''
  private eventType = ''
  private dataLines: string[] = []
  private frameId: string | null = null
  private readonly onFrame: (frame: SseFrame) => void

  constructor(onFrame: (frame: SseFrame) => void) {
    this.onFrame = onFrame
  }

  feed(chunk: string): void {
    this.buffer += chunk
    this.process(false)
  }

  end(): void {
    this.process(true)
    this.buffer = ''
    this.eventType = ''
    this.dataLines = []
    this.frameId = null
  }

  private process(final: boolean): void {
    const buf = this.buffer
    let start = 0
    for (let i = 0; i < buf.length; i += 1) {
      const ch = buf[i]
      if (ch !== '\n' && ch !== '\r') continue
      // A trailing CR may be the first half of CRLF in the next chunk.
      if (ch === '\r' && i === buf.length - 1 && !final) break
      const line = buf.slice(start, i)
      let next = i + 1
      if (ch === '\r' && buf[next] === '\n') next += 1
      this.handleLine(line)
      i = next - 1
      start = next
    }
    this.buffer = final ? '' : buf.slice(start)
  }

  private handleLine(line: string): void {
    if (line === '') {
      this.dispatch()
      return
    }
    if (line.startsWith(':')) return
    const colon = line.indexOf(':')
    let field: string
    let value: string
    if (colon === -1) {
      field = line
      value = ''
    } else {
      field = line.slice(0, colon)
      value = line.slice(colon + 1)
      if (value.startsWith(' ')) value = value.slice(1)
    }
    if (field === 'event') {
      this.eventType = value
    } else if (field === 'data') {
      this.dataLines.push(value)
    } else if (field === 'id') {
      if (/^\d+$/.test(value)) this.frameId = value
    }
  }

  private dispatch(): void {
    const data = this.dataLines.join('\n')
    const event = this.eventType || 'message'
    const id = this.frameId
    this.eventType = ''
    this.dataLines = []
    this.frameId = null
    if (!data) return
    this.onFrame({ id, event, data })
  }
}

class RealtimeClient {
  private status: RealtimeStatus = 'offline'
  private active = false
  private runId = 0
  private abortController: AbortController | null = null
  private reconnectTimer: ReturnType<typeof setTimeout> | undefined
  private attempt = 0
  private lastEventIdValue: string | null = null
  private hadConnection = false
  private readonly handlers = new Map<string, Set<RealtimeHandler<unknown>>>()
  private readonly statusListeners = new Set<StatusListener>()

  getLastEventId(): string | null {
    return this.lastEventIdValue
  }

  getStatus(): RealtimeStatus {
    return this.status
  }

  start(): void {
    if (this.active) return
    if (!getToken()) {
      this.setStatus('offline')
      return
    }
    this.active = true
    this.attempt = 0
    this.runId += 1
    this.setStatus('connecting')
    void this.connect(this.runId)
  }

  restart(): void {
    this.clearTimer()
    if (this.abortController) {
      this.abortController.abort()
      this.abortController = null
    }
    this.runId += 1
    if (!getToken()) {
      this.active = false
      this.setStatus('offline')
      return
    }
    this.active = true
    this.attempt = 0
    this.setStatus('connecting')
    void this.connect(this.runId)
  }

  stop(): void {
    this.active = false
    this.runId += 1
    this.clearTimer()
    if (this.abortController) {
      this.abortController.abort()
      this.abortController = null
    }
    this.setStatus('offline')
  }

  onEvent<T = unknown>(type: string | string[], handler: RealtimeHandler<T>): () => void {
    const types = Array.isArray(type) ? type : [type]
    const wrapped: RealtimeHandler<unknown> = (payload, event) => {
      handler(payload as T, event as RealtimeEvent<T>)
    }
    for (const item of types) {
      let set = this.handlers.get(item)
      if (!set) {
        set = new Set()
        this.handlers.set(item, set)
      }
      set.add(wrapped)
    }
    let subscribed = true
    return () => {
      if (!subscribed) return
      subscribed = false
      for (const item of types) {
        const set = this.handlers.get(item)
        if (!set) continue
        set.delete(wrapped)
        if (set.size === 0) this.handlers.delete(item)
      }
    }
  }

  onStatus(listener: StatusListener): () => void {
    this.statusListeners.add(listener)
    listener(this.status)
    return () => {
      this.statusListeners.delete(listener)
    }
  }

  private async connect(runId: number): Promise<void> {
    if (runId !== this.runId || !this.active) return
    const token = getToken()
    if (!token) {
      this.stop()
      return
    }
    const controller = new AbortController()
    this.abortController = controller
    const headers: Record<string, string> = {
      Authorization: `Bearer ${token}`,
      Accept: 'text/event-stream',
    }
    if (this.lastEventIdValue) headers['Last-Event-ID'] = this.lastEventIdValue

    let response: Response
    try {
      response = await fetch('/api/events', {
        method: 'GET',
        headers,
        cache: 'no-store',
        signal: controller.signal,
      })
    } catch {
      if (runId !== this.runId || !this.active) return
      if (this.abortController === controller) this.abortController = null
      this.scheduleReconnect(runId)
      return
    }

    if (runId !== this.runId || !this.active) {
      try {
        await response.body?.cancel()
      } catch {
        // ignore stale response cleanup errors
      }
      return
    }

    if (response.status === 401) {
      try {
        await response.text()
      } catch {
        // ignore body cleanup errors
      }
      if (this.abortController === controller) this.abortController = null
      this.active = false
      this.runId += 1
      this.clearTimer()
      this.setStatus('offline')
      expireSession()
      return
    }

    const contentType = response.headers.get('content-type') ?? ''
    if (!response.ok || !response.body || !contentType.toLowerCase().startsWith('text/event-stream')) {
      try {
        await response.body?.cancel()
      } catch {
        // ignore body cleanup errors
      }
      if (this.abortController === controller) this.abortController = null
      this.scheduleReconnect(runId)
      return
    }

    // Reconnecting without any event cursor means events may have been missed
    // while offline (the server only replays when Last-Event-ID is present).
    const reconnectGap = this.hadConnection && !this.lastEventIdValue
    this.hadConnection = true
    this.attempt = 0
    this.setStatus('connected')
    if (reconnectGap) this.emitResync('reconnect_gap')

    const parser = new SseParser((frame) => this.handleFrame(frame))
    const reader = response.body.getReader()
    const decoder = new TextDecoder('utf-8')
    try {
      for (;;) {
        const { done, value } = await reader.read()
        if (runId !== this.runId || !this.active) {
          try {
            await reader.cancel()
          } catch {
            // ignore cancellation errors
          }
          break
        }
        if (done) {
          const tail = decoder.decode()
          if (tail) parser.feed(tail)
          parser.end()
          break
        }
        if (value) parser.feed(decoder.decode(value, { stream: true }))
      }
    } catch {
      // Stream read failed (network reset or abort); reconnect below if still active.
    }
    if (this.abortController === controller) this.abortController = null
    if (runId !== this.runId || !this.active) return
    this.scheduleReconnect(runId)
  }

  private scheduleReconnect(runId: number): void {
    if (runId !== this.runId || !this.active) return
    if (!getToken()) {
      this.stop()
      return
    }
    this.attempt += 1
    const exponential = Math.min(
      RECONNECT_MAX_MS,
      RECONNECT_BASE_MS * 2 ** Math.min(this.attempt - 1, 10),
    )
    const delay = Math.round(exponential * (0.75 + Math.random() * 0.5))
    this.setStatus('reconnecting')
    this.clearTimer()
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = undefined
      if (runId !== this.runId || !this.active) return
      void this.connect(runId)
    }, delay)
  }

  private handleFrame(frame: SseFrame): void {
    let payload: unknown
    try {
      payload = JSON.parse(frame.data)
    } catch {
      return
    }
    if (frame.id) this.lastEventIdValue = frame.id
    this.dispatch(frame.event, payload, frame.id)
  }

  private emitResync(reason: string): void {
    this.dispatch('resync', { reason }, null)
  }

  private dispatch(type: string, data: unknown, id: string | null): void {
    const event: RealtimeEvent = { id, type, data }
    const targets = new Set<RealtimeHandler<unknown>>()
    for (const key of [type, '*']) {
      const set = this.handlers.get(key)
      if (set) for (const handler of set) targets.add(handler)
    }
    for (const handler of targets) {
      try {
        handler(data, event)
      } catch (err) {
        console.error('[realtime] event handler failed', err)
      }
    }
  }

  private setStatus(next: RealtimeStatus): void {
    if (this.status === next) return
    this.status = next
    for (const listener of [...this.statusListeners]) {
      try {
        listener(next)
      } catch {
        // status listeners must never break the stream
      }
    }
  }

  private clearTimer(): void {
    if (this.reconnectTimer !== undefined) {
      clearTimeout(this.reconnectTimer)
      this.reconnectTimer = undefined
    }
  }
}

export const eventStream = new RealtimeClient()

export function onEvent<T = unknown>(
  type: string | string[],
  handler: RealtimeHandler<T>,
): () => void {
  return eventStream.onEvent(type, handler)
}

export function onRealtimeStatus(listener: StatusListener): () => void {
  return eventStream.onStatus(listener)
}
