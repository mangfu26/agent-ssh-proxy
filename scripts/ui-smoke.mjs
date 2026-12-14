// Optional development check; playwright-core is not a runtime dependency.
// Set ASP_URL, ASP_TOKEN, PLAYWRIGHT_MODULE (optional package file path),
// and BROWSER_EXECUTABLE (optional; uses installed Microsoft Edge by default).
import assert from 'node:assert/strict'
import { mkdir } from 'node:fs/promises'
import { isAbsolute, resolve } from 'node:path'
import { pathToFileURL } from 'node:url'

const modulePath = process.env.PLAYWRIGHT_MODULE || 'playwright-core'
const { chromium } = await import(isAbsolute(modulePath) ? pathToFileURL(modulePath).href : modulePath)
const token = process.env.ASP_TOKEN
if (!token) throw new Error('ASP_TOKEN is required; run against an isolated test instance.')
const url = (process.env.ASP_URL || 'http://127.0.0.1:8080').replace(/\/$/, '')
const outputDirectory = resolve(process.env.UI_ARTIFACTS || 'dist/ui-check')
await mkdir(outputDirectory, { recursive: true })
const browser = await chromium.launch({
  headless: true,
  ...(process.env.BROWSER_EXECUTABLE
    ? { executablePath: process.env.BROWSER_EXECUTABLE }
    : { channel: 'msedge' }),
})

const errors = []
const apiFailures = []
const pages = ['overview', 'hosts', 'credentials', 'terminals', 'tasks', 'audit', 'settings']
const fixtures = { profiles: [], hosts: [], credentials: [] }

async function submitResource(page, resource, action, method = 'POST', id = '') {
  const pending = page.waitForResponse(response =>
    new URL(response.url()).pathname === `/api/${resource}${id ? `/${id}` : ''}` &&
    response.request().method() === method)
  await action()
  const response = await pending
  assert.ok(response.ok(), `${method} ${resource}: HTTP ${response.status()} ${await response.text()}`)
  if (method === 'DELETE') return null
  const entity = await response.json()
  if (method === 'POST') fixtures[resource].push(entity.id)
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  return entity
}

try {
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } })
  const page = await context.newPage()
  page.on('pageerror', error => errors.push(error.message))
  page.on('response', response => {
    if (response.url().includes('/api/') && response.status() >= 400) {
      apiFailures.push(`${response.status()} ${new URL(response.url()).pathname}`)
    }
  })
  await page.goto(`${url}/#token=${encodeURIComponent(token)}`)
  await page.getByTestId('nav-overview').waitFor({ state: 'visible', timeout: 20_000 })
  assert.ok(!page.url().includes(token), 'Token must be removed from address bar')
  console.log('PASS token bootstrap and address-bar cleanup')

  for (const name of pages) {
    await page.getByTestId(`nav-${name}`).click()
    const content = page.getByTestId('page-content')
    await content.waitFor({ state: 'visible' })
    assert.ok((await content.innerText()).trim().length > 20, `${name} page should contain content`)
    await page.screenshot({ path: `${outputDirectory}/${name}.png`, fullPage: true })
    console.log(`PASS ${name} page`)
  }

  // Exercise actual forms and persistence without needing an SSH target.
  const suffix = Date.now().toString(36)
  const credentialName = `UI smoke ${suffix}`
  const hostName = `UI host ${suffix}`
  const profileName = `UI profile ${suffix}`
  await page.getByTestId('nav-credentials').click()
  await page.getByRole('button', { name: '新建凭据', exact: true }).click()
  await page.getByPlaceholder('例如：生产机 root 密码').fill(credentialName)
  await page.getByPlaceholder('输入 SSH 登录密码').fill(`throwaway-${suffix}`)
  const credential = await submitResource(page, 'credentials', () =>
    page.getByRole('button', { name: '创建凭据', exact: true }).click())
  const credentialRow = page.getByRole('row').filter({ hasText: credentialName })
  await credentialRow.getByRole('button', { name: '编辑', exact: true }).click()
  assert.equal(await page.getByPlaceholder('留空保持不变', { exact: true }).inputValue(), '', 'Editing must not reveal password')
  await page.getByPlaceholder('例如：生产机 root 密码').fill(`${credentialName} edited`)
  await submitResource(page, 'credentials', () =>
    page.getByRole('button', { name: '保存修改', exact: true }).click(), 'PUT', credential.id)
  console.log('PASS credential create/edit with secret hidden')

  await page.getByTestId('nav-hosts').click()
  await page.getByRole('button', { name: '添加主机', exact: true }).first().click()
  await page.getByPlaceholder('例如：生产 Web 节点').fill(hostName)
  await page.getByPlaceholder('10.0.0.12 或 example.internal').fill('127.0.0.1')
  await page.getByPlaceholder('22', { exact: true }).fill('1')
  const host = await submitResource(page, 'hosts', () =>
    page.getByRole('button', { name: '创建主机', exact: true }).click())
  const card = page.locator('.host-card').filter({ hasText: hostName })
  await card.getByRole('button', { name: '添加身份', exact: true }).click()
  await page.getByPlaceholder('例如：部署账号').fill(profileName)
  await page.getByPlaceholder('root', { exact: true }).fill('ui-test')
  await page.getByRole('dialog').locator('select').selectOption(credential.id)
  const profile = await submitResource(page, 'profiles', () =>
    page.getByRole('dialog').getByRole('button', { name: '添加身份', exact: true }).click())
  await page.reload()
  await page.getByText(profileName, { exact: true }).waitFor({ state: 'visible' })
  await page.screenshot({ path: `${outputDirectory}/host-with-profile.png`, fullPage: true })
  console.log('PASS host/profile create and persistence after reload')

  const profileRow = page.getByRole('row').filter({ hasText: profileName })
  await profileRow.getByRole('button', { name: '删除', exact: true }).click()
  await submitResource(page, 'profiles', () =>
    page.getByRole('dialog').getByRole('button', { name: '删除身份', exact: true }).click(), 'DELETE', profile.id)
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await card.getByRole('button', { name: '删除', exact: true }).first().click()
  await submitResource(page, 'hosts', () =>
    page.getByRole('dialog').getByRole('button', { name: '删除主机', exact: true }).click(), 'DELETE', host.id)
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await page.getByTestId('nav-credentials').click()
  await page.getByRole('row').filter({ hasText: `${credentialName} edited` })
    .getByRole('button', { name: '删除', exact: true }).click()
  await submitResource(page, 'credentials', () =>
    page.getByRole('dialog').getByRole('button', { name: '删除凭据', exact: true }).click(), 'DELETE', credential.id)
  console.log('PASS profile/host/credential deletion through confirmation dialogs')

  await page.reload()
  await page.getByTestId('nav-overview').waitFor({ state: 'visible' })
  console.log('PASS authenticated reload')
  await page.setViewportSize({ width: 390, height: 844 })
  await page.screenshot({ path: `${outputDirectory}/mobile.png`, fullPage: true })
  const dimensions = await page.evaluate(() => ({
    viewport: document.documentElement.clientWidth,
    document: document.documentElement.scrollWidth,
  }))
  assert.ok(dimensions.document <= dimensions.viewport + 2, 'Mobile layout should not overflow horizontally')
  console.log('PASS mobile layout width')
  assert.deepEqual(errors, [], 'No uncaught page errors')
  assert.deepEqual(apiFailures, [], 'All normal UI API requests succeed')
  await context.close()

  const invalidContext = await browser.newContext()
  const invalidPage = await invalidContext.newPage()
  await invalidPage.goto(`${url}/#token=definitely-invalid-token`)
  await invalidPage.getByTestId('login-token').waitFor({ state: 'visible', timeout: 20_000 })
  console.log('PASS invalid token returns to login')
  await invalidContext.close()
  console.log(`\nUI smoke passed. Screenshots: ${outputDirectory}`)
} finally {
  await browser.close()
  for (const resource of ['profiles', 'hosts', 'credentials']) {
    for (const id of fixtures[resource]) {
      const response = await fetch(`${url}/api/${resource}/${id}`, {
        method: 'DELETE', headers: { Authorization: `Bearer ${token}` },
        signal: AbortSignal.timeout(10_000),
      })
      if (!response.ok && response.status !== 404) {
        console.error(`Cleanup failed for ${resource}/${id}: HTTP ${response.status}`)
        process.exitCode = 1
      }
    }
  }
}
