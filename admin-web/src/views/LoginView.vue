<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Lock, Message, UserFilled } from '@element-plus/icons-vue'
import { useAuthStore } from '@/stores/auth'
import { errorMessage, isApiError } from '@/api/http'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

const form = reactive({ email: '', password: '' })
const loading = ref(false)
const error = ref<{ code?: string; message: string } | null>(null)
const fieldErrors = reactive({ email: '', password: '' })

const expired = computed(() => route.query.reason === 'expired')

const highlights = [
  'Model catalog, versions, pricing rules and channel bindings',
  'Suppliers, routing channels and encrypted upstream credentials',
  'Users, credit adjustments, ledger and audit trail',
  'Task monitoring with refund / write-off resolution',
]

function validate(): boolean {
  fieldErrors.email = ''
  fieldErrors.password = ''
  const email = form.email.trim()
  if (!email) fieldErrors.email = 'Email is required.'
  else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) fieldErrors.email = 'Enter a valid email address.'
  if (!form.password) fieldErrors.password = 'Password is required.'
  return !fieldErrors.email && !fieldErrors.password
}

async function submit(): Promise<void> {
  error.value = null
  if (loading.value || !validate()) return
  loading.value = true
  try {
    const user = await auth.login(form.email.trim(), form.password)
    ElMessage.success(`Signed in as ${user?.email ?? form.email.trim()}`)
    const redirectQuery = route.query.redirect
    const redirect =
      typeof redirectQuery === 'string' &&
      redirectQuery.startsWith('/') &&
      !redirectQuery.startsWith('//') &&
      !redirectQuery.startsWith('/login')
        ? redirectQuery
        : '/'
    await router.replace(redirect)
  } catch (e) {
    if (isApiError(e)) {
      let message = e.message
      if (e.status === 403 && !/admin/i.test(message)) {
        message = message
          ? `${message} Only admin and super admin accounts can access this console.`
          : 'This account does not have admin access (NOT_ADMIN). Only admin and super admin accounts can sign in here.'
      }
      error.value = { code: e.code, message }
    } else {
      error.value = { message: errorMessage(e, 'Sign in failed. Please try again.') }
    }
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login-page">
    <section class="login-art" aria-hidden="true">
      <div class="login-art__glow login-art__glow--one" />
      <div class="login-art__glow login-art__glow--two" />
      <div class="login-art__inner">
        <div class="login-brand">
          <div class="brand-mark brand-mark--lg">M</div>
          <div>
            <div class="login-brand__name">MLRun AI</div>
            <div class="login-brand__sub">Admin Console</div>
          </div>
        </div>
        <div class="login-art__copy">
          <h1>Operate the MLRun AI platform with confidence.</h1>
          <p>
            One console for catalog configuration, credit operations and task triage — built for platform
            administrators.
          </p>
        </div>
        <ul class="login-art__list">
          <li v-for="item in highlights" :key="item">
            <span class="login-art__bullet" />
            <span>{{ item }}</span>
          </li>
        </ul>
        <div class="login-art__foot">Restricted access · admin-api · port 8081</div>
      </div>
    </section>

    <section class="login-main">
      <div class="login-card">
        <div class="login-card__mobile-brand">
          <div class="brand-mark">M</div>
          <span>MLRun AI · Admin Console</span>
        </div>
        <h2 class="login-card__title">Sign in</h2>
        <p class="login-card__sub">
          Use your administrator account. Only accounts with the
          <code>admin</code> or <code>super_admin</code> role can access this console.
        </p>

        <div v-if="expired && !error" class="login-note login-note--info" role="status">
          <el-icon><Lock /></el-icon>
          <span>Your session has expired or was signed out. Please sign in again.</span>
        </div>

        <div v-if="error" class="login-error" role="alert">
          <el-icon class="login-error__icon"><WarningFilled /></el-icon>
          <div class="login-error__body">
            <div class="login-error__message">{{ error.message }}</div>
            <code v-if="error.code" class="login-error__code">{{ error.code }}</code>
          </div>
        </div>

        <el-form label-position="top" class="login-form" @submit.prevent="submit">
          <el-form-item label="Email" :error="fieldErrors.email">
            <el-input
              v-model="form.email"
              size="large"
              type="email"
              name="email"
              autocomplete="username"
              placeholder="admin@mlrunai.local"
              :prefix-icon="Message"
              :disabled="loading"
              @input="fieldErrors.email = ''"
            />
          </el-form-item>
          <el-form-item label="Password" :error="fieldErrors.password">
            <el-input
              v-model="form.password"
              size="large"
              type="password"
              name="password"
              autocomplete="current-password"
              placeholder="Enter your password"
              show-password
              :prefix-icon="Lock"
              :disabled="loading"
              @input="fieldErrors.password = ''"
              @keyup.enter="submit"
            />
          </el-form-item>
          <el-button
            type="primary"
            size="large"
            native-type="submit"
            class="login-submit"
            :loading="loading"
            :icon="UserFilled"
          >
            {{ loading ? 'Signing in…' : 'Sign in to Admin Console' }}
          </el-button>
        </el-form>

        <p class="login-card__foot">
          Need elevated access? Ask a super admin to change your role from the Admins page.
        </p>
      </div>
    </section>
  </div>
</template>
