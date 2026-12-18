// 竞态检查挂具（由 scripts/race-check.mjs 启动的 Vite 服务加载）。
// 直接挂载产品组件 OutputViewer.vue / CredentialDialog.vue，只暴露检查所需的
// 最小控制面：
//   window.viewer.set(taskId, active) / window.viewer.snapshot() -> { text, foot }
//   window.dialog.reset(credential) / window.dialog.submissions
// 输出等 /api 请求由 Playwright 路由 mock，/api/events 由挂具 Vite 中间件
// 提供可控 SSE 流（window.events.emit 注入事件），因此不需要后端。
import { createApp, h, nextTick, ref } from 'vue'
import OutputViewer from '../../web/src/components/OutputViewer.vue'
import CredentialDialog from '../../web/src/components/CredentialDialog.vue'
import { saveToken } from '../../web/src/lib/auth'
import { initRealtime, streamStatus } from '../../web/src/lib/realtime'
import type { Credential, CredentialInput } from '../../web/src/api/types'
import '../../web/src/styles/base.css'

// 令牌仅用于通过 api/client.ts 的客户端前置校验；请求本身不会到达服务端。
saveToken('race-check-fixture')
initRealtime()

const taskId = ref<string | null>(null)
const active = ref(false)
const dialogOpen = ref(false)
const editing = ref<Credential | null>(null)
const submissions: CredentialInput[] = []

const Root = {
  setup() {
    return () =>
      h('div', { class: 'race-check-root', style: 'padding: 16px; display: grid; gap: 16px;' }, [
        h(OutputViewer, { taskId: taskId.value, active: active.value }),
        h(CredentialDialog, {
          open: dialogOpen.value,
          credential: editing.value,
          onClose: () => {
            dialogOpen.value = false
          },
          onSubmit: (input: CredentialInput) => {
            submissions.push(input)
          },
        }),
      ])
  },
}

createApp(Root).mount('#app')

function displayedText(): string {
  return document.querySelector('.output-pre')?.textContent ?? ''
}

function displayedFoot(): string {
  const foot = document.querySelector('.output-foot')?.textContent ?? ''
  return foot.replace(/\s+/g, ' ').trim()
}

// CredentialDialog 只在 open 由 false 变 true 时重置表单，且弹窗关闭动画期间
// 旧面板仍留在 DOM 中。reset() 先关闭并等旧面板移除，再带新凭据重新打开，
// 这样检查脚本拿到的永远只有一个可操作的表单。
async function waitForPanelRemoval(): Promise<void> {
  for (let frame = 0; frame < 120; frame += 1) {
    if (!document.querySelector('.modal-panel')) return
    await new Promise<void>((done) => requestAnimationFrame(() => done()))
  }
}

const viewer = {
  async set(nextTaskId: string | null, nextActive: boolean): Promise<void> {
    taskId.value = nextTaskId
    active.value = nextActive
    // taskId 的 watcher 在 pre-flush 阶段执行，nextTick 之后重新加载已经开始。
    await nextTick()
  },
  snapshot(): { text: string; foot: string } {
    return { text: displayedText(), foot: displayedFoot() }
  },
}

const dialog = {
  async reset(next: Credential | null): Promise<void> {
    submissions.length = 0
    dialogOpen.value = false
    editing.value = next
    await nextTick()
    await waitForPanelRemoval()
    dialogOpen.value = true
    await nextTick()
  },
  get submissions(): CredentialInput[] {
    return submissions
  },
}

const events = {
  get status(): string {
    return streamStatus.value
  },
  async emit(event: string, data: unknown): Promise<unknown> {
    const response = await fetch('/race-check/emit', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ event, data }),
    })
    if (!response.ok) throw new Error(`emit ${event} failed: HTTP ${response.status}`)
    return response.json()
  },
}

Object.assign(window, { viewer, dialog, events })
