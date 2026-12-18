export type ApiErrorPayload = {
  error?: string
  code?: string
  fingerprint?: string
}

export class ApiError extends Error {
  readonly status: number
  readonly code?: string
  readonly fingerprint?: string
  readonly payload: unknown

  constructor(message: string, status: number, code?: string, fingerprint?: string, payload?: unknown) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fingerprint = fingerprint
    this.payload = payload
  }
}

export const TOKEN_KEY = 'agent-ssh-proxy.token'
export const authBus = new EventTarget()

let token: string | null = null

export function getToken(): string | null {
  return token
}

export function setToken(value: string | null): void {
  token = value ? value.trim() : null
  if (token) sessionStorage.setItem(TOKEN_KEY, token)
  else sessionStorage.removeItem(TOKEN_KEY)
}

export function loadStoredToken(): string | null {
  const stored = sessionStorage.getItem(TOKEN_KEY)
  token = stored ? stored : null
  return token
}

export function expireSession(): void {
  token = null
  sessionStorage.removeItem(TOKEN_KEY)
  authBus.dispatchEvent(new CustomEvent('expired'))
}

function parsePayload(text: string): unknown {
  if (!text) return undefined
  try {
    return JSON.parse(text) as unknown
  } catch {
    return text
  }
}

function messageFrom(payload: unknown, fallback: string): { message: string; code?: string; fingerprint?: string } {
  if (payload && typeof payload === 'object') {
    const obj = payload as ApiErrorPayload
    return {
      message: typeof obj.error === 'string' && obj.error ? obj.error : fallback,
      code: typeof obj.code === 'string' ? obj.code : undefined,
      fingerprint: typeof obj.fingerprint === 'string' ? obj.fingerprint : undefined,
    }
  }
  if (typeof payload === 'string' && payload.trim() && payload.length < 400) {
    return { message: payload.trim(), code: undefined, fingerprint: undefined }
  }
  return { message: fallback, code: undefined, fingerprint: undefined }
}

export async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  if (!token) {
    throw new ApiError('尚未连接服务，请先输入访问令牌。', 401, 'no_token')
  }
  const headers: Record<string, string> = { Authorization: `Bearer ${token}` }
  let payload: BodyInit | undefined
  if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
    payload = JSON.stringify(body)
  }

  let res: Response
  try {
    res = await fetch(path, { method, headers, body: payload, signal })
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    throw new ApiError('无法连接服务端，请确认服务正在运行。', 0, 'network_error')
  }

  const text = await res.text().catch(() => '')
  const data = parsePayload(text)

  if (res.status === 401) {
    expireSession()
    throw new ApiError('访问令牌无效或已过期，请重新连接。', 401, 'unauthorized', undefined, data)
  }

  if (!res.ok) {
    const info = messageFrom(data, `请求失败（HTTP ${res.status}）`)
    throw new ApiError(info.message, res.status, info.code, info.fingerprint, data)
  }

  if (res.status === 204 || text === '') {
    return undefined as T
  }
  return data as T
}

function buildQuery(params: Record<string, string | number | undefined | null>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && value !== '') search.set(key, String(value))
  }
  const qs = search.toString()
  return qs ? `?${qs}` : ''
}

export async function probeToken(candidate: string): Promise<{ ok: boolean; message: string; status: number }> {
  try {
    const res = await fetch('/api/settings', {
      headers: { Authorization: `Bearer ${candidate.trim()}` },
    })
    if (res.ok) return { ok: true, message: '', status: res.status }
    const text = await res.text().catch(() => '')
    const info = messageFrom(parsePayload(text), `验证失败（HTTP ${res.status}）`)
    return { ok: false, message: info.message, status: res.status }
  } catch {
    return { ok: false, message: '无法连接服务端，请确认服务正在运行。', status: 0 }
  }
}

export { buildQuery }
