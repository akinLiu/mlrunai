<template>
  <div class="page settings-page">
    <PageHeader
      title="Settings"
      eyebrow="Account"
      subtitle="Manage your profile and review your account details."
    />

    <el-alert
      v-if="loadError"
      type="error"
      :closable="false"
      show-icon
      class="mb-16"
      title="Could not load your account"
      :description="loadError"
    >
      <template #default>
        <div class="alert-row">
          <span>{{ loadError }}</span>
          <el-button size="small" :loading="loading" @click="load">Retry</el-button>
        </div>
      </template>
    </el-alert>

    <div class="settings-grid">
      <!-- Profile -->
      <section class="panel profile-panel">
        <div class="panel-head">
          <div>
            <h3>Profile</h3>
            <p class="muted">Your display name appears across projects, tasks and ledger notes.</p>
          </div>
        </div>

        <div v-if="loading && !user" class="sk-form">
          <el-skeleton :rows="4" animated />
        </div>

        <template v-else>
          <div class="avatar-row">
            <div class="avatar">{{ auth.initials }}</div>
            <div class="avatar-meta">
              <div class="avatar-name">{{ auth.displayName }}</div>
              <div class="avatar-mail">{{ user?.email || '—' }}</div>
            </div>
          </div>

          <el-form ref="formRef" :model="form" :rules="rules" label-position="top" class="settings-form" @submit.prevent="save">
            <el-form-item label="Display name" prop="name">
              <el-input
                v-model="form.name"
                placeholder="Your name"
                maxlength="80"
                show-word-limit
                size="large"
                :prefix-icon="UserIcon"
                clearable
                @keyup.enter="save"
              />
            </el-form-item>

            <el-form-item label="Email address">
              <el-input :model-value="user?.email || ''" size="large" disabled :prefix-icon="Message" />
              <div class="field-hint">
                Email is used for sign-in and cannot be changed here.
                <span v-if="user?.email_verified_at" class="verified">
                  <el-icon><CircleCheckFilled /></el-icon> Verified
                </span>
              </div>
            </el-form-item>

            <div class="form-actions">
              <el-button type="primary" size="large" :icon="Check" :loading="saving" :disabled="!isDirty" @click="save">
                Save changes
              </el-button>
              <el-button size="large" :disabled="saving || !isDirty" @click="reset">Reset</el-button>
              <span v-if="isDirty" class="dirty-hint">Unsaved changes</span>
            </div>
          </el-form>
        </template>
      </section>

      <!-- Account info -->
      <aside class="side-col">
        <section class="panel">
          <div class="panel-head">
            <div><h3>Account</h3></div>
          </div>
          <dl class="meta-list">
            <div class="meta-row">
              <dt>Role</dt>
              <dd>
                <el-tag size="small" :type="roleTagType" effect="light" round>{{ roleLabel }}</el-tag>
              </dd>
            </div>
            <div class="meta-row">
              <dt>Account ID
                <el-button v-if="user?.id" link type="primary" size="small" @click="copyAccountId">Copy</el-button>
              </dt>
              <dd><code class="mono">{{ user?.id || '—' }}</code></dd>
            </div>
            <div class="meta-row">
              <dt>Joined</dt>
              <dd>{{ formatDate(user?.created_at) }}</dd>
            </div>
            <div class="meta-row">
              <dt>Email status</dt>
              <dd>
                <el-tag v-if="user?.email_verified_at" size="small" type="success" effect="light" round>Verified</el-tag>
                <el-tag v-else size="small" type="warning" effect="light" round>Not verified</el-tag>
              </dd>
            </div>
          </dl>
        </section>

        <section class="panel">
          <div class="panel-head">
            <div><h3>Quick links</h3></div>
          </div>
          <div class="quick-links">
            <router-link to="/app/wallet" class="quick-link">
              <span class="ql-icon"><el-icon><Wallet /></el-icon></span>
              <span class="ql-text"><strong>Wallet</strong><small>Balance and ledger</small></span>
              <el-icon class="ql-arrow"><ArrowRight /></el-icon>
            </router-link>
            <router-link to="/app/developer" class="quick-link">
              <span class="ql-icon"><el-icon><Key /></el-icon></span>
              <span class="ql-text"><strong>Developer</strong><small>API keys and quickstart</small></span>
              <el-icon class="ql-arrow"><ArrowRight /></el-icon>
            </router-link>
            <router-link to="/app/docs/api" class="quick-link">
              <span class="ql-icon"><el-icon><Document /></el-icon></span>
              <span class="ql-text"><strong>API Reference</strong><small>Endpoints, errors, curl</small></span>
              <el-icon class="ql-arrow"><ArrowRight /></el-icon>
            </router-link>
          </div>
        </section>

        <section class="panel session-panel">
          <div class="session-row">
            <div>
              <strong>Sign out</strong>
              <p class="muted">End this session on this device.</p>
            </div>
            <el-button :icon="SwitchButton" @click="onLogout">Log out</el-button>
          </div>
        </section>
      </aside>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import {
  ArrowRight,
  Check,
  CircleCheckFilled,
  Document,
  Key,
  Message,
  SwitchButton,
  User as UserIcon,
  Wallet,
} from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import { webApi } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import { formatDate } from '@/utils/money'

const auth = useAuthStore()
const router = useRouter()

const user = computed(() => auth.user)
const loading = ref(false)
async function copyAccountId() {
  if (!user.value) return
  try {
    await navigator.clipboard.writeText(user.value.id)
    ElMessage.success('Account ID copied')
  } catch {
    ElMessage.warning('Select the account ID to copy it manually.')
  }
}
const saving = ref(false)
const loadError = ref('')

const formRef = ref<FormInstance>()
const form = reactive({ name: '' })

const rules: FormRules = {
  name: [
    { required: true, message: 'Please enter a display name', trigger: 'blur' },
    {
      validator: (_rule, value: string, callback) => {
        if (!value || !value.trim()) callback(new Error('Display name cannot be blank'))
        else if (value.trim().length > 80) callback(new Error('Display name must be 80 characters or fewer'))
        else callback()
      },
      trigger: 'blur',
    },
  ],
}

const isDirty = computed(() => (form.name || '').trim() !== (user.value?.name || ''))

const roleLabel = computed(() => {
  const r = (user.value?.role || 'user').toLowerCase()
  if (r === 'admin') return 'Administrator'
  if (r === 'user') return 'Member'
  return r.charAt(0).toUpperCase() + r.slice(1)
})
const roleTagType = computed(() => (user.value?.role === 'admin' ? 'warning' : 'primary'))

function syncForm() {
  form.name = user.value?.name || ''
}

function reset() {
  syncForm()
  formRef.value?.clearValidate()
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    await auth.fetchMe()
    syncForm()
  } catch (e) {
    loadError.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function save() {
  if (!formRef.value) return
  const valid = await formRef.value.validate().catch(() => false)
  if (!valid) return
  const name = form.name.trim()
  if (name === (user.value?.name || '')) return
  saving.value = true
  try {
    const res = await webApi.updateMe({ name })
    auth.setUser(res.user)
    syncForm()
    ElMessage.success('Profile updated')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

function onLogout() {
  auth.logout()
  router.push('/login')
}

onMounted(() => {
  syncForm()
  load()
})
</script>

<style scoped>
.settings-page {
  max-width: 1120px;
}
.mb-16 {
  margin-bottom: 16px;
}
.alert-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
}
.settings-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 340px;
  gap: 20px;
  align-items: start;
}
.profile-panel {
  padding: 24px 26px 26px;
}
.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 18px;
}
.panel-head h3 {
  font-size: 17px;
  font-weight: 700;
  letter-spacing: -0.01em;
  margin-bottom: 4px;
}
.panel-head p {
  font-size: 13px;
}
.sk-form {
  padding: 8px 0;
}
.avatar-row {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 14px 16px;
  border-radius: 14px;
  background: rgba(0, 0, 0, 0.22);
  border: 1px solid var(--border-1);
  margin-bottom: 22px;
}
.avatar {
  width: 50px;
  height: 50px;
  border-radius: 14px;
  display: grid;
  place-items: center;
  font-weight: 800;
  font-size: 17px;
  color: #fff;
  background: linear-gradient(135deg, var(--coral), var(--violet));
  box-shadow: 0 8px 20px rgba(230, 162, 60, 0.25);
  flex-shrink: 0;
}
.avatar-name {
  font-weight: 700;
  font-size: 15px;
  color: var(--text-1);
}
.avatar-mail {
  font-size: 12.5px;
  color: var(--text-3);
  margin-top: 2px;
  word-break: break-all;
}
.settings-form :deep(.el-form-item) {
  margin-bottom: 20px;
}
.field-hint {
  font-size: 12px;
  color: var(--text-3);
  margin-top: 6px;
  line-height: 1.5;
}
.verified {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: #6ee7b7;
  margin-left: 6px;
  font-weight: 600;
}
.form-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 4px;
}
.dirty-hint {
  font-size: 12px;
  color: var(--coral);
  font-weight: 600;
  margin-left: 2px;
}
.side-col {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.side-col .panel {
  padding: 20px 20px 22px;
}
.meta-list {
  display: flex;
  flex-direction: column;
  gap: 0;
  margin: 0;
}
.meta-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 0;
  border-bottom: 1px solid var(--border-1);
  font-size: 13px;
}
.meta-row:last-child {
  border-bottom: none;
  padding-bottom: 0;
}
.meta-row:first-child {
  padding-top: 0;
}
.meta-row dt {
  color: var(--text-3);
  flex-shrink: 0;
}
.meta-row dd {
  color: var(--text-1);
  font-weight: 550;
  margin: 0;
  text-align: right;
  min-width: 0;
  overflow-wrap: anywhere;
}
.mono {
  font-size: 12px;
  color: var(--text-2);
}
.quick-links {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.quick-link {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 12px;
  border-radius: 12px;
  border: 1px solid var(--border-1);
  background: rgba(255, 255, 255, 0.02);
  transition: border-color 0.15s ease, background 0.15s ease, transform 0.15s ease;
}
.quick-link:hover {
  border-color: rgba(230, 162, 60, 0.4);
  background: rgba(230, 162, 60, 0.06);
  transform: translateY(-1px);
}
.ql-icon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: rgba(147, 172, 156, 0.14);
  color: #c4b5fd;
  font-size: 16px;
  flex-shrink: 0;
}
.ql-text {
  display: flex;
  flex-direction: column;
  gap: 1px;
  flex: 1;
  min-width: 0;
}
.ql-text strong {
  font-size: 13.5px;
  color: var(--text-1);
  font-weight: 650;
}
.ql-text small {
  font-size: 11.5px;
  color: var(--text-3);
}
.ql-arrow {
  color: var(--text-4);
  font-size: 13px;
  flex-shrink: 0;
}
.session-panel {
  padding: 16px 20px !important;
}
.session-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.session-row strong {
  font-size: 13.5px;
  color: var(--text-1);
}
.session-row p {
  font-size: 12px;
  margin-top: 2px;
}
@media (max-width: 960px) {
  .settings-grid {
    grid-template-columns: 1fr;
  }
  .profile-panel {
    padding: 20px 18px 22px;
  }
}
</style>
