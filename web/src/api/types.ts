export interface Host {
  id: string
  name: string
  address: string
  port: number
  notes: string
  host_key: string
  created_at: string
}

export interface HostInput {
  name: string
  address: string
  port?: number
  notes?: string
}

export type CredentialType = 'password' | 'private_key'

export interface Credential {
  id: string
  name: string
  type: CredentialType
  created_at: string
}

export interface CredentialInput {
  name: string
  type: CredentialType
  password?: string
  private_key?: string
  passphrase?: string
}

export interface Profile {
  id: string
  name: string
  host_id: string
  username: string
  credential_id: string
  init_script: string
  created_at: string
}

export interface ProfileInput {
  name: string
  host_id: string
  username: string
  credential_id: string
  init_script?: string
}

export type TerminalStatus = 'starting' | 'idle' | 'running' | 'disconnected' | 'closed'

export type TerminalScope = 'all' | 'open' | 'closed'

export interface TerminalListOptions {
  scope?: TerminalScope
  limit?: number
  before?: string
}

export interface Terminal {
  id: string
  host_id: string
  profile_id: string
  title: string
  status: TerminalStatus
  created_at: string
  last_activity: string
  current_task_id?: string | null
  last_error?: string
}

export type TaskStatus =
  | 'queued'
  | 'evaluating'
  | 'awaiting_approval'
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'rejected'
  | 'cancelled'
  | 'expired'
  | 'unknown'

export interface Task {
  id: string
  terminal_id: string
  host_id: string
  command: string
  purpose: string
  actor_id: string
  agent_id: string
  status: TaskStatus
  exit_code?: number | null
  created_at: string
  started_at?: string | null
  finished_at?: string | null
  error?: string | null
  /** Set by the server when only the tail of the raw output was kept. */
  output_truncated?: boolean
}

export interface TaskSummary {
  active: number
  awaiting_approval: number
  abnormal_24h: number
}

export interface TaskInput {
  terminal_id: string
  command: string
  purpose?: string
  actor_id?: string
  agent_id?: string
  request_id?: string
}

export interface AuditEntry {
  id: number
  type: string
  actor_id: string
  host_id?: string | null
  terminal_id?: string | null
  task_id?: string | null
  message: string
  created_at: string
}

export interface Settings {
  listen: string
  data_dir: string
  max_terminals_per_host: number
  version: string
  mcp_endpoint: string
  idle_timeout_minutes: number
  task_output_limit_mib: number
}

export interface SettingsInput {
  idle_timeout_minutes?: number
  max_terminals_per_host?: number
  task_output_limit_mib?: number
}

export type AutostartMechanism =
  | 'windows-run-key'
  | 'macos-launch-agent'
  | 'linux-systemd-user'
  | 'linux-xdg-autostart'

export interface AutostartStatus {
  supported: boolean
  enabled: boolean
  mechanism: AutostartMechanism | ''
  command: string
  current_command: string
  stale: boolean
  reason?: string
}

export interface AutostartInput {
  enabled: boolean
}

export interface Health {
  status: string
  version: string
}

export interface OutputChunk {
  data: string
  next_offset: number
  has_more: boolean
}

export interface TaskFilters {
  terminal_id?: string
  host_id?: string
  status?: string
  limit?: number
  before?: string
}
