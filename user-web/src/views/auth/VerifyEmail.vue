<template>
  <AuthShell
    kicker="Verify email"
    headline="One quick step to unlock your studio."
    sub="We sent a 6-digit verification code to your email. Enter it below to activate your account."
  >
    <div class="auth-head">
      <h2>Verify your email</h2>
      <p v-if="email">
        Enter the 6-digit code sent to <strong class="email">{{ email }}</strong>
      </p>
      <p v-else>Enter your email and the 6-digit code we sent you.</p>
    </div>

    <el-alert v-if="infoMsg" :title="infoMsg" type="success" show-icon :closable="false" class="auth-alert" />
    <el-alert v-if="devCode" type="warning" show-icon :closable="false" class="auth-alert">
      <template #title>
        <span class="dev-title">Development mode — verification code</span>
      </template>
      <div class="dev-code-row">
        <code class="dev-code">{{ devCode }}</code>
        <el-button size="small" @click="copyCode">Copy</el-button>
      </div>
    </el-alert>
    <el-alert v-if="errorMsg" :title="errorMsg" type="error" show-icon :closable="false" class="auth-alert" />

    <el-form label-position="top" size="large" @submit.prevent="submit">
      <el-form-item v-if="!email" label="Email address">
        <el-input v-model="emailInput" type="email" placeholder="you@example.com" :prefix-icon="Message" />
      </el-form-item>
      <el-form-item label="Verification code">
        <el-input
          v-model="code"
          class="otp-input"
          placeholder="000000"
          maxlength="6"
          inputmode="numeric"
          autocomplete="one-time-code"
          :prefix-icon="Key"
          @input="onCodeInput"
          @keyup.enter="submit"
        />
      </el-form-item>
      <el-button type="primary" size="large" class="submit-btn" :loading="loading" :disabled="code.length !== 6" native-type="submit">
        Verify email
      </el-button>
    </el-form>

    <div class="resend-row">
      <span>{{ cooldown > 0 ? `Didn't get it? You can resend in ${cooldown}s` : "Didn't get the code?" }}</span>
      <el-button text type="primary" :loading="resending" :disabled="cooldown > 0 || !effectiveEmail" @click="resend">
        Resend code
      </el-button>
    </div>

    <div class="auth-switch">
      Already verified?
      <router-link :to="{ path: '/login', query: { redirect: route.query.redirect } }">Sign in</router-link>
      <span class="dot-sep">·</span>
      <router-link :to="{ path: '/register' }">Use another email</router-link>
    </div>
  </AuthShell>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Message, Key } from '@element-plus/icons-vue'
import AuthShell from '@/layouts/AuthShell.vue'
import { authApi } from '@/api'
import { errorMessage } from '@/api/http'

const DEV_CODE_KEY = 'mlrunai_dev_verify_code'
const route = useRoute()
const router = useRouter()

const emailFromQuery = typeof route.query.email === 'string' ? route.query.email : ''
const email = ref(emailFromQuery)
const emailInput = ref(emailFromQuery)
const effectiveEmail = computed(() => (email.value || emailInput.value).trim())

const code = ref('')
const loading = ref(false)
const resending = ref(false)
const errorMsg = ref('')
const infoMsg = ref('')
const devCode = ref('')
const cooldown = ref(0)
let timer: ReturnType<typeof setInterval> | null = null

function startCooldown(seconds = 60) {
  cooldown.value = seconds
  if (timer) clearInterval(timer)
  timer = setInterval(() => {
    cooldown.value -= 1
    if (cooldown.value <= 0) {
      cooldown.value = 0
      if (timer) {
        clearInterval(timer)
        timer = null
      }
    }
  }, 1000)
}

function onCodeInput(v: string) {
  code.value = (v || '').replace(/\D/g, '').slice(0, 6)
}

async function copyCode() {
  try {
    await navigator.clipboard.writeText(devCode.value)
    ElMessage.success('Code copied')
  } catch {
    ElMessage.info(`Code: ${devCode.value}`)
  }
}

async function submit() {
  if (loading.value) return
  errorMsg.value = ''
  infoMsg.value = ''
  const em = effectiveEmail.value
  if (!em) {
    errorMsg.value = 'Please enter your email address.'
    return
  }
  if (code.value.length !== 6) {
    errorMsg.value = 'Please enter the 6-digit code.'
    return
  }
  loading.value = true
  try {
    await authApi.verifyEmail({ email: em, code: code.value })
    try {
      sessionStorage.removeItem(DEV_CODE_KEY)
    } catch {
      /* ignore */
    }
    ElMessage.success('Email verified! You can now sign in.')
    router.push({ path: '/login', query: { redirect: route.query.redirect, email: em } })
  } catch (e) {
    errorMsg.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function resend() {
  if (resending.value || cooldown.value > 0) return
  errorMsg.value = ''
  infoMsg.value = ''
  const em = effectiveEmail.value
  if (!em) {
    errorMsg.value = 'Please enter your email address first.'
    return
  }
  resending.value = true
  try {
    const res = await authApi.resendVerification({ email: em })
    infoMsg.value = 'A new verification code has been sent. Check your inbox.'
    if (res.dev_verification_code) {
      devCode.value = res.dev_verification_code
      ElMessage.success(`New dev verification code: ${res.dev_verification_code}`)
    }
    startCooldown(60)
  } catch (e) {
    errorMsg.value = errorMessage(e)
  } finally {
    resending.value = false
  }
}

onMounted(() => {
  try {
    const stored = sessionStorage.getItem(DEV_CODE_KEY)
    if (stored) devCode.value = stored
  } catch {
    /* ignore */
  }
})

onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
})
</script>

<style scoped>
.auth-head {
  margin-bottom: 20px;
}
.auth-head h2 {
  font-size: 26px;
  font-weight: 720;
  letter-spacing: -0.02em;
}
.auth-head p {
  margin-top: 6px;
  color: var(--text-3);
  font-size: 14px;
  line-height: 1.55;
}
.email {
  color: var(--text-1);
  font-weight: 600;
}
.auth-alert {
  margin-bottom: 14px;
}
.auth-alert :deep(.el-alert__title) {
  font-size: 13.5px;
  line-height: 1.45;
}
.dev-title {
  color: #fde68a;
  font-weight: 600;
}
.dev-code-row {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 8px;
}
.dev-code {
  font-family: var(--font-mono);
  font-size: 22px;
  font-weight: 700;
  letter-spacing: 0.28em;
  color: #fff;
  background: rgba(0, 0, 0, 0.3);
  padding: 6px 12px;
  border-radius: 10px;
  border: 1px solid rgba(227, 178, 100, 0.35);
}
.otp-input :deep(.el-input__inner) {
  font-family: var(--font-mono);
  font-size: 26px;
  letter-spacing: 0.5em;
  text-align: center;
  font-weight: 700;
  height: 54px;
}
.submit-btn {
  width: 100%;
  height: 46px;
  font-size: 15px;
  margin-top: 4px;
}
.resend-row {
  margin-top: 18px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 13px;
  color: var(--text-3);
  flex-wrap: wrap;
}
.resend-row .el-button {
  padding: 4px 6px;
  height: auto;
}
.auth-switch {
  margin-top: 18px;
  padding-top: 16px;
  border-top: 1px solid var(--border-1);
  text-align: center;
  font-size: 13.5px;
  color: var(--text-3);
}
.auth-switch a {
  font-weight: 650;
}
.dot-sep {
  margin: 0 8px;
  color: var(--text-4);
}
</style>
