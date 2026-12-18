// Development smoke check against an isolated, running instance.
// ASP_URL=http://127.0.0.1:8080 ASP_TOKEN=... node scripts/smoke.mjs
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'

const base = (process.env.ASP_URL || 'http://127.0.0.1:8080').replace(/\/$/, '')
const token = process.env.ASP_TOKEN
if (!token) throw new Error('Set ASP_TOKEN to the test service token. Use an isolated data directory.')

const created = { hosts: [], credentials: [], profiles: [] }
let checks = 0

async function request(path, { method = 'GET', body, authenticated = true, headers = {} } = {}) {
  const response = await fetch(base + path, {
    method,
    headers: {
      ...(authenticated ? { Authorization: `Bearer ${token}` } : {}),
      ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      ...headers,
    },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(20_000),
  })
  const text = await response.text()
  let data
  try { data = JSON.parse(text) } catch { data = text }
  return { status: response.status, headers: response.headers, data }
}

function check(condition, message) {
  assert.ok(condition, message)
  checks++
  console.log(`PASS ${message}`)
}

async function create(resource, payload) {
  const response = await request(`/api/${resource}`, { method: 'POST', body: payload })
  check(response.status >= 200 && response.status < 300 && response.data.id, `create ${resource}`)
  created[resource].push(response.data.id)
  return response.data
}

async function mcp(body, session) {
  const result = await request('/mcp', {
    method: 'POST',
    body,
    headers: {
      Accept: 'application/json, text/event-stream',
      ...(session ? { 'Mcp-Session-Id': session } : {}),
    },
  })
  if (typeof result.data === 'string') {
    const events = result.data.split(/\r?\n/)
      .filter(line => line.startsWith('data:'))
      .map(line => JSON.parse(line.slice(5).trim()))
    result.data = events.find(event => event.id === body.id) || events.at(-1)
  }
  return result
}

async function openSSE(headers = {}) {
  const controller = new AbortController()
  const connectTimer = setTimeout(() => controller.abort(), 10_000)
  let response
  try {
    response = await fetch(`${base}/api/events`, {
      method: 'GET',
      headers: {
        Authorization: `Bearer ${token}`,
        Accept: 'text/event-stream',
        ...headers,
      },
      signal: controller.signal,
    })
  } finally {
    clearTimeout(connectTimer)
  }
  if (response.status !== 200 || !response.body) {
    const text = await response.text().catch(() => '')
    controller.abort()
    throw new Error(`SSE open failed: HTTP ${response.status} ${text}`)
  }

  const frames = []
  const waiters = []
  let buffer = ''
  let closed = false

  function notify() {
    for (let i = waiters.length - 1; i >= 0; i -= 1) {
      const waiter = waiters[i]
      const found = frames.find((frame) => !frame.consumed && waiter.match(frame))
      if (found) {
        found.consumed = true
        waiters.splice(i, 1)
        clearTimeout(waiter.timer)
        waiter.resolve(found)
      }
    }
  }

  function handleBlock(block) {
    const lines = block.split('\n')
    let id = null
    let event = 'message'
    const dataLines = []
    for (const rawLine of lines) {
      const line = rawLine.endsWith('\r') ? rawLine.slice(0, -1) : rawLine
      if (!line || line.startsWith(':')) continue
      if (line.startsWith('id:')) id = line.slice(3).trim()
      else if (line.startsWith('event:')) event = line.slice(6).trim()
      else if (line.startsWith('data:')) {
        let value = line.slice(5)
        if (value.startsWith(' ')) value = value.slice(1)
        dataLines.push(value)
      }
    }
    if (dataLines.length === 0) return
    const text = dataLines.join('\n')
    let payload
    try {
      payload = JSON.parse(text)
    } catch {
      payload = text
    }
    frames.push({ id, event, payload, consumed: false })
    notify()
  }

  const reading = (async () => {
    const reader = response.body.getReader()
    const decoder = new TextDecoder()
    try {
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        let index
        while ((index = buffer.indexOf('\n\n')) !== -1) {
          const block = buffer.slice(0, index)
          buffer = buffer.slice(index + 2)
          handleBlock(block)
        }
      }
    } catch {
      // Stream aborted during cleanup or connection reset; handled by callers.
    }
  })()

  function waitFor(match, label, timeoutMs = 5000) {
    const existing = frames.find((frame) => !frame.consumed && match(frame))
    if (existing) {
      existing.consumed = true
      return Promise.resolve(existing)
    }
    return new Promise((resolve, reject) => {
      const waiter = { match, resolve, reject, timer: undefined }
      waiter.timer = setTimeout(() => {
        const index = waiters.indexOf(waiter)
        if (index >= 0) waiters.splice(index, 1)
        reject(new Error(`Timed out waiting for SSE ${label}`))
      }, timeoutMs)
      waiters.push(waiter)
    })
  }

  async function close() {
    closed = true
    controller.abort()
    await reading.catch(() => {})
  }

  return { response, waitFor, close }
}

try {
  const health = await request('/healthz', { authenticated: false })
  check(health.status === 200 && health.data.status === 'ok', 'public health endpoint')
  const page = await request('/', { authenticated: false })
  check(page.status === 200 && typeof page.data === 'string' && /<html/i.test(page.data), 'embedded web page')
  check((await request('/api/hosts', { authenticated: false })).status === 401, 'API requires token')
  check((await request('/api/hosts', { headers: { Authorization: 'Bearer invalid-token' } })).status === 401, 'invalid token rejected')
  check((await request('/api/hosts', { headers: { Origin: 'https://unrelated.invalid' } })).status === 403, 'foreign browser origin rejected')
  const unauthEvents = await request('/api/events', { authenticated: false })
  check(
    unauthEvents.status === 401 &&
      String(unauthEvents.headers.get('content-type') || '').startsWith('application/json') &&
      unauthEvents.data?.code === 'unauthorized',
    'SSE endpoint rejects missing token with JSON 401',
  )
  const badEvents = await request('/api/events', { headers: { Authorization: 'Bearer invalid-token' } })
  check(
    badEvents.status === 401 && badEvents.data?.code === 'unauthorized',
    'SSE endpoint rejects invalid token with JSON 401',
  )
  const settings = await request('/api/settings')
  check(settings.status === 200 && settings.data.max_terminals_per_host === 10, 'settings report terminal limit')
  // Read-only: never PUT /api/autostart from the smoke script, so the host's real
  // login registration is not modified.
  const autostart = await request('/api/autostart')
  check(
    autostart.status === 200 &&
      ['supported', 'enabled', 'mechanism', 'stale'].every(key => key in autostart.data),
    'autostart status is readable without changing registration',
  )

  for (const resource of ['hosts', 'credentials', 'profiles', 'terminals', 'tasks', 'audit']) {
    const result = await request(`/api/${resource}`)
    check(result.status === 200 && Array.isArray(result.data), `${resource} returns an array`)
  }

  const password = `smoke-secret-${randomUUID()}`
  const sse = await openSSE()
  let credential
  let host
  try {
    check(
      String(sse.response.headers.get('content-type') || '').startsWith('text/event-stream') &&
        sse.response.headers.get('x-accel-buffering') === 'no',
      'SSE stream responds with event-stream headers',
    )
    credential = await create('credentials', { name: 'Smoke credential', type: 'password', password })
    check(!JSON.stringify(credential).includes(password) && !('password' in credential), 'credential creation does not disclose secret')
    const credentialEvent = await sse.waitFor(
      (frame) => frame.event === 'credential.created' && frame.payload?.id === credential.id,
      'credential.created',
    )
    check(
      credentialEvent.id !== null && !JSON.stringify(credentialEvent.payload).includes(password),
      'SSE credential.created does not disclose secret',
    )
    host = await create('hosts', { name: 'Smoke host', address: '127.0.0.1', port: 1, notes: 'Temporary smoke fixture' })
    const hostEvent = await sse.waitFor(
      (frame) => frame.event === 'host.created' && frame.payload?.id === host.id,
      'host.created',
    )
    check(
      hostEvent.payload?.address === '127.0.0.1' &&
        hostEvent.payload?.port === 1 &&
        hostEvent.payload?.notes === 'Temporary smoke fixture',
      'SSE host.created carries the Host payload',
    )
  } finally {
    await sse.close()
  }
  const profile = await create('profiles', {
    name: 'Smoke connection',
    host_id: host.id,
    username: 'smoke-user',
    credential_id: credential.id,
    init_script: '',
  })
  const replay = await openSSE({ 'Last-Event-ID': '0' })
  try {
    const replayed = await replay.waitFor(
      (frame) => frame.event === 'host.created' && frame.payload?.id === host.id,
      'replayed host.created',
    )
    check(
      replayed.id !== null && /^\d+$/.test(String(replayed.id)),
      'Last-Event-ID replays buffered events with ids',
    )
  } finally {
    await replay.close()
  }
  const stale = await openSSE({ 'Last-Event-ID': '999999999999' })
  try {
    const resyncEvent = await stale.waitFor((frame) => frame.event === 'resync', 'stale resync')
    check(
      resyncEvent.payload?.reason === 'last_event_id_stale' && /^\d+$/.test(String(resyncEvent.id)),
      'stale Last-Event-ID receives resync with a new cursor',
    )
  } finally {
    await stale.close()
  }
  const invalid = await openSSE({ 'Last-Event-ID': 'not-a-number' })
  try {
    const resyncEvent = await invalid.waitFor((frame) => frame.event === 'resync', 'invalid resync')
    check(
      resyncEvent.payload?.reason === 'invalid_last_event_id',
      'invalid Last-Event-ID receives resync',
    )
  } finally {
    await invalid.close()
  }
  const update = await request(`/api/credentials/${credential.id}`, {
    method: 'PUT',
    body: { name: 'Updated credential', type: 'password' },
  })
  check(update.status >= 200 && update.status < 300, 'credential metadata update without resubmitting secret')
  const referenced = await request(`/api/credentials/${credential.id}`, { method: 'DELETE' })
  check(referenced.status === 409, 'referenced credential deletion rejected')
  const listing = await request('/api/credentials')
  check(!JSON.stringify(listing.data).includes(password), 'credential listing does not disclose secret')
  const unknownTask = await request(`/api/tasks/${randomUUID()}`)
  check(unknownTask.status === 404, 'missing task returns 404')
  const audit = await request('/api/audit?limit=100')
  check(audit.data.some(event => event.host_id === host.id), 'host operation creates audit event')
  check(!JSON.stringify(audit.data).includes(password), 'audit does not disclose credential secret')

  const initialize = await mcp({
    jsonrpc: '2.0',
    id: 1,
    method: 'initialize',
    params: {
      protocolVersion: '2025-03-26',
      capabilities: {},
      clientInfo: { name: 'agent-ssh-proxy-smoke', version: '1.0.0' },
    },
  })
  check(initialize.status === 200 && initialize.data?.result?.serverInfo, 'MCP initialize')
  const session = initialize.headers.get('mcp-session-id')
  await mcp({ jsonrpc: '2.0', method: 'notifications/initialized' }, session)
  const tools = await mcp({ jsonrpc: '2.0', id: 2, method: 'tools/list', params: {} }, session)
  const names = tools.data?.result?.tools?.map(tool => tool.name) || []
  check(['hosts_list', 'profiles_list', 'terminals_open', 'commands_run', 'commands_output', 'commands_interrupt']
    .every(name => names.includes(name)), 'MCP exposes SSH operations')
  const call = await mcp({
    jsonrpc: '2.0', id: 3, method: 'tools/call',
    params: { name: 'hosts_list', arguments: {} },
  }, session)
  check(call.status === 200 && call.data?.result && !call.data.result.isError, 'MCP hosts_list invocation')
  console.log(`\n${checks} checks passed. Temporary resources will be removed.`)
} finally {
  for (const resource of ['profiles', 'hosts', 'credentials']) {
    for (const id of created[resource]) {
      const result = await request(`/api/${resource}/${id}`, { method: 'DELETE' })
      if (result.status < 200 || result.status >= 300) {
        console.error(`Cleanup failed for ${resource}/${id}: HTTP ${result.status}`)
        process.exitCode = 1
      }
    }
  }
}
