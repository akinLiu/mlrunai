<template>
  <AuthShell
    kicker="Password help"
    headline="Forgot your password? It happens."
    sub="Enter your account email and we'll send a 6-digit code to reset your password."
  >
    <div class="auth-head">
      <h2>Forgot password</h2>
      <p>We'll email you a code to reset your password.</p>
    </div>

    <el-alert v-if="errorMsg" :title="errorMsg" type="error" show-icon :closable="false" class="auth-alert" />

    <template v-if="sent">
      <el-alert type="success" show-icon :closable="false" class="auth-alert">
        <template #title>If an account exists for {{ submittedEmail }}, a reset code is on its way.</template>
      </el-alert>

      <el-alert v-if="devCode" type="warning" show-icon :closable="false" class="auth-alert">
        <template #title>
          <span class="dev-title">Development mode — password reset code</span>
        </template>
        <div class="dev-code-row">
          <code class="dev-code">{{ devCode }}</code>
          <el-button size="small" @click="copyCode">Copy</el-button>
        </div>
      </el-alert>

      <router-link
        :to="{ path: '/reset-password', query: { email: submittedEmail, ...(devCode ? { code: devCode } : {}) } }"
        class="block-link"
      >
        <el-button type="primary" size="large" class="submit-btn">Continue to reset password</el-button>
      </router-link>
      <div class="center-row">
        <el-button text type="primary" :loading="loading" @click="submit">Send again</el-button>
      </div>
    </template>

    <el-form v-else label-position="top" size="large" @submit.prevent="submit">
      <el-form-item label="Email address">
        <el-input
          v-model="email"
          type="email"
          placeholder="you@example.com"
          autocomplete="email"
          :prefix-icon="Message"
          @keyup.enter="submit"
        />
      </el-form-item>
      <el-button type="primary" size="large" class="submit-btn" :loading="loading" native-type="submit">
        Send reset code
      </el-button>
    </el-form>

    <div class="auth-switch">
      Remembered it?
      <router-link to="/login">Back to sign in</router-link>
    </div>
  </AuthShell>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Message } from '@element-plus/icons-vue'
import AuthShell from '@/layouts/AuthShell.vue'
import { authApi } from '@/api'
import { errorMessage } from '@/api/http'

const email = ref('')
const submittedEmail = ref('')
const loading = ref(false)
const sent = ref(false)
const devCode = ref('')
const errorMsg = ref('')

function isEmail(v: string) {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v)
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
  const em = email.value.trim()
  if (!em || !isEmail(em)) {
    errorMsg.value = 'Please enter a valid email address.'
    return
  }
  loading.value = true
  try {
    const res = await authApi.forgotPassword({ email: em })
    submittedEmail.value = em
    devCode.value = res.dev_code || ''
    sent.value = true
  } catch (e) {
    errorMsg.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}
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
.submit-btn {
  width: 100%;
  height: 46px;
  font-size: 15px;
  margin-top: 4px;
}
.block-link {
  display: block;
  margin-top: 16px;
}
.center-row {
  text-align: center;
  margin-top: 10px;
}
.auth-switch {
  margin-top: 20px;
  text-align: center;
  font-size: 13.5px;
  color: var(--text-3);
}
.auth-switch a {
  font-weight: 650;
  margin-left: 4px;
}
</style>
