import { ref } from 'vue'
import { authBus, getToken, loadStoredToken, probeToken, setToken } from '../api/client'

export const authed = ref(false)
/** Bumped whenever the token is explicitly saved or cleared, so live connections can follow it. */
export const authVersion = ref(0)

export function syncAuthed(): void {
  authed.value = Boolean(getToken())
}

export function captureTokenFromUrl(): boolean {
  const url = new URL(window.location.href)
  let candidate = ''

  const hash = url.hash.startsWith('#') ? url.hash.slice(1) : url.hash
  if (hash.startsWith('token=')) {
    candidate = hash.slice('token='.length)
  } else {
    const match = hash.match(/(?:^|&)token=([^&]*)/)
    if (match) candidate = match[1]
  }
  if (!candidate) return false

  let decoded = candidate
  try {
    decoded = decodeURIComponent(candidate)
  } catch {
    decoded = candidate
  }
  if (!decoded.trim()) return false

  saveToken(decoded)
  url.hash = ''
  history.replaceState(null, '', `${url.pathname}${url.search}`)
  return true
}

export function bootstrapAuth(): void {
  captureTokenFromUrl()
  if (!getToken()) loadStoredToken()
  syncAuthed()
}

export function saveToken(value: string): void {
  setToken(value)
  syncAuthed()
  authVersion.value += 1
}

export function forgetToken(): void {
  setToken(null)
  syncAuthed()
  authVersion.value += 1
}

export async function connectWithToken(value: string): Promise<{ ok: boolean; message: string; status: number }> {
  const result = await probeToken(value)
  if (result.ok) saveToken(value)
  return result
}

authBus.addEventListener('expired', () => {
  syncAuthed()
})
