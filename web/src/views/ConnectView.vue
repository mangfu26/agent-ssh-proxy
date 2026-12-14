<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowRight,
  Eye,
  EyeOff,
  Fingerprint,
  KeyRound,
  Loader2,
  LockKeyhole,
  Orbit,
  PlugZap,
  ShieldCheck,
  TerminalSquare,
} from 'lucide-vue-next'
import { authed, connectWithToken } from '../lib/auth'
import { errorMessage } from '../lib/toast'

const route = useRoute()
const router = useRouter()

const tokenInput = ref('')
const showToken = ref(false)
const submitting = ref(false)
const error = ref('')
const inputEl = ref<HTMLInputElement | null>(null)

const currentAuthed = computed(() => authed.value)
const nextTarget = computed(() => {
  const next = typeof route.query.next === 'string' ? route.query.next : ''
  if (next.startsWith('/') && !next.startsWith('//')) return next
  return '/overview'
})

onMounted(() => {
  if (!authed.value) inputEl.value?.focus()
})

async function submit() {
  if (submitting.value) return
  const value = tokenInput.value.trim()
  if (!value) {
    error.value = '请输入访问令牌。'
    inputEl.value?.focus()
    return
  }
  submitting.value = true
  error.value = ''
  try {
    const result = await connectWithToken(value)
    if (result.ok) {
      await router.replace(nextTarget.value)
    } else {
      error.value =
        result.status === 401 ? '访问令牌无效，请检查后重试。' : result.message || '无法验证访问令牌。'
    }
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="connect-page">
    <div class="connect-glow glow-a" />
    <div class="connect-glow glow-b" />

    <main class="connect-card">
      <section class="connect-intro">
        <div class="brand-row">
          <div class="brand-mark">
            <TerminalSquare :size="21" :stroke-width="2.1" />
          </div>
          <div>
            <strong>Agent SSH Proxy</strong>
            <span>SSH 运维控制台</span>
          </div>
        </div>

        <h1>以可控、可审计的方式<br />执行远程命令。</h1>
        <p class="intro-text">
          面向 AI Agent 与本地运维的安全 SSH 代理。主机指纹确认、凭据托管、任务输出留痕，全部收在这个深色控制台里。
        </p>

        <ul class="feature-list">
          <li>
            <Fingerprint :size="15" />
            <div>
              <strong>指纹确认</strong>
              <span>首次连接与指纹变更都需要人工核对，绝不自动信任。</span>
            </div>
          </li>
          <li>
            <ShieldCheck :size="15" />
            <div>
              <strong>只读输出</strong>
              <span>命令通过异步任务执行，输出增量同步并可下载原始日志。</span>
            </div>
          </li>
          <li>
            <PlugZap :size="15" />
            <div>
              <strong>MCP 接入</strong>
              <span>同一套服务可供 Agent 通过 MCP 与 Web API 使用。</span>
            </div>
          </li>
        </ul>

        <p class="intro-foot">
          <Orbit :size="13" />
          默认服务地址 127.0.0.1:8080 · 静态界面不包含任何外部 CDN 依赖
        </p>
      </section>

      <section class="connect-form-wrap">
        <div class="form-head">
          <div class="lock-badge"><LockKeyhole :size="15" /></div>
          <div>
            <h2>连接服务</h2>
            <p>输入管理员提供的访问令牌以解锁控制台。</p>
          </div>
        </div>

        <div v-if="currentAuthed" class="notice info authed-note">
          <ShieldCheck :size="15" />
          <div>
            <strong>当前标签页已有有效令牌。</strong>
            可直接进入控制台，或在下方输入新的令牌进行替换。
          </div>
        </div>

        <form class="connect-form" @submit.prevent="submit">
          <label class="field">
            <span class="field-label"><KeyRound :size="12" /> 访问令牌</span>
            <div class="token-input">
              <input
                ref="inputEl"
                v-model="tokenInput"
                class="input mono"
                :type="showToken ? 'text' : 'password'"
                autocomplete="off"
                spellcheck="false"
                placeholder="粘贴 Bearer 令牌"
                aria-label="访问令牌"
                data-testid="login-token"
                @input="error = ''"
              />
              <button
                type="button"
                class="icon-btn reveal-btn"
                :aria-label="showToken ? '隐藏令牌' : '显示令牌'"
                @click="showToken = !showToken"
              >
                <EyeOff v-if="showToken" :size="15" />
                <Eye v-else :size="15" />
              </button>
            </div>
          </label>

          <p v-if="error" class="login-error" role="alert">{{ error }}</p>

          <button type="submit" class="btn btn-primary btn-block connect-submit" data-testid="login-submit" :disabled="submitting">
            <Loader2 v-if="submitting" :size="15" class="spin" />
            <PlugZap v-else :size="15" />
            {{ submitting ? '正在验证…' : currentAuthed ? '使用新令牌连接' : '连接并进入控制台' }}
          </button>

          <button
            v-if="currentAuthed"
            type="button"
            class="btn btn-ghost btn-block"
            @click="router.replace(nextTarget)"
          >
            使用当前令牌进入
            <ArrowRight :size="14" />
          </button>
        </form>

        <div class="connect-divider"><span>令牌从哪来？</span></div>
        <ul class="token-tips">
          <li>服务启动时会输出带 <code>#token=…</code> 的访问链接，打开即可自动登录。</li>
          <li>令牌只保存在当前标签页的 sessionStorage，关闭标签页后自动清除。</li>
          <li>所有 API 请求都使用 <code>Authorization: Bearer</code>，不会写入 Cookie。</li>
        </ul>

        <p class="security-foot">
          <LockKeyhole :size="12" />
          请通过可信渠道获取令牌；控制台不会向任何第三方发送令牌。
        </p>
      </section>
    </main>
  </div>
</template>

<style scoped>
.connect-page {
  min-height: 100dvh;
  display: grid;
  place-items: center;
  padding: 34px 20px;
  position: relative;
  overflow: hidden;
}

.connect-glow {
  position: fixed;
  border-radius: 50%;
  filter: blur(90px);
  pointer-events: none;
  opacity: 0.5;
}
.glow-a {
  width: 460px;
  height: 460px;
  background: radial-gradient(circle, rgba(34, 211, 238, 0.18), transparent 68%);
  top: -160px;
  right: -80px;
}
.glow-b {
  width: 420px;
  height: 420px;
  background: radial-gradient(circle, rgba(45, 212, 191, 0.13), transparent 68%);
  bottom: -180px;
  left: -120px;
}

.connect-card {
  position: relative;
  z-index: 1;
  width: min(980px, 100%);
  display: grid;
  grid-template-columns: minmax(0, 1.06fr) minmax(0, 0.94fr);
  border: 1px solid var(--line-strong);
  border-radius: 20px;
  overflow: hidden;
  background: linear-gradient(180deg, rgba(14, 23, 32, 0.94), rgba(9, 14, 20, 0.96));
  box-shadow: 0 40px 100px -40px rgba(0, 0, 0, 0.9), 0 0 0 1px rgba(34, 211, 238, 0.03);
}

.connect-intro {
  padding: 36px 36px 30px;
  background:
    radial-gradient(520px 300px at -10% -10%, rgba(34, 211, 238, 0.1), transparent 65%),
    linear-gradient(160deg, rgba(17, 29, 40, 0.85), rgba(9, 15, 21, 0.55));
  border-right: 1px solid var(--line);
  display: flex;
  flex-direction: column;
}

.brand-row {
  display: flex;
  align-items: center;
  gap: 12px;
}
.brand-mark {
  width: 40px;
  height: 40px;
  border-radius: 11px;
  display: grid;
  place-items: center;
  color: #052026;
  background: linear-gradient(135deg, var(--accent), var(--accent-2));
  box-shadow: 0 0 30px rgba(34, 211, 238, 0.3);
}
.brand-row strong {
  display: block;
  font-size: 14.5px;
  letter-spacing: -0.01em;
}
.brand-row span {
  display: block;
  font-size: 10.5px;
  letter-spacing: 0.14em;
  color: var(--faint);
  margin-top: 2px;
}

h1 {
  margin: 34px 0 0;
  font-size: clamp(25px, 3vw, 32px);
  line-height: 1.28;
  letter-spacing: -0.025em;
  font-weight: 650;
  background: linear-gradient(100deg, #eaf6ff 20%, #8de9f5 75%, #5eead4);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}

.intro-text {
  margin: 15px 0 0;
  color: var(--muted);
  font-size: 12.5px;
  line-height: 1.75;
  max-width: 44ch;
}

.feature-list {
  list-style: none;
  margin: 28px 0 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 15px;
}
.feature-list li {
  display: flex;
  gap: 10px;
  align-items: flex-start;
}
.feature-list svg {
  color: var(--accent);
  flex-shrink: 0;
  margin-top: 2px;
}
.feature-list strong {
  display: block;
  font-size: 12px;
  font-weight: 600;
}
.feature-list span {
  display: block;
  font-size: 11px;
  color: var(--faint);
  line-height: 1.6;
  margin-top: 2px;
}

.intro-foot {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: auto 0 0;
  padding-top: 26px;
  color: var(--faint);
  font-size: 10px;
  line-height: 1.5;
}

.connect-form-wrap {
  padding: 36px 34px 30px;
  display: flex;
  flex-direction: column;
}

.form-head {
  display: flex;
  gap: 11px;
  align-items: flex-start;
  margin-bottom: 22px;
}
.lock-badge {
  width: 33px;
  height: 33px;
  flex-shrink: 0;
  border-radius: 9px;
  display: grid;
  place-items: center;
  color: var(--accent);
  background: rgba(34, 211, 238, 0.08);
  border: 1px solid rgba(34, 211, 238, 0.2);
}
.form-head h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 650;
  letter-spacing: -0.01em;
}
.form-head p {
  margin: 4px 0 0;
  font-size: 11.5px;
  color: var(--muted);
}

.authed-note {
  margin-bottom: 16px;
  font-size: 11.5px;
}

.connect-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.token-input {
  position: relative;
}
.token-input .input {
  padding-right: 42px;
  height: 39px;
  font-size: 12.5px;
  letter-spacing: 0.02em;
}
.reveal-btn {
  position: absolute;
  right: 5px;
  top: 50%;
  transform: translateY(-50%);
}

.login-error {
  margin: 0;
  padding: 9px 11px;
  border-radius: 8px;
  border: 1px solid rgba(251, 113, 133, 0.3);
  background: rgba(251, 113, 133, 0.08);
  color: #fecdd3;
  font-size: 11.5px;
  line-height: 1.55;
}

.connect-submit {
  height: 39px;
  margin-top: 3px;
}

.connect-divider {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 24px 0 12px;
  color: var(--faint);
  font-size: 10px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}
.connect-divider::before,
.connect-divider::after {
  content: '';
  flex: 1;
  height: 1px;
  background: var(--line);
}

.token-tips {
  margin: 0;
  padding-left: 16px;
  color: var(--faint);
  font-size: 10.8px;
  line-height: 1.75;
}
.token-tips li + li {
  margin-top: 5px;
}
.token-tips code {
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--muted);
  background: rgba(139, 161, 182, 0.08);
  padding: 1px 4px;
  border-radius: 4px;
}

.security-foot {
  display: flex;
  align-items: center;
  gap: 5px;
  margin: auto 0 0;
  padding-top: 22px;
  color: var(--faint);
  font-size: 9.8px;
}

@media (max-width: 860px) {
  .connect-card {
    grid-template-columns: minmax(0, 1fr);
    max-width: 520px;
  }
  .connect-intro {
    padding: 26px 24px 24px;
    border-right: none;
    border-bottom: 1px solid var(--line);
  }
  h1 {
    margin-top: 24px;
    font-size: 23px;
  }
  .feature-list,
  .intro-foot {
    display: none;
  }
  .connect-form-wrap {
    padding: 24px;
  }
}
</style>
