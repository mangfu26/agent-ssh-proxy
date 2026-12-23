import { buildQuery, request } from './client'
import type {
  AuditEntry,
  AutostartInput,
  AutostartStatus,
  Credential,
  CredentialInput,
  Health,
  Host,
  HostInput,
  OutputChunk,
  Profile,
  ProfileInput,
  Settings,
  SettingsInput,
  Task,
  TaskFilters,
  TaskInput,
  TaskSummary,
  Terminal,
  TerminalListOptions,
} from './types'

export const api = {
  health(): Promise<Health> {
    return request<Health>('GET', '/healthz')
  },

  settings(): Promise<Settings> {
    return request<Settings>('GET', '/api/settings')
  },
  updateSettings(input: SettingsInput): Promise<Settings> {
    return request<Settings>('PUT', '/api/settings', input)
  },

  autostart(): Promise<AutostartStatus> {
    return request<AutostartStatus>('GET', '/api/autostart')
  },
  updateAutostart(input: AutostartInput): Promise<AutostartStatus> {
    return request<AutostartStatus>('PUT', '/api/autostart', input)
  },

  listHosts(): Promise<Host[]> {
    return request<Host[]>('GET', '/api/hosts')
  },
  createHost(input: HostInput): Promise<Host> {
    return request<Host>('POST', '/api/hosts', input)
  },
  updateHost(id: string, input: HostInput): Promise<Host> {
    return request<Host>('PUT', `/api/hosts/${encodeURIComponent(id)}`, input)
  },
  deleteHost(id: string): Promise<void> {
    return request<void>('DELETE', `/api/hosts/${encodeURIComponent(id)}`)
  },

  listCredentials(): Promise<Credential[]> {
    return request<Credential[]>('GET', '/api/credentials')
  },
  createCredential(input: CredentialInput): Promise<Credential> {
    return request<Credential>('POST', '/api/credentials', input)
  },
  updateCredential(id: string, input: CredentialInput): Promise<Credential> {
    return request<Credential>('PUT', `/api/credentials/${encodeURIComponent(id)}`, input)
  },
  deleteCredential(id: string): Promise<void> {
    return request<void>('DELETE', `/api/credentials/${encodeURIComponent(id)}`)
  },

  listProfiles(): Promise<Profile[]> {
    return request<Profile[]>('GET', '/api/profiles')
  },
  createProfile(input: ProfileInput): Promise<Profile> {
    return request<Profile>('POST', '/api/profiles', input)
  },
  updateProfile(id: string, input: ProfileInput): Promise<Profile> {
    return request<Profile>('PUT', `/api/profiles/${encodeURIComponent(id)}`, input)
  },
  deleteProfile(id: string): Promise<void> {
    return request<void>('DELETE', `/api/profiles/${encodeURIComponent(id)}`)
  },
  testProfile(id: string, trustFingerprint?: string): Promise<unknown> {
    return request<unknown>('POST', `/api/profiles/${encodeURIComponent(id)}/test`, {
      trust_fingerprint: trustFingerprint,
    })
  },

  listTerminals(options: TerminalListOptions = {}): Promise<Terminal[]> {
    return request<Terminal[]>(
      'GET',
      `/api/terminals${buildQuery({
        scope: options.scope,
        limit: options.limit,
        before: options.before,
      })}`,
    )
  },
  getTerminal(id: string): Promise<Terminal> {
    return request<Terminal>('GET', `/api/terminals/${encodeURIComponent(id)}`)
  },
  createTerminal(input: { profile_id: string; title?: string }): Promise<Terminal> {
    return request<Terminal>('POST', '/api/terminals', input)
  },
  deleteTerminal(id: string): Promise<void> {
    return request<void>('DELETE', `/api/terminals/${encodeURIComponent(id)}`)
  },

  listTasks(filters: TaskFilters = {}): Promise<Task[]> {
    return request<Task[]>(
      'GET',
      `/api/tasks${buildQuery({
        terminal_id: filters.terminal_id,
        host_id: filters.host_id,
        status: filters.status,
        limit: filters.limit,
        before: filters.before,
      })}`,
    )
  },
  taskSummary(): Promise<TaskSummary> {
    return request<TaskSummary>('GET', '/api/tasks/summary')
  },
  getTask(id: string): Promise<Task> {
    return request<Task>('GET', `/api/tasks/${encodeURIComponent(id)}`)
  },
  createTask(input: TaskInput): Promise<Task> {
    return request<Task>('POST', '/api/tasks', input)
  },
  interruptTask(id: string): Promise<unknown> {
    return request<unknown>('POST', `/api/tasks/${encodeURIComponent(id)}/interrupt`)
  },
  taskOutput(id: string, offset: number, limit: number): Promise<OutputChunk> {
    return request<OutputChunk>(
      'GET',
      `/api/tasks/${encodeURIComponent(id)}/output${buildQuery({ offset, limit })}`,
    )
  },

  listAudit(limit = 100, hostId?: string, beforeId?: number): Promise<AuditEntry[]> {
    return request<AuditEntry[]>(
      'GET',
      `/api/audit${buildQuery({ limit, host_id: hostId, before_id: beforeId })}`,
    )
  },
}
