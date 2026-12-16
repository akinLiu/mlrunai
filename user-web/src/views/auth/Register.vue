<template>
  <AuthShell
    kicker="Get started"
    headline="Create your studio account in under a minute."
    sub="Start with image and video models from one workspace. Credits are granted by the platform team — no card required."
  >
    <div class="auth-head">
      <h2>Create account</h2>
      <p>Free to join. No credit card required.</p>
    </div>

    <el-alert v-if="errorMsg" :title="errorMsg" type="error" show-icon :closable="false" class="auth-alert" />

    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" size="large" @submit.prevent="submit">
      <el-form-item label="Full name" prop="name">
        <el-input v-model="form.name" placeholder="Ada Lovelace" autocomplete="name" :prefix-icon="User" />
      </el-form-item>
      <el-form-item label="Email address" prop="email">
        <el-input v-model="form.email" type="email" placeholder="you@example.com" autocomplete="email" :prefix-icon="Message" />
      </el-form-item>
      <el-form-item label="Password" prop="password">
        <el-input
          v-model="form.password"
          type="password"
          placeholder="At least 8 characters, letters & numbers"
          autocomplete="new-password"
          show-password
          :prefix-icon="Lock"
        />
        <div class="pw-hint" :class="{ ok: pwChecks.ok, bad: form.password.length > 0 && !pwChecks.ok }">
          <span><el-icon><CircleCheck /></el-icon> 8+ characters</span>
          <span :class="{ met: pwChecks.letter }"><el-icon><CircleCheck /></el-icon> Letters</span>
          <span :class="{ met: pwChecks.digit }"><el-icon><CircleCheck /></el-icon> Numbers</span>
        </div>
      </el-form-item>
      <el-form-item label="Confirm password" prop="confirm">
        <el-input
          v-model="form.confirm"
          type="password"
          placeholder="Repeat your password"
          autocomplete="new-password"
          show-password
          :prefix-icon="Lock"
          @keyup.enter="submit"
        />
      </el-form-item>
      <el-button type="primary" size="large" class="submit-btn" :loading="loading" native-type="submit">
        Create account
      </el-button>
    </el-form>

    <div class="auth-switch">
      Already have an account?
      <router-link :to="{ path: '/login', query: { redirect: route.query.redirect } }">Sign in</router-link>
    </div>
  </AuthShell>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Message, Lock, User } from '@element-plus/icons-vue'
import AuthShell from '@/layouts/AuthShell.vue'
import { authApi } from '@/api'
import { errorMessage } from '@/api/http'

const DEV_CODE_KEY = 'mlrunai_dev_verify_code'
const route = useRoute()
const router = useRouter()

const form = reactive({ name: '', email: '', password: '', confirm: '' })
const formRef = ref<FormInstance>()
const loading = ref(false)
const errorMsg = ref('')

const pwChecks = computed(() => ({
  len: form.password.length >= 8,
  letter: /[A-Za-z]/.test(form.password),
  digit: /\d/.test(form.password),
  ok: form.password.length >= 8 && /[A-Za-z]/.test(form.password) && /\d/.test(form.password),
}))

const rules: FormRules = {
  name: [
    { required: true, message: 'Name is required', trigger: 'blur' },
    { min: 2, max: 80, message: 'Name should be 2–80 characters', trigger: 'blur' },
  ],
  email: [
    { required: true, message: 'Email is required', trigger: 'blur' },
    { type: 'email', message: 'Enter a valid email address', trigger: ['blur', 'change'] },
  ],
  password: [
    { required: true, message: 'Password is required', trigger: 'blur' },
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
    { required: true, message: 'Please confirm your password', trigger: 'blur' },
    {
      validator: (_rule, value: string, cb) => {
        if (value !== form.password) return cb(new Error('Passwords do not match'))
        cb()
      },
      trigger: ['blur', 'change'],
    },
  ],
}

async function submit() {
  if (loading.value) return
  errorMsg.value = ''
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  loading.value = true
  try {
    const res = await authApi.register({
      email: form.email.trim(),
      password: form.password,
      name: form.name.trim(),
    })
    if (res.dev_verification_code) {
      try {
        sessionStorage.setItem(DEV_CODE_KEY, res.dev_verification_code)
      } catch {
        /* ignore */
      }
      ElMessage.success(`Account created. Dev verification code: ${res.dev_verification_code}`)
    } else {
      ElMessage.success('Account created — check your inbox for the verification code.')
    }
    router.push({ path: '/verify-email', query: { redirect: route.query.redirect, email: form.email.trim() } })
  } catch (e) {
    errorMsg.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.auth-head {
  margin-bottom: 22px;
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
  margin-bottom: 16px;
}
.auth-alert :deep(.el-alert__title) {
  font-size: 13.5px;
}
.pw-hint {
  display: flex;
  gap: 14px;
  flex-wrap: wrap;
  margin-top: 8px;
  font-size: 12px;
  color: var(--text-3);
  width: 100%;
}
.pw-hint span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  opacity: 0.65;
}
.pw-hint span.met,
.pw-hint.ok span {
  color: var(--green);
  opacity: 1;
}
.pw-hint.bad {
  color: var(--text-3);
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
  margin-left: 4px;
}
</style>
