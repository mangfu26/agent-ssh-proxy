import { ref } from 'vue'

export interface ConfirmOptions {
  title: string
  message: string
  detail?: string
  confirmText?: string
  cancelText?: string
  danger?: boolean
}

export interface TrustOptions {
  address: string
  profileName: string
  fingerprint: string
  previous?: string
  changed?: boolean
}

export type DialogState =
  | ({ kind: 'confirm' } & ConfirmOptions)
  | ({ kind: 'trust' } & TrustOptions)
  | null

export const dialogState = ref<DialogState>(null)

let resolver: ((value: boolean) => void) | null = null

function open(state: DialogState): Promise<boolean> {
  if (resolver) {
    const previous = resolver
    resolver = null
    previous(false)
  }
  dialogState.value = state
  return new Promise<boolean>((resolve) => {
    resolver = resolve
  })
}

export function resolveDialog(value: boolean): void {
  dialogState.value = null
  const pending = resolver
  resolver = null
  if (pending) pending(value)
}

export function confirmAction(options: ConfirmOptions): Promise<boolean> {
  return open({
    kind: 'confirm',
    confirmText: '确认',
    cancelText: '取消',
    danger: false,
    ...options,
  })
}

export function confirmFingerprint(options: TrustOptions): Promise<boolean> {
  return open({ kind: 'trust', ...options })
}
