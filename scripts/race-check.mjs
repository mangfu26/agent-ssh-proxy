// Optional development check for the output viewer / credential dialog race
// behaviour. The fixture page in scripts/race-check/ is served by the Vite
// already installed under web/node_modules and every /api route is mocked, so
// no backend is required.
// Set PLAYWRIGHT_MODULE to the playwright-core entry file (absolute path) and
// optionally RACE_CHECK_PORT (default 5199) and BROWSER_EXECUTABLE (default:
// installed Microsoft Edge).
import fs from 'node:fs'
import { readFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { tmpdir } from 'node:os'
import { dirname, isAbsolute, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const scriptDirectory = dirname(fileURLToPath(import.meta.url))
const repositoryRoot = resolve(scriptDirectory, '..')
const fixtureDirectory = join(scriptDirectory, 'race-check')
const webDirectory = join(repositoryRoot, 'web')

const modulePath = process.env.PLAYWRIGHT_MODULE || 'playwright-core'
let playwright
try {
  playwright = await import(isAbsolute(modulePath) ? pathToFileURL(modulePath).href : modulePath)
} catch (cause) {
  console.error(
    `无法加载 playwright-core（尝试了 "${modulePath}"）。` +
      '请把 PLAYWRIGHT_MODULE 设为已安装 playwright-core 的 index.mjs 绝对路径，或在本机安装 playwright-core。',
  )
  throw cause
}
const { chromium } = playwright

// Vite 与 @vitejs/plugin-vue 只从 web/node_modules 借用（开发期依赖），
// 不进入产品依赖，也不通过 web/vite.config.ts 生效。
const requireFromWeb = createRequire(join(webDirectory, 'package.json'))

async function importFromWeb(specifier) {
  try {
    const manifestPath = requireFromWeb.resolve(`${specifier}/package.json`)
    const manifest = JSON.parse(await readFile(manifestPath, 'utf8'))
    const root = manifest.exports?.['.']
    const entry = typeof root === 'string' ? root : root?.import
    if (typeof entry === 'string') {
      return import(pathToFileURL(join(dirname(manifestPath), entry)).href)
    }
  } catch {
    // 包未导出 package.json，退回到 require 能解析到的入口。
  }
  return import(pathToFileURL(requireFromWeb.resolve(specifier)).href)
}

const { createServer } = await importFromWeb('vite')
const vuePlugin = (await importFromWeb('@vitejs/plugin-vue')).default

// 挂具在 web/ 之外，裸包名不会从 web/node_modules 解析；把组件用到的两个运行时
// 依赖直接指向 web/node_modules 里的 ESM 入口，既复用现有安装也不产生第二份依赖。
function webDependencyEntry(specifier) {
  const manifestPath = requireFromWeb.resolve(`${specifier}/package.json`)
  const manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8'))
  const exported = manifest.exports?.['.']
  const entry =
    typeof exported === 'string'
      ? exported
      : exported?.import?.default ?? exported?.import ?? manifest.module ?? manifest.main
  return join(dirname(manifestPath), entry)
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const results = []
function check(cond, label, extra = '') {
  results.push({ ok: Boolean(cond), label, extra })
  console.log(`${cond ? 'PASS' : 'FAIL'}  ${label}${extra ? '  :: ' + extra : ''}`)
}

const server = await createServer({
  root: fixtureDirectory,
  configFile: false,
  plugins: [vuePlugin()],
  logLevel: 'warn',
  resolve: {
    alias: [
      { find: /^vue$/, replacement: webDependencyEntry('vue') },
      { find: /^lucide-vue-next$/, replacement: webDependencyEntry('lucide-vue-next') },
    ],
  },
  cacheDir: join(tmpdir(), 'agent-ssh-proxy-race-check-vite'),
  server: {
    host: '127.0.0.1',
    port: Number(process.env.RACE_CHECK_PORT || 5199),
    strictPort: false,
    fs: { allow: [repositoryRoot] },
  },
})

let browser
let base = ''
try {
  await server.listen()
  const address = server.httpServer?.address()
  const port = typeof address === 'object' && address ? address.port : Number(process.env.RACE_CHECK_PORT || 5199)
  base = `http://127.0.0.1:${port}/race-check.html`
  console.log(`fixture: ${base}`)

  browser = await chromium.launch({
    headless: true,
    ...(process.env.BROWSER_EXECUTABLE
      ? { executablePath: process.env.BROWSER_EXECUTABLE }
      : { channel: 'msedge' }),
  })
  const context = await browser.newContext({ acceptDownloads: true })

  async function openPage() {
    const page = await context.newPage()
    page.on('pageerror', (e) => results.push({ ok: false, label: 'pageerror', extra: e.message }))
    return page
  }

  function parse(route) {
    const url = new URL(route.request().url())
    const parts = url.pathname.split('/')
    const id = decodeURIComponent(parts[3] ?? '')
    return { id, offset: Number(url.searchParams.get('offset') ?? 0) }
  }

  // -------------------------------------------------------------- Test A
  // Switch task while the old task's output request is in flight. The new task
  // must load its own output and never show (or get stuck empty because of) the
  // stale request.
  {
    const page = await openPage()
    const callsA = []
    const callsB = []
    await page.route('**/api/tasks/*/output*', async (route) => {
      const { id, offset } = parse(route)
      if (id === 'A') {
        callsA.push(offset)
        await sleep(900)
        await route.fulfill({ json: { data: 'A-OUTPUT', next_offset: 8, has_more: false } })
        return
      }
      if (id === 'B') {
        callsB.push(offset)
        if (offset >= 8) {
          await route.fulfill({ json: { data: '', next_offset: offset, has_more: false } })
          return
        }
        await route.fulfill({ json: { data: 'OUTPUT-B', next_offset: 8, has_more: false } })
        return
      }
      await route.fulfill({ json: { data: '', next_offset: 0, has_more: false } })
    })
    await page.goto(base)
    await page.evaluate(() => window.viewer.set('A', true))
    await page.waitForTimeout(150)
    await page.evaluate(() => window.viewer.set('B', false))
    await page.waitForTimeout(400)
    const early = await page.evaluate(() => window.viewer.snapshot())
    await page.waitForTimeout(1200)
    const late = await page.evaluate(() => window.viewer.snapshot())
    check(early.text === 'OUTPUT-B', 'A: 切换后新任务立即加载输出', JSON.stringify({ text: early.text.slice(0, 40), callsB }))
    check(late.text === 'OUTPUT-B' && !late.text.includes('A-OUTPUT'), 'A: 旧任务迟到响应被丢弃，不混合', JSON.stringify({ text: late.text.slice(0, 40), callsA }))
    check(callsB.length >= 1, 'A: 新任务确实发起了输出请求', String(callsB.length))
    await page.close()
  }

  // -------------------------------------------------------------- Test B
  // Task finishes while a poll request is already in flight. The final bytes
  // written after that request must still be drained once.
  {
    const page = await openPage()
    const callsX = []
    let tailReads = 0
    await page.route('**/api/tasks/*/output*', async (route) => {
      const { id, offset } = parse(route)
      if (id === 'X' && offset === 0) {
        callsX.push(offset)
        await route.fulfill({ json: { data: 'base', next_offset: 4, has_more: false } })
        return
      }
      if (id === 'X' && offset === 4) {
        callsX.push(offset)
        tailReads += 1
        if (tailReads === 1) {
          await sleep(900)
          await route.fulfill({ json: { data: '', next_offset: 4, has_more: false } })
        } else {
          await route.fulfill({ json: { data: 'tail', next_offset: 8, has_more: false } })
        }
        return
      }
      await route.fulfill({ json: { data: '', next_offset: offset, has_more: false } })
    })
    await page.goto(base)
    await page.evaluate(() => window.viewer.set('X', true))
    await page.waitForTimeout(1500) // let the poll request (offset 4) start at ~1400ms
    await page.evaluate(() => window.viewer.set('X', false))
    await page.waitForTimeout(1500)
    const snap = await page.evaluate(() => window.viewer.snapshot())
    check(snap.text === 'basetail', 'B: active->false 时在途请求结束后补最后一次 drain', JSON.stringify({ text: snap.text, callsX }))
    check(tailReads >= 2, 'B: 完成态重新读取了末尾', String(tailReads))
    await page.close()
  }

  // -------------------------------------------------------------- Test C
  // Static task with more output than the display window: the viewer must read
  // to the end of the file (bounded pages) while keeping only the last 600k
  // characters in memory.
  {
    const page = await openPage()
    const PAGE = 65536
    const PAGES = 12
    const callsD = []
    await page.route('**/api/tasks/*/output*', async (route) => {
      const { id, offset } = parse(route)
      if (id !== 'D') {
        await route.fulfill({ json: { data: '', next_offset: offset, has_more: false } })
        return
      }
      callsD.push(offset)
      const pageIndex = Math.floor(offset / PAGE)
      const hasMore = pageIndex < PAGES - 1
      await route.fulfill({
        json: { data: 'D'.repeat(PAGE), next_offset: offset + PAGE, has_more: hasMore },
      })
    })
    await page.goto(base)
    await page.evaluate(() => window.viewer.set('D', false))
    await page.waitForTimeout(2500)
    const snap = await page.evaluate(() => window.viewer.snapshot())
    check(callsD.length === PAGES, 'C: 静态任务持续分页读到文件末尾', JSON.stringify({ requests: callsD.length, PAGES }))
    check(snap.text.length === 600000, 'C: 界面只保留最后 600000 字符', String(snap.text.length))
    check(snap.foot.includes('最近 600K') && !snap.foot.includes('还有更多'), 'C: 完成态文案与保留窗口一致', snap.foot)
    await page.close()
  }

  // -------------------------------------------------------------- Test D
  // Download keeps reading the task that was selected when it started, even if
  // the viewer switches tasks mid-download.
  {
    const page = await openPage()
    const callsE = []
    const callsF = []
    await page.route('**/api/tasks/*/output*', async (route) => {
      const { id, offset } = parse(route)
      if (id === 'E') {
        callsE.push(offset)
        await sleep(250)
        const hasMore = offset < 2000
        await route.fulfill({ json: { data: 'E'.repeat(1000), next_offset: offset + 1000, has_more: hasMore } })
        return
      }
      if (id === 'F') {
        callsF.push(offset)
        await route.fulfill({ json: { data: 'F-OUTPUT', next_offset: 8, has_more: false } })
        return
      }
      await route.fulfill({ json: { data: '', next_offset: offset, has_more: false } })
    })
    await page.goto(base)
    await page.evaluate(() => window.viewer.set('E', false))
    await page.waitForTimeout(1200)
    const downloadPromise = page.waitForEvent('download', { timeout: 8000 })
    await page.locator('button', { hasText: '下载原始输出' }).click()
    await page.waitForTimeout(120)
    await page.evaluate(() => window.viewer.set('F', false))
    const download = await downloadPromise
    const path = await download.path()
    const content = fs.readFileSync(path, 'utf8')
    check(download.suggestedFilename() === 'task-E.log', 'D: 下载锁定起始任务文件名', download.suggestedFilename())
    check(content.length === 3000 && !content.includes('F-OUTPUT'), 'D: 中途切换不混入另一任务输出', JSON.stringify({ length: content.length, callsE, callsF }))
    await page.close()
  }

  // -------------------------------------------------------------- Test E
  // CredentialDialog: replacing a private key submits an explicit empty
  // passphrase; leaving the key untouched and the passphrase empty omits it.
  {
    const page = await openPage()
    await page.goto(base)
    const cred = { id: 'c1', name: 'old', type: 'private_key', created_at: '' }

    // E1: replace key, passphrase empty -> passphrase: ''
    await page.evaluate(async (c) => { await window.dialog.reset(c) }, cred)
    await page.locator('textarea.key-area').fill('-----BEGIN KEY-----\nNEW\n-----END KEY-----')
    await page.locator('button', { hasText: '保存修改' }).click()
    await page.waitForTimeout(150)
    let subs = await page.evaluate(() => window.dialog.submissions)
    check(
      subs.length === 1 && subs[0].passphrase === '' && subs[0].private_key?.includes('NEW'),
      'E1: 替换私钥且口令留空时提交 passphrase:""',
      JSON.stringify(subs),
    )

    // E2: keep key, passphrase typed -> only passphrase sent
    await page.evaluate(async (c) => { await window.dialog.reset(c) }, cred)
    await page.locator('label.field', { hasText: '私钥口令' }).locator('input').fill('secret')
    await page.locator('button', { hasText: '保存修改' }).click()
    await page.waitForTimeout(150)
    subs = await page.evaluate(() => window.dialog.submissions)
    check(
      subs.length === 1 && subs[0].passphrase === 'secret' && !('private_key' in subs[0]),
      'E2: 不替换私钥时可单独更新口令',
      JSON.stringify(subs),
    )

    // E3: keep key, passphrase empty -> passphrase omitted (stored value kept)
    await page.evaluate(async (c) => { await window.dialog.reset(c) }, cred)
    await page.locator('button', { hasText: '保存修改' }).click()
    await page.waitForTimeout(150)
    subs = await page.evaluate(() => window.dialog.submissions)
    check(
      subs.length === 1 && !('passphrase' in subs[0]) && !('private_key' in subs[0]),
      'E3: 不换私钥且口令留空时省略 passphrase',
      JSON.stringify(subs),
    )
    await page.close()
  }

  await context.close()
} catch (error) {
  console.error(`竞态检查执行中断：${error instanceof Error ? error.message : String(error)}`)
  process.exitCode = 1
} finally {
  if (browser) await browser.close()
  await server.close()
}

const failed = results.filter((r) => !r.ok)
console.log(`\n${results.length - failed.length}/${results.length} checks passed`)
if (failed.length) {
  console.log('FAILURES:')
  for (const f of failed) console.log(' -', f.label, f.extra)
  process.exitCode = 1
}
