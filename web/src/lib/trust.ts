import { ApiError } from '../api/client'
import { api } from '../api/endpoints'
import type { Host, Profile } from '../api/types'
import { confirmFingerprint } from './dialogs'

export interface TrustTestResult {
  ok: boolean
  cancelled: boolean
  data?: unknown
}

/**
 * Test a profile connection. Unknown or changed host keys are never trusted
 * automatically: the exact fingerprint returned by the server is shown and the
 * user must confirm. On confirmation the test is retried with that fingerprint.
 */
export async function testProfileInteractive(profile: Profile, host?: Host): Promise<TrustTestResult> {
  let trustedFingerprint: string | undefined

  for (let attempt = 0; attempt < 4; attempt += 1) {
    try {
      const data = await api.testProfile(profile.id, trustedFingerprint)
      return { ok: true, cancelled: false, data }
    } catch (err) {
      if (
        err instanceof ApiError &&
        err.fingerprint &&
        (err.code === 'host_key_untrusted' || err.code === 'host_key_changed')
      ) {
        const changed = err.code === 'host_key_changed'
        const accepted = await confirmFingerprint({
          address: host ? `${host.address}:${host.port}` : `主机 ${profile.host_id}`,
          profileName: profile.name,
          fingerprint: err.fingerprint,
          previous: changed ? host?.host_key || undefined : undefined,
          changed,
        })
        if (!accepted) return { ok: false, cancelled: true }
        trustedFingerprint = err.fingerprint
        continue
      }
      throw err
    }
  }
  throw new Error('主机指纹确认后仍未通过验证，请检查服务端日志。')
}

export function testResultMessage(data: unknown): string {
  if (data && typeof data === 'object') {
    const record = data as Record<string, unknown>
    for (const key of ['message', 'detail', 'status']) {
      const value = record[key]
      if (typeof value === 'string' && value.trim()) return value
    }
    const latency = record.latency_ms ?? record.latency
    if (typeof latency === 'number') return `连接成功，耗时 ${latency} ms`
    const fingerprint = record.fingerprint
    if (typeof fingerprint === 'string' && fingerprint) return `认证成功 · ${fingerprint}`
  }
  return '连接测试通过'
}
