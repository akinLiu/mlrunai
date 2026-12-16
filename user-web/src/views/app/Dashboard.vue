<template>
  <div class="page">
    <PageHeader
      :title="`Welcome back, ${auth.user?.name?.split(' ')[0] || 'creator'}`"
      subtitle="What would you like to create?"
    >
      <template #actions>
        <el-button :loading="loading" :icon="Refresh" @click="load">Refresh</el-button>
      </template>
    </PageHeader>

    <el-alert v-if="error" type="error" show-icon :closable="false" class="mb-20">
      <template #title>
        {{ error }}
        <el-button size="small" text type="primary" class="retry-btn" @click="load">Retry</el-button>
      </template>
    </el-alert>

    <!-- Quick actions -->
    <div class="quick-row">
      <router-link to="/app/create/image" class="quick-action qa-coral">
        <span class="qa-icon"><el-icon :size="20"><Picture /></el-icon></span>
        <span class="qa-text">
          <strong>New image</strong>
          <small>{{ auth.studioDrafts.image?.prompt ? 'Continue your draft' : 'Start with a prompt' }}</small>
        </span>
        <el-icon class="qa-arrow"><Right /></el-icon>
      </router-link>
      <router-link to="/app/create/video" class="quick-action qa-violet">
        <span class="qa-icon"><el-icon :size="20"><VideoCamera /></el-icon></span>
        <span class="qa-text">
          <strong>New video</strong>
          <small>{{ auth.studioDrafts.video?.prompt ? 'Continue your draft' : 'Turn a prompt into a clip' }}</small>
        </span>
        <el-icon class="qa-arrow"><Right /></el-icon>
      </router-link>
      <button type="button" class="quick-action qa-slate" @click="openNewProject">
        <span class="qa-icon"><el-icon :size="20"><FolderAdd /></el-icon></span>
        <span class="qa-text">
          <strong>New project</strong>
          <small>Group tasks and assets</small>
        </span>
        <el-icon class="qa-arrow"><Right /></el-icon>
      </button>
    </div>

    <!-- Stats -->
    <div class="stats-grid">
      <template v-if="loading && !data">
        <div v-for="i in 4" :key="i" class="stat-card">
          <div class="skeleton" style="height: 36px; width: 36px; border-radius: 10px" />
          <div class="skeleton" style="height: 26px; width: 55%; margin-top: 18px" />
          <div class="skeleton" style="height: 12px; width: 40%; margin-top: 10px" />
        </div>
      </template>
      <template v-else>
        <router-link to="/app/projects" class="stat-card link-card">
          <div class="sc-top">
            <span class="sc-icon icon-violet"><el-icon><FolderOpened /></el-icon></span>
            <span class="sc-label">Projects</span>
          </div>
          <div class="sc-value">{{ data?.projects_count ?? 0 }}</div>
          <div class="sc-sub">Asset workspaces</div>
        </router-link>
        <router-link to="/app/tasks" class="stat-card link-card">
          <div class="sc-top">
            <span class="sc-icon icon-coral"><el-icon><Tickets /></el-icon></span>
            <span class="sc-label">Tasks</span>
          </div>
          <div class="sc-value">{{ data?.tasks_count ?? 0 }}</div>
          <div class="sc-sub">Total submissions</div>
        </router-link>
        <router-link to="/app/tasks?status=in_flight" class="stat-card link-card">
          <div class="sc-top">
            <span class="sc-icon icon-amber"><el-icon><Loading /></el-icon></span>
            <span class="sc-label">In-flight</span>
          </div>
          <div class="sc-value">{{ data?.tasks_in_flight ?? 0 }}</div>
          <div class="sc-sub">
            <template v-if="(data?.tasks_in_flight ?? 0) > 0">Currently generating</template>
            <template v-else>All caught up</template>
          </div>
        </router-link>
        <div class="stat-card">
          <div class="sc-top">
            <span class="sc-icon icon-green"><el-icon><CircleCheck /></el-icon></span>
            <span class="sc-label">Successful</span>
          </div>
          <div class="sc-value">{{ data?.successful_tasks ?? 0 }}</div>
          <div class="sc-sub">
            {{ successRate !== null ? `${successRate}% of all tasks` : 'No tasks yet' }}
          </div>
        </div>
      </template>
    </div>

    <!-- Recent tasks + wallet -->
    <div class="lower-grid">
      <section class="panel recent-panel">
        <div class="panel-head">
          <div>
            <h3>Recent tasks</h3>
            <p class="muted">{{ recent.length ? 'Your latest generations across all projects.' : 'Your first generation will appear here.' }}</p>
          </div>
          <router-link to="/app/tasks" class="head-link">View all <el-icon><Right /></el-icon></router-link>
        </div>

        <div v-if="loading && !recent.length" class="recent-skeleton">
          <div v-for="i in 4" :key="i" class="skeleton" style="height: 46px; margin-bottom: 10px" />
        </div>
        <div v-else-if="!recent.length" class="starter">
          <span class="eyebrow">Studio example</span>
          <h3 class="display">First light</h3>
          <p>Start with a cinematic portrait or turn the scene into a moving shot.</p>
          <div>
            <router-link to="/app/create/image?example=orbit">Try image prompt ↗</router-link>
            <router-link to="/app/create/video?example=orbit">Try video prompt ↗</router-link>
          </div>
        </div>
        <div v-else class="recent-list">
          <button v-for="t in recent" :key="t.id" type="button" class="recent-row" @click="openTask(t.id)">
            <span class="rr-thumb" :class="t.modality === 'video' ? 'thumb-video' : 'thumb-image'">
              <el-icon><component :is="t.modality === 'video' ? 'VideoCamera' : 'Picture'" /></el-icon>
            </span>
            <span class="rr-main">
              <span class="rr-model">{{ t.model_name || t.model_slug }}</span>
              <span class="rr-prompt">{{ t.prompt }}</span>
            </span>
            <span class="rr-meta">
              <StatusTag :status="t.status" size="small" />
              <span class="rr-price">{{ formatUsd(t.price_micros) }}</span>
            </span>
            <span class="rr-time muted">{{ formatDate(t.created_at) }}</span>
          </button>
        </div>
      </section>

      <aside class="panel wallet-panel">
        <div class="panel-head">
          <div>
            <h3>Wallet</h3>
            <p class="muted">Credits are granted by the platform team.</p>
          </div>
        </div>
        <div class="wallet-balance">
          <div class="wb-label">Available</div>
          <div class="wb-value">{{ formatUsd(wallet?.available_micros ?? 0) }}</div>
          <div class="wb-currency">{{ wallet?.currency || 'USD' }}</div>
        </div>
        <div class="wallet-rows">
          <div class="w-row">
            <span class="muted">On hold (in-flight tasks)</span>
            <strong>{{ formatUsd(wallet?.frozen_micros ?? 0) }}</strong>
          </div>
          <div class="w-row">
            <span class="muted">Total balance</span>
            <strong>{{ formatUsd((wallet?.available_micros ?? 0) + (wallet?.frozen_micros ?? 0)) }}</strong>
          </div>
        </div>
        <div v-if="(wallet?.available_micros ?? 0) <= 0" class="wallet-warn">
          <el-icon><Warning /></el-icon>
          <span>Your available balance is empty. Contact the platform team to top up your credits.</span>
        </div>
        <router-link to="/app/wallet"><el-button class="w-btn">View wallet &amp; ledger</el-button></router-link>
      </aside>
    </div>

    <!-- New project dialog -->
    <el-dialog v-model="projectDialog" title="Create a new project" width="440px" :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="createProject">
        <el-form-item label="Project name" required>
          <el-input v-model="projectForm.name" placeholder="e.g. Summer campaign" maxlength="80" show-word-limit @keyup.enter="createProject" />
        </el-form-item>
        <el-form-item label="Description">
          <el-input v-model="projectForm.description" type="textarea" :rows="3" placeholder="What is this project for? (optional)" maxlength="300" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="projectDialog = false">Cancel</el-button>
        <el-button type="primary" :loading="creatingProject" @click="createProject">Create project</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import StatusTag from '@/components/StatusTag.vue'
import { webApi } from '@/api'
import { errorMessage } from '@/api/http'
import { useAuthStore } from '@/stores/auth'
import type { DashboardData, Task } from '@/types'
import { formatDate, formatUsd } from '@/utils/money'

const auth = useAuthStore()
const router = useRouter()

const data = ref<DashboardData | null>(null)
const recent = ref<Task[]>([])
const loading = ref(false)
const error = ref('')

const wallet = computed(() => auth.wallet || data.value?.wallet || null)
const successRate = computed(() => {
  const total = data.value?.tasks_count ?? 0
  if (!total) return null
  return Math.round(((data.value?.successful_tasks ?? 0) / total) * 100)
})

const projectDialog = ref(false)
const creatingProject = ref(false)
const projectForm = reactive({ name: '', description: '' })

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [dash, tasksPage] = await Promise.all([
      webApi.dashboard(),
      webApi.tasks({ page: 1, page_size: 5 }),
    ])
    data.value = dash
    if (dash?.wallet) auth.setWallet(dash.wallet)
    recent.value = tasksPage?.items || []
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function openTask(id: string) {
  router.push(`/app/tasks/${id}`)
}

function openNewProject() {
  projectForm.name = ''
  projectForm.description = ''
  projectDialog.value = true
}

async function createProject() {
  if (creatingProject.value) return
  if (!projectForm.name.trim()) {
    ElMessage.warning('Please enter a project name')
    return
  }
  creatingProject.value = true
  try {
    const p = await webApi.createProject({
      name: projectForm.name.trim(),
      description: projectForm.description.trim() || undefined,
    })
    ElMessage.success('Project created')
    projectDialog.value = false
    router.push(`/app/projects/${p.id}`)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    creatingProject.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.mb-20 {
  margin-bottom: 20px;
}
.retry-btn {
  margin-left: 8px;
}
.stats-grid {
  margin-top: 22px;
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
}
.stat-card {
  display: block;
  padding: 20px;
  border-radius: 18px;
  background: var(--surface-glass);
  border: 1px solid var(--border-1);
  box-shadow: var(--shadow-card);
  color: var(--text-1);
  transition: transform 0.18s ease, border-color 0.18s ease;
  min-width: 0;
}
.link-card:hover {
  transform: translateY(-2px);
  border-color: var(--border-2);
  color: var(--text-1);
}
.sc-top {
  display: flex;
  align-items: center;
  gap: 10px;
}
.sc-icon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  font-size: 17px;
}
.icon-violet {
  color: #c4b5fd;
  background: rgba(147, 172, 156, 0.16);
}
.icon-coral {
  color: #f2bd6d;
  background: rgba(230, 162, 60, 0.16);
}
.icon-amber {
  color: #fcd34d;
  background: rgba(227, 178, 100, 0.14);
}
.icon-green {
  color: #6ee7b7;
  background: rgba(157, 194, 163, 0.14);
}
.sc-label {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-3);
  letter-spacing: 0.02em;
}
.sc-value {
  margin-top: 16px;
  font-size: 28px;
  font-weight: 740;
  letter-spacing: -0.03em;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.sc-sub {
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.quick-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 16px;
  margin-top: 22px;
}
.quick-action {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 16px 18px;
  border-radius: 16px;
  border: 1px solid var(--border-1);
  background: rgba(255, 255, 255, 0.03);
  color: var(--text-1);
  cursor: pointer;
  text-align: left;
  font-family: inherit;
  font-size: inherit;
  transition: transform 0.18s ease, border-color 0.18s ease, background 0.18s ease;
}
.quick-action:hover {
  transform: translateY(-2px);
  border-color: var(--border-2);
  color: var(--text-1);
}
.qa-icon {
  width: 42px;
  height: 42px;
  border-radius: 12px;
  display: grid;
  place-items: center;
  color: #fff;
  flex-shrink: 0;
}
.qa-coral .qa-icon { background: #e6a23c20; color: var(--accent-hi); }
.qa-violet .qa-icon { background: #93ac9c20; color: var(--sage-hi); }
.qa-slate .qa-icon { background: var(--bg-3); color: var(--text-2); }
.qa-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1;
}
.qa-text strong {
  font-size: 14.5px;
  font-weight: 650;
}
.qa-text small {
  font-size: 12.5px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.qa-arrow {
  color: var(--text-4);
  flex-shrink: 0;
}
.qa-coral:hover {
  background: rgba(230, 162, 60, 0.07);
}
.qa-violet:hover {
  background: rgba(147, 172, 156, 0.08);
}

.lower-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.85fr) minmax(280px, 1fr);
  gap: 20px;
  margin-top: 22px;
  align-items: start;
}
.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 20px 22px 14px;
}
.panel-head h3 {
  font-size: 17px;
  font-weight: 680;
}
.panel-head p {
  margin-top: 3px;
  font-size: 13px;
}
.head-link {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
}
.recent-panel {
  padding-bottom: 10px;
}
.starter {
  margin: 6px 12px 2px;
  padding: clamp(20px, 2vw, 32px);
  background: linear-gradient(90deg, #080a0bf5, #080a0bb8 46%, transparent 90%), url(/orbit.jpg) right 36% / 65% auto no-repeat, #080a0b;
  border-radius: var(--radius-md);
}
.starter .eyebrow { color: var(--accent-hi); }
.starter h3 { margin-top: 16px; font-size: 42px; }
.starter p { max-width: min(240px, 62%); font-size: 14px; color: var(--ivory); }
.starter div { display: flex; gap: 10px; flex-wrap: wrap; margin-top: 25px; }
.starter a {
  background: #100f0dd9;
  border: 1px solid var(--border-strong);
  color: var(--ivory);
  font-size: 13px;
  padding: 9px 12px;
  border-radius: var(--radius-sm);
}
.starter a:hover { border-color: var(--accent); color: var(--accent-hi); }
@media (max-width: 640px) {
  .starter { background-size: cover; background-position: center; }
  .starter p { max-width: 78%; }
}
.recent-skeleton {
  padding: 4px 22px 18px;
}
.recent-list {
  padding: 0 10px 10px;
}
.recent-row {
  display: flex;
  align-items: center;
  gap: 14px;
  width: 100%;
  padding: 11px 12px;
  border-radius: 12px;
  border: none;
  background: transparent;
  color: var(--text-1);
  cursor: pointer;
  text-align: left;
  font-family: inherit;
  font-size: inherit;
  transition: background 0.15s ease;
}
.recent-row:hover {
  background: rgba(255, 255, 255, 0.045);
}
.rr-thumb {
  width: 38px;
  height: 38px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  color: #fff;
}
.thumb-image {
  background: linear-gradient(135deg, rgba(230, 162, 60, 0.8), rgba(242, 189, 109, 0.7));
}
.thumb-video {
  background: linear-gradient(135deg, rgba(147, 172, 156, 0.85), rgba(147, 172, 156, 0.7));
}
.rr-main {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1;
}
.rr-model {
  font-size: 11.5px;
  color: var(--text-3);
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.rr-prompt {
  font-size: 13.5px;
  font-weight: 550;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.rr-meta {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}
.rr-price {
  font-size: 13px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
  min-width: 66px;
  text-align: right;
}
.rr-time {
  font-size: 12px;
  flex-shrink: 0;
  min-width: 118px;
  text-align: right;
}
.wallet-panel {
  padding-bottom: 20px;
}
.wallet-balance {
  margin: 0 22px;
  padding: 20px;
  border-radius: 16px;
  background: linear-gradient(150deg, rgba(230, 162, 60, 0.18), rgba(147, 172, 156, 0.16));
  border: 1px solid var(--border-2);
  position: relative;
}
.wb-label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-2);
  text-transform: uppercase;
  letter-spacing: 0.1em;
}
.wb-value {
  font-size: 34px;
  font-weight: 760;
  letter-spacing: -0.03em;
  margin-top: 6px;
  font-variant-numeric: tabular-nums;
}
.wb-currency {
  position: absolute;
  top: 20px;
  right: 20px;
  font-size: 11px;
  font-weight: 700;
  padding: 3px 9px;
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.28);
  color: var(--text-2);
}
.wallet-rows {
  padding: 16px 22px 4px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.w-row {
  display: flex;
  justify-content: space-between;
  font-size: 13.5px;
}
.w-row strong {
  font-variant-numeric: tabular-nums;
}
.wallet-warn {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  margin: 12px 22px 0;
  padding: 10px 12px;
  border-radius: 10px;
  background: rgba(227, 178, 100, 0.08);
  border: 1px solid rgba(227, 178, 100, 0.25);
  color: #fcd34d;
  font-size: 12.5px;
  line-height: 1.5;
}
.wallet-panel .w-btn {
  margin: 14px 22px 0;
  width: calc(100% - 44px);
}

@media (max-width: 1200px) {
  .stats-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .lower-grid {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 820px) {
  .quick-row {
    grid-template-columns: 1fr;
  }
  .rr-time {
    display: none;
  }
}
@media (max-width: 620px) {
  .stat-card { padding: 14px; }
  .sc-sub { white-space: normal; }
  .rr-meta .rr-price {
    display: none;
  }
}
</style>
