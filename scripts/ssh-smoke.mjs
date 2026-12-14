// Real SSH end-to-end black-box check against an isolated, running service and
// the fixture container described in tests/ssh/README.md.
//
// Required environment:
//   ASP_URL, ASP_TOKEN,
//   SSH_TEST_USER, SSH_TEST_PASSWORD, SSH_TEST_KEY_FILE
// Optional:
//   SSH_TEST_HOST (default 127.0.0.1), SSH_TEST_PORT (default 12222),
//   SSH_SMOKE_DEADLINE_MS (default 300000, hard global deadline)
//
// The script creates its own terminals, profiles, host and credentials and
// removes them at the end. Audit events and task output are intentionally kept,
// so point ASP_URL at a service started with an isolated --data-dir.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { setTimeout as delay } from 'node:timers/promises'

const env = process.env
const missing = ['ASP_URL', 'ASP_TOKEN', 'SSH_TEST_USER', 'SSH_TEST_PASSWORD', 'SSH_TEST_KEY_FILE']
  .filter(name => !env[name])
if (missing.length > 0) {
  console.error(`Missing required environment: ${missing.join(', ')}. See tests/ssh/README.md.`)
  process.exit(2)
}

const base = env.ASP_URL.replace(/\/$/, '')
const token = env.ASP_TOKEN
const sshHost = env.SSH_TEST_HOST || '127.0.0.1'
const sshPort = Number(env.SSH_TEST_PORT || 12222)
const sshUser = env.SSH_TEST_USER
const sshPassword = env.SSH_TEST_PASSWORD
const keyFile = env.SSH_TEST_KEY_FILE
if (!Number.isInteger(sshPort) || sshPort <= 0 || sshPort > 65535) {
  console.error(`SSH_TEST_PORT is not a valid port: ${env.SSH_TEST_PORT}`)
  process.exit(2)
}

const deadlineMs = Number(env.SSH_SMOKE_DEADLINE_MS || 300_000)
const deadline = Date.now() + deadlineMs

let checks = 0
const createdTerminals = []
const createdProfiles = []
const createdHosts = []
const createdCredentials = []

const is2xx = status => status >= 200 && status < 300

function brief(value) {
  const text = typeof value === 'string' ? value : JSON.stringify(value)
  if (text === undefined) return String(value)
  return text.length > 800 ? `${text.slice(0, 800)}…` : text
}

function check(condition, message) {
  assert.ok(condition, message)
  checks++
  console.log(`PASS ${message}`)
}

function expect2xx(response, label) {
  assert.ok(is2xx(response.status), `${label}: expected 2xx, got HTTP ${response.status} ${brief(response.data)}`)
}

function expectStatus(response, expected, label) {
  assert.equal(response.status, expected, `${label}: expected HTTP ${expected}, got HTTP ${response.status} ${brief(response.data)}`)
  checks++
  console.log(`PASS ${label} (HTTP ${response.status})`)
}

// Quiet variant for polling loops: throws with the same detail but does not log
// a PASS line on every poll.
function expectStatusQuiet(response, expected, label) {
  assert.equal(response.status, expected, `${label}: expected HTTP ${expected}, got HTTP ${response.status} ${brief(response.data)}`)
}

// Watchdog: last-resort hard stop so a stuck request or poll loop can never
// leave the run hanging forever.
const watchdog = setTimeout(() => {
  console.error(`FAIL global deadline of ${deadlineMs}ms exceeded; aborting`)
  process.exit(1)
}, deadlineMs + 5_000)
watchdog.unref?.()

async function request(path, { method = 'GET', body, authenticated = true, deadlineFree = false } = {}) {
  const now = Date.now()
  if (!deadlineFree && now >= deadline) {
    throw new Error(`global deadline of ${deadlineMs}ms exceeded before ${method} ${path}`)
  }
  const timeout = deadlineFree ? 3_000 : Math.max(1_000, Math.min(deadline - now, 20_000))
  let response
  try {
    response = await fetch(base + path, {
      method,
      headers: {
        ...(authenticated ? { Authorization: `Bearer ${token}` } : {}),
        ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: AbortSignal.timeout(timeout),
    })
  } catch (error) {
    const cause = error?.cause?.code || error?.message || String(error)
    throw new Error(`${method} ${base}${path}: request failed (${cause})`)
  }
  const text = await response.text()
  let data
  try { data = text === '' ? null : JSON.parse(text) } catch { data = text }
  return { status: response.status, headers: response.headers, data }
}

const FINAL_TASK_STATUSES = new Set(['succeeded', 'failed', 'rejected', 'cancelled', 'expired', 'unknown'])
const taskOf = data => (data && typeof data === 'object' && data.task ? data.task : data)
const terminalOf = data => (data && typeof data === 'object' && data.terminal ? data.terminal : data)

async function createResource(resource, payload, label) {
  const response = await request(`/api/${resource}`, { method: 'POST', body: payload })
  expect2xx(response, `create ${label}`)
  check(response.data && typeof response.data.id === 'string' && response.data.id.length > 0,
    `create ${label} returns id: ${brief(response.data)}`)
  return response.data
}

async function listTerminals() {
  const response = await request('/api/terminals')
  expectStatusQuiet(response, 200, 'list terminals')
  assert.ok(Array.isArray(response.data), `terminals list is not an array: ${brief(response.data)}`)
  return response.data
}

async function terminalStatus(id) {
  return (await listTerminals()).find(terminal => terminal.id === id)
}

async function waitTerminalIdle(id, { timeout = 20_000, label = `terminal ${id}` } = {}) {
  const until = Date.now() + timeout
  for (;;) {
    const terminal = await terminalStatus(id)
    if (terminal && terminal.status === 'idle') return terminal
    if (terminal && ['closed', 'disconnected'].includes(terminal.status)) {
      throw new Error(`${label}: became ${terminal.status}, expected idle: ${brief(terminal)}`)
    }
    if (Date.now() > until) {
      throw new Error(`${label}: not idle after ${timeout}ms: ${brief(terminal)}`)
    }
    await delay(150)
  }
}

async function openTerminal(profileId, title) {
  const response = await request('/api/terminals', { method: 'POST', body: { profile_id: profileId, title } })
  expect2xx(response, `open terminal "${title}"`)
  const terminal = terminalOf(response.data)
  check(terminal && typeof terminal.id === 'string', `open terminal "${title}" returns id: ${brief(response.data)}`)
  createdTerminals.push(terminal.id)
  return terminal
}

async function getTask(id) {
  return request(`/api/tasks/${id}`)
}

async function waitTask(id, { timeout = 30_000, label = `task ${id}` } = {}) {
  const until = Date.now() + timeout
  let last
  for (;;) {
    const response = await getTask(id)
    expectStatusQuiet(response, 200, `${label} status`)
    last = taskOf(response.data)
    if (!last || typeof last.status !== 'string') {
      throw new Error(`${label}: unexpected task payload: ${brief(response.data)}`)
    }
    if (FINAL_TASK_STATUSES.has(last.status)) {
      checks++
      console.log(`PASS ${label} finished as ${last.status}${last.exit_code === undefined ? '' : ` (exit_code ${last.exit_code})`}`)
      return last
    }
    if (Date.now() > until) {
      throw new Error(`${label}: still ${last.status} after ${timeout}ms: ${brief(last)}`)
    }
    await delay(250)
  }
}

async function waitUntilTaskStatus(id, statuses, { timeout = 20_000, label = `task ${id}` } = {}) {
  const until = Date.now() + timeout
  let last
  for (;;) {
    const response = await getTask(id)
    expectStatusQuiet(response, 200, `${label} status`)
    last = taskOf(response.data)
    if (last && statuses.includes(last.status)) {
      checks++
      console.log(`PASS ${label} reached ${last.status}`)
      return last
    }
    if (last && FINAL_TASK_STATUSES.has(last.status)) {
      throw new Error(`${label}: finished as ${last.status} before reaching ${statuses.join('/')}: ${brief(last)}`)
    }
    if (Date.now() > until) {
      throw new Error(`${label}: not ${statuses.join('/')} after ${timeout}ms (currently ${last?.status}): ${brief(last)}`)
    }
    await delay(100)
  }
}

async function taskOutput(id) {
  let offset = 0
  let data = ''
  let pages = 0
  for (; pages < 200; pages++) {
    const response = await request(`/api/tasks/${id}/output?offset=${offset}&limit=65536`)
    expectStatusQuiet(response, 200, `task ${id} output @${offset}`)
    assert.equal(typeof response.data?.data, 'string',
      `task ${id} output @${offset}: data is not a string: ${brief(response.data)}`)
    data += response.data.data
    if (!response.data.has_more) {
      checks++
      console.log(`PASS task ${id} output collected: ${pages + 1} page(s), ${data.length} bytes`)
      return data
    }
    const next = response.data.next_offset
    assert.ok(typeof next === 'number' && next > offset,
      `task ${id} output @${offset}: next_offset must advance, got ${brief(response.data)}`)
    assert.ok(next <= data.length + 1, `task ${id} output @${offset}: next_offset out of range: ${brief(response.data)}`)
    offset = next
  }
  throw new Error(`task ${id}: output did not terminate after 200 pages`)
}

async function submitTask(terminalId, command, { purpose = 'ssh e2e smoke', requestId = randomUUID() } = {}) {
  const response = await request('/api/tasks', {
    method: 'POST',
    body: { terminal_id: terminalId, command, purpose, request_id: requestId },
  })
  expect2xx(response, `submit task (${purpose})`)
  const task = taskOf(response.data)
  check(task && typeof task.id === 'string', `submit task returns task id: ${brief(response.data)}`)
  return { task, requestId }
}

async function runTask(terminalId, command, options = {}) {
  const { purpose = 'ssh e2e smoke', settleTerminal = true } = options
  const { task, requestId } = await submitTask(terminalId, command, { purpose })
  const final = await waitTask(task.id, { label: `task ${purpose}` })
  const output = await taskOutput(task.id)
  if (settleTerminal) await waitTerminalIdle(terminalId)
  return { task: final, output, requestId }
}

async function testProfile(profileId, trustFingerprint) {
  const body = trustFingerprint ? { trust_fingerprint: trustFingerprint } : {}
  return request(`/api/profiles/${profileId}/test`, { method: 'POST', body })
}

function occurrences(haystack, needle) {
  return haystack.split(needle).length - 1
}

function removeTracked(list, id) {
  const index = list.indexOf(id)
  if (index !== -1) list.splice(index, 1)
}

async function remove(resource, id, label) {
  try {
    const response = await request(`/api/${resource}/${id}`, { method: 'DELETE', deadlineFree: true })
    if (response.status === 404) {
      console.log(`INFO ${label}: already absent`)
      return
    }
    expect2xx(response, `${label}: delete`)
    console.log(`PASS ${label}: deleted`)
  } catch (error) {
    console.error(`CLEANUP FAIL ${label}: ${error.message}`)
    process.exitCode = 1
  }
}

async function main() {
  const health = await request('/healthz', { authenticated: false })
  expectStatus(health, 200, 'healthz')
  check(health.data?.status === 'ok', `healthz reports status ok: ${brief(health.data)}`)

  const settings = await request('/api/settings')
  expectStatus(settings, 200, 'settings')
  check(settings.data?.max_terminals_per_host === 10,
    `settings report max_terminals_per_host=10: ${brief(settings.data)}`)
  console.log(`INFO service data_dir=${settings.data?.data_dir} (must be an isolated test instance)`)

  for (const resource of ['terminals', 'tasks', 'credentials', 'hosts', 'profiles']) {
    const response = await request(`/api/${resource}`)
    expectStatus(response, 200, `list ${resource}`)
    check(Array.isArray(response.data), `${resource} returns an array: ${brief(response.data)}`)
  }

  const privateKey = await readFile(keyFile, 'utf8')
  check(privateKey.includes('PRIVATE KEY'), `SSH_TEST_KEY_FILE contains a private key: ${keyFile}`)

  const suffix = randomUUID().slice(0, 8)

  // --- resources -----------------------------------------------------------
  const passwordCredential = await createResource('credentials',
    { name: `ssh smoke password ${suffix}`, type: 'password', password: sshPassword }, 'password credential')
  createdCredentials.push(passwordCredential.id)
  check(!JSON.stringify(passwordCredential).includes(sshPassword), 'credential response does not disclose password')

  const keyCredential = await createResource('credentials',
    { name: `ssh smoke key ${suffix}`, type: 'private_key', private_key: privateKey }, 'private key credential')
  createdCredentials.push(keyCredential.id)

  const badPasswordCredential = await createResource('credentials',
    { name: `ssh smoke bad ${suffix}`, type: 'password', password: `wrong-${randomUUID()}` }, 'wrong password credential')
  createdCredentials.push(badPasswordCredential.id)

  const host = await createResource('hosts',
    { name: `ssh smoke ${suffix}`, address: sshHost, port: sshPort, notes: 'ephemeral ssh fixture' }, 'host')
  createdHosts.push(host.id)

  async function createProfile(name, credentialId) {
    const profile = await createResource('profiles',
      { name, host_id: host.id, username: sshUser, credential_id: credentialId, init_script: '' }, `profile "${name}"`)
    createdProfiles.push(profile.id)
    return profile
  }

  const passwordProfile = await createProfile(`ssh smoke password ${suffix}`, passwordCredential.id)
  const keyProfile = await createProfile(`ssh smoke key ${suffix}`, keyCredential.id)
  const badPasswordProfile = await createProfile(`ssh smoke bad ${suffix}`, badPasswordCredential.id)

  // --- host key trust and both authentication methods ----------------------
  const untrusted = await testProfile(passwordProfile.id)
  expectStatus(untrusted, 409, 'password profile first test')
  check(untrusted.data?.code === 'host_key_untrusted',
    `first test reports host_key_untrusted: ${brief(untrusted.data)}`)
  const fingerprint = untrusted.data?.fingerprint
  check(typeof fingerprint === 'string' && fingerprint.length > 0,
    `untrusted response includes fingerprint: ${brief(untrusted.data)}`)

  const wrongTrust = await testProfile(passwordProfile.id, `SHA256:${'A'.repeat(43)}`)
  check(!is2xx(wrongTrust.status),
    `mismatched trust fingerprint is rejected: HTTP ${wrongTrust.status} ${brief(wrongTrust.data)}`)

  const stillUntrusted = await testProfile(passwordProfile.id)
  expectStatus(stillUntrusted, 409, 'mismatched fingerprint did not persist trust')
  check(stillUntrusted.data?.code === 'host_key_untrusted',
    `still host_key_untrusted after wrong fingerprint: ${brief(stillUntrusted.data)}`)

  const trusted = await testProfile(passwordProfile.id, fingerprint)
  expect2xx(trusted, 'password profile test with trusted fingerprint')
  check(!trusted.data?.error, `trusted password test reports no error: ${brief(trusted.data)}`)

  let keyTest = await testProfile(keyProfile.id)
  if (keyTest.status === 409) {
    check(keyTest.data?.code === 'host_key_untrusted',
      `key profile trust challenge is host_key_untrusted: ${brief(keyTest.data)}`)
    keyTest = await testProfile(keyProfile.id, keyTest.data?.fingerprint)
  }
  expect2xx(keyTest, 'private key profile test')
  check(!keyTest.data?.error, `trusted private key test reports no error: ${brief(keyTest.data)}`)

  let badTest = await testProfile(badPasswordProfile.id)
  if (badTest.status === 409 && badTest.data?.code === 'host_key_untrusted') {
    badTest = await testProfile(badPasswordProfile.id, badTest.data.fingerprint)
  }
  check(badTest.status >= 400, `wrong password cannot connect: HTTP ${badTest.status} ${brief(badTest.data)}`)
  check(typeof badTest.data?.error === 'string' && badTest.data.error.length > 0,
    `wrong password error body includes error: ${brief(badTest.data)}`)

  // --- stateful terminal: cd / export / UTF-8 ------------------------------
  const mainTerminal = await openTerminal(passwordProfile.id, `ssh smoke main ${suffix}`)
  await waitTerminalIdle(mainTerminal.id)

  const mark = `中文标记-${randomUUID().slice(0, 8)}`
  const setState = await runTask(mainTerminal.id,
    String.raw`cd /tmp && export ASP_SMOKE_MARK='${mark}'`, { purpose: 'state setup' })
  check(setState.task.status === 'succeeded' && setState.task.exit_code === 0,
    `state setup task succeeds: ${brief(setState.task)}`)

  const readState = await runTask(mainTerminal.id,
    String.raw`pwd; printf 'MARK=%s\n' "$ASP_SMOKE_MARK"`, { purpose: 'state readback' })
  check(/(?:^|\n)\/tmp(?:\r?\n|$)/.test(readState.output),
    `working directory persisted across tasks: output=${brief(readState.output)}`)
  check(readState.output.includes(`MARK=${mark}`),
    `exported variable persisted and UTF-8 round-trips: output=${brief(readState.output)}`)

  // --- non-zero exit code (false, not exit) --------------------------------
  const nonzero = await runTask(mainTerminal.id, 'false', { purpose: 'non-zero exit' })
  check(nonzero.task.exit_code === 1, `non-zero command reports exit_code 1: ${brief(nonzero.task)}`)
  check(nonzero.task.status === 'failed', `non-zero command task status is failed: ${brief(nonzero.task)}`)

  // --- request idempotency -------------------------------------------------
  const idemRequestId = randomUUID()
  const firstIdem = await submitTask(mainTerminal.id, String.raw`printf 'idem-ok\n'`,
    { purpose: 'idempotency first', requestId: idemRequestId })
  const secondIdem = await submitTask(mainTerminal.id, String.raw`printf 'idem-ok\n'`,
    { purpose: 'idempotency replay', requestId: idemRequestId })
  check(firstIdem.task.id === secondIdem.task.id,
    `duplicate request_id reuses task id (${firstIdem.task.id} vs ${secondIdem.task.id})`)

  const idemFinal = await waitTask(firstIdem.task.id, { label: 'idempotency task' })
  check(idemFinal.status === 'succeeded' && idemFinal.exit_code === 0,
    `idempotent task succeeds: ${brief(idemFinal)}`)
  const idemOutput = await taskOutput(firstIdem.task.id)
  check(occurrences(idemOutput, 'idem-ok') === 1,
    `duplicate request_id executed once: output=${brief(idemOutput)}`)
  await waitTerminalIdle(mainTerminal.id)

  // --- concurrency: one task at a time per terminal ------------------------
  const sleeper = await submitTask(mainTerminal.id, 'sleep 5', { purpose: 'busy sleep' })
  await waitUntilTaskStatus(sleeper.task.id, ['running'], { label: 'sleep 5 task' })
  const busy = await request('/api/tasks', {
    method: 'POST',
    body: { terminal_id: mainTerminal.id, command: String.raw`printf 'second\n'`, purpose: 'busy probe', request_id: randomUUID() },
  })
  check(busy.status === 409, `second task on busy terminal rejected with 409: HTTP ${busy.status} ${brief(busy.data)}`)
  check(typeof busy.data?.error === 'string', `busy rejection body includes error: ${brief(busy.data)}`)
  const sleeperFinal = await waitTask(sleeper.task.id, { timeout: 60_000, label: 'sleep 5 task' })
  check(sleeperFinal.status === 'succeeded' && sleeperFinal.exit_code === 0,
    `sleep 5 task completes after rejection: ${brief(sleeperFinal)}`)
  await waitTerminalIdle(mainTerminal.id)

  // --- interrupt: real non-zero finish and shell recovery ------------------
  const longTask = await submitTask(mainTerminal.id, 'sleep 30', { purpose: 'interrupt target' })
  await waitUntilTaskStatus(longTask.task.id, ['running'], { label: 'sleep 30 task' })
  const interrupt = await request(`/api/tasks/${longTask.task.id}/interrupt`, { method: 'POST', body: {} })
  expect2xx(interrupt, 'interrupt running task')
  const stopped = await waitTask(longTask.task.id, { timeout: 30_000, label: 'interrupted task' })
  check(['failed', 'cancelled'].includes(stopped.status),
    `interrupted task finishes as failed/cancelled: ${brief(stopped)}`)
  check(typeof stopped.exit_code === 'number' && stopped.exit_code !== 0,
    `interrupted task has non-zero exit code: ${brief(stopped)}`)
  await waitTerminalIdle(mainTerminal.id)

  const recovery = await runTask(mainTerminal.id, String.raw`printf 'after-interrupt\n'`, { purpose: 'exit code 0 after interrupt' })
  check(recovery.task.status === 'succeeded' && recovery.task.exit_code === 0,
    `terminal accepts commands after interrupt: ${brief(recovery.task)}`)
  check(recovery.output.includes('after-interrupt'),
    `post-interrupt output is real: output=${brief(recovery.output)}`)

  // --- second terminal has no shared shell state ---------------------------
  const secondTerminal = await openTerminal(passwordProfile.id, `ssh smoke second ${suffix}`)
  await waitTerminalIdle(secondTerminal.id)
  const fallbackVar = '${ASP_SMOKE_MARK:-}'
  const isolated = await runTask(secondTerminal.id,
    String.raw`printf 'PWD=%s\nMARK=[%s]\n' "$PWD" "${fallbackVar}"`, { purpose: 'isolation check' })
  const pwdLine = /(?:^|\n)PWD=([^\r\n]*)/.exec(isolated.output)
  check(pwdLine !== null, `second terminal prints PWD: output=${brief(isolated.output)}`)
  check(pwdLine[1] !== '/tmp', `second terminal starts outside /tmp (got ${pwdLine[1]})`)
  check(isolated.output.includes('MARK=[]'),
    `second terminal does not inherit exported variable: output=${brief(isolated.output)}`)

  // --- exit in a shell: unknown result, service stays alive ---------------
  const exitTerminal = await openTerminal(passwordProfile.id, `ssh smoke exit ${suffix}`)
  await waitTerminalIdle(exitTerminal.id)
  const exitTask = await submitTask(exitTerminal.id, 'exit', { purpose: 'shell exit' })
  const exitFinal = await waitTask(exitTask.task.id, { timeout: 30_000, label: 'exit task' })
  check(exitFinal.status === 'unknown',
    `exit yields unknown result rather than fake success: ${brief(exitFinal)}`)

  const afterExitHealth = await request('/healthz', { authenticated: false })
  expectStatus(afterExitHealth, 200, 'service alive after remote exit')
  const exitTerminalState = await terminalStatus(exitTerminal.id)
  check(exitTerminalState && ['disconnected', 'closed', 'unknown'].includes(exitTerminalState.status),
    `exit terminal marked disconnected/closed: ${brief(exitTerminalState)}`)
  const closeExitTerminal = await request(`/api/terminals/${exitTerminal.id}`, { method: 'DELETE' })
  check(is2xx(closeExitTerminal.status) || closeExitTerminal.status === 404,
    `disconnected terminal can be closed: HTTP ${closeExitTerminal.status} ${brief(closeExitTerminal.data)}`)
  if (is2xx(closeExitTerminal.status) || closeExitTerminal.status === 404) {
    removeTracked(createdTerminals, exitTerminal.id)
  }

  // --- 10 terminals per host, 11th rejected -------------------------------
  let attempts = 0
  for (;;) {
    const openOnHost = (await listTerminals())
      .filter(terminal => terminal.host_id === host.id && terminal.status !== 'closed')
    if (openOnHost.length >= 10) break
    if (++attempts > 12) {
      throw new Error(`could not reach 10 active terminals on host: ${brief(openOnHost)}`)
    }
    const terminal = await openTerminal(passwordProfile.id, `ssh smoke limit ${suffix} ${openOnHost.length + 1}`)
    await waitTerminalIdle(terminal.id)
  }

  const overflow = await request('/api/terminals', {
    method: 'POST',
    body: { profile_id: passwordProfile.id, title: `ssh smoke overflow ${suffix}` },
  })
  check(overflow.status === 409, `11th terminal rejected with 409: HTTP ${overflow.status} ${brief(overflow.data)}`)
  const overflowTerminal = terminalOf(overflow.data)
  if (overflowTerminal && typeof overflowTerminal.id === 'string') {
    // Defensive: never leave an unexpected terminal behind.
    createdTerminals.push(overflowTerminal.id)
  }

  const extras = createdTerminals.filter(id => id !== mainTerminal.id && id !== secondTerminal.id)
  for (const id of extras) {
    const response = await request(`/api/terminals/${id}`, { method: 'DELETE' })
    expect2xx(response, `close extra terminal ${id}`)
    removeTracked(createdTerminals, id)
  }

  const afterLimit = await runTask(mainTerminal.id, String.raw`printf 'limit-done\n'`, { purpose: 'main terminal still usable' })
  check(afterLimit.output.includes('limit-done'), `main terminal still usable after limit test: output=${brief(afterLimit.output)}`)

  console.log(`\n${checks} checks passed. Terminals will be closed and temporary resources deleted; audit output is kept.`)
}

try {
  await main()
} catch (error) {
  console.error(`FAIL ${error.message}`)
  if (error.stack) console.error(error.stack)
  process.exitCode = 1
} finally {
  // Cleanup must still run after the global deadline trips.
  clearTimeout(watchdog)
  for (const id of [...createdTerminals]) {
    await remove('terminals', id, `terminal ${id}`)
  }
  for (const id of createdProfiles) {
    await remove('profiles', id, `profile ${id}`)
  }
  for (const id of createdHosts) {
    await remove('hosts', id, `host ${id}`)
  }
  for (const id of createdCredentials) {
    await remove('credentials', id, `credential ${id}`)
  }
  watchdog.unref?.()
}
