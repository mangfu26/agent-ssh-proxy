const dateTimeFormatter = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
})

const dateFormatter = new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
})

function parse(value?: string | null): Date | null {
  if (!value) return null
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? null : date
}

export function formatDateTime(value?: string | null): string {
  const date = parse(value)
  if (!date) return '—'
  return dateTimeFormatter.format(date)
}

export function formatShortDateTime(value?: string | null): string {
  const date = parse(value)
  if (!date) return '—'
  return dateFormatter.format(date)
}

export function relativeTime(value?: string | null): string {
  const date = parse(value)
  if (!date) return '—'
  const diff = Date.now() - date.getTime()
  const abs = Math.abs(diff)
  const future = diff < 0
  let text: string
  if (abs < 10_000) return future ? '即将' : '刚刚'
  if (abs < 60_000) text = `${Math.round(abs / 1000)} 秒`
  else if (abs < 3_600_000) text = `${Math.floor(abs / 60_000)} 分钟`
  else if (abs < 86_400_000) text = `${Math.floor(abs / 3_600_000)} 小时`
  else if (abs < 2_592_000_000) text = `${Math.floor(abs / 86_400_000)} 天`
  else return formatShortDateTime(value)
  return future ? `${text}后` : `${text}前`
}

export function shortId(id?: string | null, length = 8): string {
  if (!id) return '—'
  return id.length > length ? id.slice(0, length) : id
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

export function formatDuration(start?: string | null, end?: string | null): string {
  const from = parse(start)
  if (!from) return '—'
  const to = parse(end) ?? new Date()
  const ms = to.getTime() - from.getTime()
  if (ms < 0) return '—'
  if (ms < 1000) return '<1 秒'
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} 秒`
  if (ms < 3_600_000) return `${Math.floor(ms / 60_000)} 分 ${Math.floor((ms % 60_000) / 1000)} 秒`
  return `${Math.floor(ms / 3_600_000)} 小时 ${Math.floor((ms % 3_600_000) / 60_000)} 分`
}

export function hostKeyLabel(hostKey?: string | null): string {
  if (!hostKey) return '未记录'
  return hostKey
}
