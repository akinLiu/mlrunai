<template>
  <AuthShell
    kicker="New password"
    headline="Choose a new password and get back to creating."
    sub="Enter the 6-digit reset code from your email along with your new password."
  >
    <div class="auth-head">
      <h2>Reset password</h2>
      <p>Set a new password for your account.</p>
    </div>

    <el-alert v-if="errorMsg" :title="errorMsg" type="error" show-icon :closable="false" class="auth-alert" />
    <el-alert v-if="devCode && !form.code" type="warning" show-icon :closable="false" class="auth-alert">
      <template #title>
        Development code: <code class="inline-code">{{ devCode }}</code>
      </template>
    </el-alert>

    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" size="large" @submit.prevent="submit">
      <el-form-item label="Email address" prop="email">
        <el-input v-model="form.email" type="email" placeholder="you@example.com" autocomplete="email" :prefix-icon="Message" />
      </el-form-item>
      <el-form-item label="Reset code" prop="code">
        <el-input
          v-model="form.code"
          placeholder="6-digit code"
          maxlength="6"
          inputmode="numeric"
          autocomplete="one-time-code"
          :prefix-icon="Key"
          class="code-input"
          @input="onCodeInput"
        />
      </el-form-item>
      <el-form-item label="New password" prop="password">
        <el-input
          v-model="form.password"
          type="password"
          placeholder="At least 8 characters, letters & numbers"
          autocomplete="new-password"
          show-password
          :prefix-icon="Lock"
        />
      </el-form-item>
      <el-form-item label="Confirm new password" prop="confirm">
        <el-input
          v-model="form.confirm"
          type="password"
          placeholder="Repeat the new password"
          autocomplete="new-password"
          show-password
          :prefix-icon="Lock"
          @keyup.enter="submit"
        />
      </el-form-item>
      <el-button type="primary" size="large" class="submit-btn" :loading="loading" native-type="submit">
        Reset password
      </el-button>
    </el-form>

    <div class="auth-switch">
      Didn't get a code?
      <router-link to="/forgot-password">Request a new one</router-link>
      <span class="dot-sep">·</span>
      <router-link to="/login">Sign in</router-link>
    </div>
  </AuthShell>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Message, Lock, Key } from '@element-plus/icons-vue'
import AuthShell from '@/layouts/AuthShell.vue'
import { authApi } from '@/api'
import { errorMessage } from '@/api/http'

const route = useRoute()
const router = useRouter()

const qEmail = typeof route.query.email === 'string' ? route.query.email : ''
const qCode = typeof route.query.code === 'string' ? route.query.code : ''
const devCode = ref(qCode)

const form = reactive({
  email: qEmail,
  code: qCode.replace(/\D/g, '').slice(0, 6),
  password: '',
  confirm: '',
})
const formRef = ref<FormInstance>()
const loading = ref(false)
const errorMsg = ref('')

const rules: FormRules = {
  email: [
    { required: true, message: 'Email is required', trigger: 'blur' },
    { type: 'email', message: 'Enter a valid email address', trigger: ['blur', 'change'] },
  ],
  code: [
    { required: true, message: 'Reset code is required', trigger: 'blur' },
    { len: 6, message: 'Code must be 6 digits', trigger: 'blur' },
  ],
  password: [
    { required: true, message: 'New password is required', trigger: 'blur' },
    {
      validator: (_rule, value: string, cb) => {
        if (!value || value.length < 8) return cb(new Error('Password must be at least 8 characters'))
        if (!/[A-Za-z]/.test(value) || !/\d/.test(value)) return cb(new Error('Password must include both letters and numbers'))
        cb()
      },
      trigger: ['blur', 'change'],
    },
  ],
  confirm: [
    { required: true, message: 'Please confirm your new password', trigger: 'blur' },
    {
      validator: (_rule, value: string, cb) => {
        if (value !== form.password) return cb(new Error('Passwords do not match'))
        cb()
      },
      trigger: ['blur', 'change'],
    },
  ],
}

function onCodeInput(v: string) {
  form.code = (v || '').replace(/\D/g, '').slice(0, 6)
}

async function submit() {
  if (loading.value) return
  errorMsg.value = ''
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  loading.value = true
  try {
    await authApi.resetPassword({
      email: form.email.trim(),
      code: form.code,
      new_password: form.password,
    })
    ElMessage.success('Password updated. Sign in with your new password.')
    router.push({ path: '/login', query: { email: form.email.trim() } })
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
}
.inline-code {
  font-family: var(--font-mono);
  font-size: 15px;
  letter-spacing: 0.15em;
  color: #fff;
}
.code-input :deep(.el-input__inner) {
  font-family: var(--font-mono);
  letter-spacing: 0.25em;
}
.submit-btn {
  width: 100%;
  height: 46px;
  font-size: 15px;
  margin-top: 4px;
}
.auth-switch {
  margin-top: 20px;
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
