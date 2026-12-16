<template>
  <div class="page">
    <PageHeader title="Projects" subtitle="Organize assets, folders and tasks into focused workspaces.">
      <template #actions>
        <el-button :icon="Refresh" :loading="loading" @click="load">Refresh</el-button>
        <el-button type="primary" :icon="Plus" @click="openCreate">New project</el-button>
      </template>
    </PageHeader>

    <!-- Toolbar -->
    <div class="toolbar panel">
      <div class="tb-search">
        <el-input
          v-model="q"
          placeholder="Search projects by name or description…"
          clearable
          :prefix-icon="Search"
          @keyup.enter="applyFilters"
          @clear="applyFilters"
        />
      </div>
      <el-select v-model="status" class="tb-status" placeholder="All statuses" @change="applyFilters">
        <el-option label="All statuses" value="" />
        <el-option label="Active" value="active" />
        <el-option label="Archived" value="archived" />
      </el-select>
      <el-button @click="applyFilters">Search</el-button>
      <div class="tb-view">
        <el-radio-group v-model="view" size="default">
          <el-radio-button value="grid" aria-label="Grid view"><el-icon><Grid /></el-icon></el-radio-button>
          <el-radio-button value="table" aria-label="Table view"><el-icon><List /></el-icon></el-radio-button>
        </el-radio-group>
      </div>
    </div>

    <el-alert v-if="error" type="error" show-icon :closable="false" class="mt-16">
      <template #title>
        {{ error }}
        <el-button size="small" text type="primary" class="retry-btn" @click="load">Retry</el-button>
      </template>
    </el-alert>

    <!-- Loading -->
    <div v-if="loading && !projects.length" class="proj-grid mt-20">
      <div v-for="i in 6" :key="i" class="proj-card">
        <div class="skeleton" style="height: 38px; width: 38px; border-radius: 11px" />
        <div class="skeleton" style="height: 18px; width: 55%; margin-top: 16px" />
        <div class="skeleton" style="height: 12px; width: 90%; margin-top: 12px" />
        <div class="skeleton" style="height: 12px; width: 70%; margin-top: 8px" />
        <div class="skeleton" style="height: 38px; width: 100%; margin-top: 22px" />
      </div>
    </div>

    <!-- Empty -->
    <div v-else-if="!projects.length" class="mt-20">
      <EmptyState
        icon="FolderOpened"
        :title="hasFilters ? 'No projects match your filters' : 'No projects yet'"
        :description="
          hasFilters
            ? 'Try clearing the search or status filter to see all of your projects.'
            : 'Projects keep related assets, folders and generation tasks together. Create your first one to get started.'
        "
      >
        <el-button v-if="hasFilters" @click="clearFilters">Clear filters</el-button>
        <el-button type="primary" :icon="Plus" @click="openCreate">New project</el-button>
      </EmptyState>
    </div>

    <!-- Grid view -->
    <div v-else-if="view === 'grid'" class="proj-grid mt-20">
      <article v-for="p in projects" :key="p.id" class="proj-card" :class="{ archived: p.status === 'archived' }">
        <div class="pc-head">
          <span class="pc-icon" :class="p.is_default ? 'is-default' : ''">
            <el-icon :size="19"><component :is="p.is_default ? 'HomeFilled' : 'Folder'" /></el-icon>
          </span>
          <div class="pc-badges">
            <span v-if="p.is_default" class="badge badge-coral">Default</span>
            <span v-if="p.status === 'archived'" class="badge badge-muted">Archived</span>
          </div>
          <el-dropdown trigger="click" @command="(cmd: string) => onCommand(cmd, p)">
            <button class="icon-btn" type="button" aria-label="Project actions"><el-icon><MoreFilled /></el-icon></button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="open"><el-icon><FolderOpened /></el-icon> Open</el-dropdown-item>
                <el-dropdown-item command="edit"><el-icon><EditPen /></el-icon> Edit details</el-dropdown-item>
                <el-dropdown-item command="toggle">
                  <el-icon><component :is="p.status === 'archived' ? 'RefreshLeft' : 'Box'" /></el-icon>
                  {{ p.status === 'archived' ? 'Unarchive' : 'Archive' }}
                </el-dropdown-item>
                <el-dropdown-item command="delete" divided :disabled="p.is_default">
                  <el-icon><Delete /></el-icon> Delete
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>

        <router-link :to="`/app/projects/${p.id}`" class="pc-name">{{ p.name }}</router-link>
        <p class="pc-desc">{{ p.description || (p.is_default ? 'Default destination for new creations.' : 'Organize your assets and tasks here.') }}</p>

        <div class="pc-stats">
          <div class="pcs">
            <span class="pcs-value">{{ p.assets_count ?? 0 }}</span>
            <span class="pcs-label">Assets</span>
          </div>
          <div class="pcs">
            <span class="pcs-value">{{ p.tasks_count ?? 0 }}</span>
            <span class="pcs-label">Tasks</span>
          </div>
          <div class="pcs pcs-date">
            <span class="pcs-value small">{{ formatDate(p.updated_at || p.created_at) }}</span>
            <span class="pcs-label">Updated</span>
          </div>
        </div>

        <div class="pc-actions">
          <router-link :to="`/app/projects/${p.id}`" class="flex-1">
            <el-button type="primary" class="w-full">Open project</el-button>
          </router-link>
          <el-tooltip
            v-if="p.is_default"
            content="The default project can't be deleted or archived"
            placement="top"
          >
            <span>
              <el-button disabled :icon="Delete" />
            </span>
          </el-tooltip>
          <el-button v-else :icon="Delete" :loading="busyId === p.id" @click="confirmDelete(p)" />
        </div>
      </article>
    </div>

    <!-- Table view -->
    <div v-else class="panel table-wrap mt-20">
      <el-table :data="projects" style="width: 100%" @row-click="(row: Project) => open(row)">
        <el-table-column label="Project" min-width="240">
          <template #default="{ row }">
            <div class="t-name">
              <span class="t-icon"><el-icon><component :is="row.is_default ? 'HomeFilled' : 'Folder'" /></el-icon></span>
              <div class="t-name-text">
                <span class="t-name-main">{{ row.name }}</span>
                <span class="t-name-desc">{{ row.description || 'No description' }}</span>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="Status" width="140">
          <template #default="{ row }">
            <span v-if="row.is_default" class="badge badge-coral">Default</span>
            <span class="badge" :class="row.status === 'archived' ? 'badge-muted' : 'badge-green'">
              {{ row.status === 'archived' ? 'Archived' : 'Active' }}
            </span>
          </template>
        </el-table-column>
        <el-table-column label="Assets" width="90" align="right">
          <template #default="{ row }">{{ row.assets_count ?? 0 }}</template>
        </el-table-column>
        <el-table-column label="Tasks" width="90" align="right">
          <template #default="{ row }">{{ row.tasks_count ?? 0 }}</template>
        </el-table-column>
        <el-table-column label="Updated" width="170">
          <template #default="{ row }">{{ formatDate(row.updated_at || row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="Actions" width="240" align="right">
          <template #default="{ row }">
            <div class="t-actions" @click.stop>
              <el-button size="small" type="primary" @click="open(row)">Open</el-button>
              <el-button size="small" @click="toggleArchive(row)">
                {{ row.status === 'archived' ? 'Unarchive' : 'Archive' }}
              </el-button>
              <el-tooltip v-if="row.is_default" content="The default project can't be deleted" placement="top">
                <span><el-button size="small" disabled :icon="Delete" /></span>
              </el-tooltip>
              <el-button v-else size="small" :icon="Delete" :loading="busyId === row.id" @click="confirmDelete(row)" />
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- Pagination -->
    <div v-if="total > pageSize" class="pager">
      <span class="muted pager-info">{{ total }} project{{ total === 1 ? '' : 's' }}</span>
      <el-pagination
        v-model:current-page="page"
        :page-size="pageSize"
        :total="total"
        background
        layout="prev, pager, next"
        @current-change="load"
      />
    </div>

    <!-- Create / Edit dialog -->
    <el-dialog v-model="dialog" :title="editing ? 'Edit project' : 'Create a new project'" width="460px" :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="save">
        <el-form-item label="Project name" required>
          <el-input v-model="form.name" placeholder="e.g. Product launch visuals" maxlength="80" show-word-limit @keyup.enter="save" />
        </el-form-item>
        <el-form-item label="Description">
          <el-input v-model="form.description" type="textarea" :rows="3" placeholder="What is this project for? (optional)" maxlength="300" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialog = false">Cancel</el-button>
        <el-button type="primary" :loading="saving" @click="save">{{ editing ? 'Save changes' : 'Create project' }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Search, Refresh, Delete, Grid, List } from '@element-plus/icons-vue'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import { webApi } from '@/api'
import { errorMessage } from '@/api/http'
import type { Project } from '@/types'
import { formatDate } from '@/utils/money'

const router = useRouter()
const projects = ref<Project[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 12
const q = ref('')
const status = ref('')
const view = ref<'grid' | 'table'>('grid')
const loading = ref(false)
const error = ref('')
const busyId = ref('')

const hasFilters = computed(() => q.value.trim() !== '' || status.value !== '')

const dialog = ref(false)
const editing = ref<Project | null>(null)
const saving = ref(false)
const form = reactive({ name: '', description: '' })

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await webApi.projects({ page: page.value, page_size: pageSize, q: q.value.trim() || undefined, status: status.value || undefined })
    projects.value = res?.items || []
    total.value = res?.total ?? projects.value.length
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function applyFilters() {
  page.value = 1
  load()
}

function clearFilters() {
  q.value = ''
  status.value = ''
  applyFilters()
}

function open(p: Project) {
  router.push(`/app/projects/${p.id}`)
}

function openCreate() {
  editing.value = null
  form.name = ''
  form.description = ''
  dialog.value = true
}

function openEdit(p: Project) {
  editing.value = p
  form.name = p.name
  form.description = p.description || ''
  dialog.value = true
}

async function save() {
  if (saving.value) return
  if (!form.name.trim()) {
    ElMessage.warning('Please enter a project name')
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      await webApi.updateProject(editing.value.id, { name: form.name.trim(), description: form.description.trim() })
      ElMessage.success('Project updated')
    } else {
      await webApi.createProject({ name: form.name.trim(), description: form.description.trim() || undefined })
      ElMessage.success('Project created')
    }
    dialog.value = false
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

async function toggleArchive(p: Project) {
  if (p.is_default) {
    ElMessage.warning('The default project cannot be archived.')
    return
  }
  const next = p.status === 'archived' ? 'active' : 'archived'
  if (next === 'archived') {
    try {
      await ElMessageBox.confirm(
        `Archive "${p.name}"? Archived projects stay intact but are hidden from active work. You can unarchive at any time.`,
        'Archive project',
        { confirmButtonText: 'Archive', cancelButtonText: 'Cancel', type: 'warning' },
      )
    } catch {
      return
    }
  }
  busyId.value = p.id
  try {
    await webApi.updateProject(p.id, { status: next })
    ElMessage.success(next === 'archived' ? 'Project archived' : 'Project restored')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyId.value = ''
  }
}

async function confirmDelete(p: Project) {
  if (p.is_default) {
    ElMessage.warning('The default project cannot be deleted.')
    return
  }
  try {
    await ElMessageBox.confirm(
      `Delete "${p.name}"? Its assets will be removed from your library (tasks are kept without a project). This cannot be undone.`,
      'Delete project',
      { confirmButtonText: 'Delete project', cancelButtonText: 'Cancel', type: 'error', confirmButtonClass: 'el-button--danger' },
    )
  } catch {
    return
  }
  busyId.value = p.id
  try {
    await webApi.deleteProject(p.id)
    ElMessage.success('Project deleted')
    if (projects.value.length === 1 && page.value > 1) page.value -= 1
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyId.value = ''
  }
}

function onCommand(cmd: string, p: Project) {
  if (cmd === 'open') open(p)
  if (cmd === 'edit') openEdit(p)
  if (cmd === 'toggle') toggleArchive(p)
  if (cmd === 'delete') confirmDelete(p)
}

onMounted(load)
</script>

<style scoped>
.mt-16 {
  margin-top: 16px;
}
.mt-20 {
  margin-top: 20px;
}
.retry-btn {
  margin-left: 8px;
}
.toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 14px;
  flex-wrap: wrap;
  border-radius: 16px;
}
.tb-search {
  flex: 1;
  min-width: 220px;
}
.tb-status {
  width: 170px;
}
.tb-view {
  margin-left: auto;
}
.tb-view :deep(.el-radio-button__inner) {
  padding: 9px 12px;
}
.pager {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 22px;
  gap: 12px;
}
.pager-info {
  font-size: 13px;
}

.proj-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: 18px;
}
.proj-card {
  display: flex;
  flex-direction: column;
  padding: 20px;
  border-radius: 18px;
  background: var(--surface-glass);
  border: 1px solid var(--border-1);
  box-shadow: var(--shadow-card);
  transition: transform 0.18s ease, border-color 0.18s ease;
  min-width: 0;
}
.proj-card:hover {
  transform: translateY(-2px);
  border-color: var(--border-2);
}
.proj-card.archived {
  opacity: 0.78;
}
.pc-head {
  display: flex;
  align-items: center;
  gap: 8px;
}
.pc-icon {
  width: 38px;
  height: 38px;
  border-radius: 11px;
  display: grid;
  place-items: center;
  background: rgba(147, 172, 156, 0.14);
  color: #c4b5fd;
  flex-shrink: 0;
}
.pc-icon.is-default {
  background: linear-gradient(135deg, rgba(230, 162, 60, 0.28), rgba(242, 189, 109, 0.2));
  color: #f2bd6d;
}
.pc-badges {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-left: 2px;
}
.badge {
  display: inline-flex;
  align-items: center;
  font-size: 11px;
  font-weight: 650;
  padding: 2px 9px;
  border-radius: 999px;
  border: 1px solid transparent;
  white-space: nowrap;
}
.badge-coral {
  color: #f2bd6d;
  background: rgba(230, 162, 60, 0.12);
  border-color: rgba(230, 162, 60, 0.3);
}
.badge-muted {
  color: var(--text-3);
  background: rgba(255, 255, 255, 0.05);
  border-color: var(--border-2);
}
.badge-green {
  color: #6ee7b7;
  background: rgba(157, 194, 163, 0.1);
  border-color: rgba(157, 194, 163, 0.28);
}
.icon-btn {
  margin-left: auto;
  width: 30px;
  height: 30px;
  border-radius: 9px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-3);
  display: grid;
  place-items: center;
  cursor: pointer;
  transition: all 0.15s ease;
}
.icon-btn:hover {
  background: rgba(255, 255, 255, 0.07);
  color: var(--text-1);
}
.pc-name {
  margin-top: 16px;
  font-size: 18px;
  font-weight: 680;
  letter-spacing: -0.015em;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pc-name:hover {
  color: var(--coral-soft);
}
.pc-desc {
  margin-top: 6px;
  font-size: 13.5px;
  color: var(--text-3);
  line-height: 1.55;
  min-height: 42px;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.pc-stats {
  margin-top: 16px;
  display: grid;
  grid-template-columns: auto auto 1fr;
  gap: 18px;
  padding: 12px 14px;
  border-radius: 12px;
  background: rgba(0, 0, 0, 0.22);
  border: 1px solid var(--border-1);
}
.pcs {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.pcs-date {
  text-align: right;
}
.pcs-value {
  font-size: 17px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.pcs-value.small {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-2);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pcs-label {
  font-size: 11px;
  color: var(--text-3);
  text-transform: uppercase;
  letter-spacing: 0.08em;
  font-weight: 600;
}
.pc-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 16px;
}
.flex-1 {
  flex: 1;
}
.w-full {
  width: 100%;
}
.table-wrap {
  padding: 6px 14px 10px;
  overflow-x: auto;
}
.t-name {
  display: flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
}
.t-icon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: rgba(147, 172, 156, 0.14);
  color: #c4b5fd;
  flex-shrink: 0;
}
.t-name-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.t-name-main {
  font-weight: 620;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.t-name-desc {
  font-size: 12.5px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.t-actions {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  justify-content: flex-end;
}
.t-actions .el-button + .el-button {
  margin-left: 0;
}
@media (max-width: 700px) {
  .tb-search { flex-basis: 100%; }
  .tb-status {
    flex: 1; min-width: 110px;
  }
  .tb-view {
    margin-left: 0;
  }
  .proj-grid {
    grid-template-columns: 1fr;
  }
}
</style>
