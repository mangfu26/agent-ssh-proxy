<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowRight,
  Eye,
  EyeOff,
  KeyRound,
  Loader2,
  LockKeyhole,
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
    <main class="connect-card card">
      <div class="brand-row">
        <div class="brand-mark" aria-hidden="true">
          <TerminalSquare :size="16" :stroke-width="2" />
        </div>
        <div class="brand-text">
          <strong>Agent SSH Proxy</strong>
          <span>SSH 运维控制台</span>
        </div>
      </div>

      <div class="form-head">
        <h2>连接服务</h2>
        <p>使用管理员提供的访问令牌登录。</p>
      </div>

      <div v-if="currentAuthed" class="notice info authed-note">
        <ShieldCheck :size="15" />
        <div>
          <strong>当前标签页已有有效令牌。</strong>
          可直接进入控制台，或在下方输入新令牌替换。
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
              :class="{ 'input-error': error }"
              :type="showToken ? 'text' : 'password'"
              autocomplete="off"
              spellcheck="false"
              placeholder="粘贴 Bearer 令牌"
              aria-label="访问令牌"
              :aria-invalid="error ? 'true' : undefined"
              data-testid="login-token"
              @input="error = ''"
            />
            <button
              type="button"
              class="icon-btn icon-btn-sm reveal-btn"
              :aria-label="showToken ? '隐藏令牌' : '显示令牌'"
              @click="showToken = !showToken"
            >
              <EyeOff v-if="showToken" :size="15" />
              <Eye v-else :size="15" />
            </button>
          </div>
        </label>

        <p v-if="error" class="field-error login-error" role="alert">{{ error }}</p>

        <button type="submit" class="btn btn-primary btn-block connect-submit" data-testid="login-submit" :disabled="submitting">
          <Loader2 v-if="submitting" :size="12" class="spin" />
          <PlugZap v-else :size="12" />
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
        <li>启动日志中的 <code>#token=…</code> 链接打开即自动登录。</li>
        <li>令牌只保存在当前标签页的 sessionStorage，关闭即清除。</li>
        <li>请求通过 <code>Authorization: Bearer</code> 发送，不写入 Cookie。</li>
      </ul>

      <p class="security-foot">
        <LockKeyhole :size="12" />
        请通过可信渠道获取令牌；服务默认监听 127.0.0.1:8080，界面不引用任何外部 CDN。
      </p>
    </main>
  </div>
</template>

<style scoped>
.connect-page {
  min-height: 100dvh;
  display: grid;
  place-items: center;
  padding: 24px 16px;
  background: var(--bg);
}

.connect-card {
  width: 100%;
  max-width: 400px;
  padding: 20px 18px 16px;
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.brand-row {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.brand-mark {
  width: 26px;
  height: 26px;
  flex: none;
  border-radius: var(--radius-8);
  display: grid;
  place-items: center;
  color: var(--accent);
  background: var(--accent-soft);
  border: 1px solid var(--accent-line);
}
.brand-text {
  min-width: 0;
  display: flex;
  flex-direction: column;
  line-height: 1.25;
}
.brand-text strong {
  font-size: 14px;
  font-weight: 700;
  letter-spacing: -0.01em;
  color: var(--text-1);
  overflow-wrap: anywhere;
}
.brand-text span {
  margin-top: 2px;
  font-size: 10.5px;
  letter-spacing: 0.04em;
  color: var(--text-3);
}

.form-head {
  margin: 18px 0 12px;
}
.form-head h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 700;
  letter-spacing: -0.01em;
  color: var(--text-1);
}
.form-head p {
  margin: 4px 0 0;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--text-3);
}

.authed-note {
  margin-bottom: 12px;
}

.connect-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.token-input {
  position: relative;
  min-width: 0;
}
.token-input .input {
  padding-right: 36px;
  font-size: 12.5px;
  letter-spacing: 0.02em;
}
.token-input .input.input-error,
.token-input .input.input-error:hover {
  border-color: var(--danger);
}
.token-input .input.input-error:focus {
  border-color: var(--danger);
  box-shadow: 0 0 0 3px var(--danger-soft);
}
.reveal-btn {
  position: absolute;
  right: 3px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--text-3);
}
.reveal-btn:hover:not(:disabled) {
  color: var(--text-1);
}

.login-error {
  margin: 0;
}

.connect-submit {
  margin-top: 2px;
}

.connect-divider {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 18px 0 10px;
  color: var(--text-3);
  font-size: 10px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}
.connect-divider::before,
.connect-divider::after {
  content: '';
  flex: 1;
  height: 1px;
  background: var(--line-1);
}

.token-tips {
  margin: 0;
  padding-left: 16px;
  color: var(--text-3);
  font-size: 11px;
  line-height: 1.7;
}
.token-tips li + li {
  margin-top: 4px;
}
.token-tips code {
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--text-2);
  background: var(--surface-2);
  border: 1px solid var(--line-1);
  padding: 0 4px;
  border-radius: var(--radius-6);
  overflow-wrap: anywhere;
}

.security-foot {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  margin: 14px 0 0;
  padding-top: 10px;
  border-top: 1px solid var(--line-1);
  color: var(--text-3);
  font-size: 10.5px;
  line-height: 1.55;
}
.security-foot svg {
  flex: none;
  margin-top: 2px;
}

@media (max-width: 620px) {
  .connect-page {
    padding: 12px;
  }
  .connect-card {
    padding: 16px 14px 14px;
  }
}
</style>
