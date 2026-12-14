const ESC = '\u001b'

// CSI / OSC / DCS / single-character escape sequences.
const escapePattern = new RegExp(
  `${ESC}\\[[0-?]*[ -/]*[@-~]` +
    `|${ESC}\\][^\\u0007]*(?:\\u0007|${ESC}\\\\)` +
    `|${ESC}[PX^_][\\s\\S]*?${ESC}\\\\` +
    `|${ESC}[@-_]`,
  'g',
)

export function stripAnsi(input: string): string {
  return input.replace(escapePattern, '')
}

/**
 * Display-only cleanup: removes ANSI escape sequences and collapses carriage
 * return progress lines. Raw output is always kept separately for download.
 */
export function sanitizeForDisplay(input: string): string {
  const stripped = stripAnsi(input).replace(/\r\n/g, '\n')
  if (!stripped.includes('\r')) return stripped
  return stripped
    .split('\n')
    .map((line) => {
      if (!line.includes('\r')) return line
      const parts = line.split('\r')
      return parts[parts.length - 1] ?? ''
    })
    .join('\n')
}

export function decodeChunk(data: unknown): string {
  if (typeof data === 'string') return data
  if (data && typeof data === 'object') {
    const maybe = data as { data?: unknown }
    if (typeof maybe.data === 'string') return maybe.data
  }
  return ''
}
