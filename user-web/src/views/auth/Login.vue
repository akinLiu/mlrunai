<template>
  <AuthShell
    kicker="Welcome back"
    headline="Pick up right where you left off."
    sub="Sign in to your studio to generate new visuals, manage projects and track every task."
  >
    <div class="auth-head">
      <h2>Sign in</h2>
      <p>Welcome back — enter your details to continue.</p>
    </div>

    <el-alert v-if="errorMsg" :title="errorMsg" type="error" show-icon :closable="false" class="auth-alert">
      <template v-if="errCode === 'EMAIL_NOT_VERIFIED'" #default>
        <p class="alert-extra">
          Your email address hasn't been verified yet.
          <router-link :to="{ path: '/verify-email', query: { redirect: route.query.redirect, email: form.email } }" class="alert-link">
            Verify your email
          </router-link>
        </p>
      </template>
    </el-alert>

    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" size="large" @submit.prevent="submit">
      <el-form-item label="Email address" prop="email">
        <el-input v-model="form.email" type="email" placeholder="you@example.com" autocomplete="email" :prefix-icon="Message" />
      </el-form-item>
      <el-form-item label="Password" prop="password">
        <el-input
          v-model="form.password"
          type="password"
          placeholder="Your password"
          autocomplete="current-password"
          show-password
          :prefix-icon="Lock"
        />
      </el-form-item>
      <div class="auth-row">
        <span />
        <router-link to="/forgot-password" class="small-link">Forgot password?</router-link>
      </div>
      <el-button type="primary" size="large" class="submit-btn" :loading="loading" native-type="submit">
        Sign in
      </el-button>
    </el-form>

    <div class="auth-switch">
      New to MLRun AI?
      <router-link :to="{ path: '/register', query: { redirect: route.query.redirect } }">Create an account</router-link>
    </div>
  </AuthShell>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Message, Lock } from '@element-plus/icons-vue'
import AuthShell from '@/layouts/AuthShell.vue'
import { useAuthStore } from '@/stores/auth'
import { ApiError, errorMessage } from '@/api/http'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

const form = reactive({ email: '', password: '' })
const formRef = ref<FormInstance>()
const loading = ref(false)
const errorMsg = ref('')
const errCode = ref('')

const rules: FormRules = {
  email: [
    { required: true, message: 'Email is required', trigger: 'blur' },
    { type: 'email', message: 'Enter a valid email address', trigger: ['blur', 'change'] },
  ],
  password: [{ required: true, message: 'Password is required', trigger: 'blur' }],
}

async function submit() {
  if (loading.value) return
  errorMsg.value = ''
  errCode.value = ''
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  loading.value = true
  try {
    await auth.login(form.email.trim(), form.password)
    ElMessage.success('Welcome back!')
    const redirect = typeof route.query.redirect === 'string' ? route.query.redirect : ''
    router.replace(redirect && redirect.startsWith('/app') ? redirect : '/app')
  } catch (e) {
    errorMsg.value = errorMessage(e)
    errCode.value = e instanceof ApiError ? e.code : ''
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.auth-head {
  margin-bottom: 24px;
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
  margin-bottom: 18px;
}
.auth-alert :deep(.el-alert__title) {
  font-size: 13.5px;
  line-height: 1.45;
}
.alert-extra {
  margin-top: 6px;
  font-size: 13px;
}
.alert-link {
  font-weight: 650;
  text-decoration: underline;
  color: #fca5a5;
}
.auth-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin: -6px 0 18px;
}
.small-link {
  font-size: 13px;
  font-weight: 550;
}
.submit-btn {
  width: 100%;
  height: 46px;
  font-size: 15px;
}
.auth-switch {
  margin-top: 22px;
  text-align: center;
  font-size: 13.5px;
  color: var(--text-3);
}
.auth-switch a {
  font-weight: 650;
  margin-left: 4px;
}
</style>
