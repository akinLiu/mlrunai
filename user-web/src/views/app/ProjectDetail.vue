<template>
  <div class="page">
    <!-- Loading -->
    <template v-if="loadingProject && !project">
      <div class="skeleton" style="height: 26px; width: 180px" />
      <div class="skeleton" style="height: 44px; width: 55%; margin-top: 18px" />
      <div class="skeleton" style="height: 16px; width: 75%; margin-top: 14px" />
      <div class="skeleton" style="height: 120px; width: 100%; margin-top: 28px; border-radius: 18px" />
    </template>

    <!-- Project load error -->
    <EmptyState
      v-else-if="projectError && !project"
      icon="WarningFilled"
      title="We couldn't load this project"
      :description="projectError"
    >
      <el-button @click="loadProject">Retry</el-button>
      <router-link to="/app/projects"><el-button type="primary">Back to projects</el-button></router-link>
    </EmptyState>

    <template v-else-if="project">
      <PageHeader
        :title="project.name"
        :subtitle="project.description || 'Manage project files and track generations.'"
        back-to="/app/projects"
        back-label="All projects"
        :eyebrow="project.is_default ? 'Default project' : project.status === 'archived' ? 'Archived project' : undefined"
      >
        <template #actions>
          <el-button :icon="EditPen" @click="openEditProject">Edit</el-button>
          <router-link :to="{ path: '/app/create/image', query: { project_id: project.id } }">
            <el-button :icon="Picture">Create image</el-button>
          </router-link>
          <router-link :to="{ path: '/app/create/video', query: { project_id: project.id } }">
            <el-button type="primary" :icon="VideoCamera">Create video</el-button>
          </router-link>
        </template>
      </PageHeader>

      <!-- Summary strip -->
      <div class="summary-strip">
        <div class="sum-item">
          <span class="sum-icon si-coral"><el-icon><Picture /></el-icon></span>
          <div>
            <div class="sum-value">{{ project.assets_count ?? assets.length }}</div>
            <div class="sum-label">Assets</div>
          </div>
        </div>
        <div class="sum-item">
          <span class="sum-icon si-violet"><el-icon><Tickets /></el-icon></span>
          <div>
            <div class="sum-value">{{ project.tasks_count ?? tasksTotal }}</div>
            <div class="sum-label">Tasks</div>
          </div>
        </div>
        <div class="sum-item">
          <span class="sum-icon si-amber"><el-icon><Folder /></el-icon></span>
          <div>
            <div class="sum-value">{{ folders.length }}</div>
            <div class="sum-label">Folders</div>
          </div>
        </div>
        <div class="sum-item">
          <span class="sum-icon si-teal"><el-icon><PriceTag /></el-icon></span>
          <div>
            <div class="sum-value">{{ tags.length }}</div>
            <div class="sum-label">Tags</div>
          </div>
        </div>
        <div class="sum-item sum-date">
          <div>
            <div class="sum-value small">{{ formatDate(project.created_at) }}</div>
            <div class="sum-label">Created</div>
          </div>
        </div>
      </div>

      <!-- Folders & tags management -->
      <section class="panel org-panel">
        <div class="org-block">
          <div class="org-head">
            <h3><el-icon><FolderOpened /></el-icon> Folders</h3>
            <el-button size="small" :icon="Plus" @click="openFolderDialog()">New folder</el-button>
          </div>
          <div class="folder-chips">
            <button type="button" class="fchip" :class="{ active: folderFilter === 'all' }" @click="setFolder('all')">
              <el-icon><Collection /></el-icon> All assets
            </button>
            <button type="button" class="fchip" :class="{ active: folderFilter === 'none' }" @click="setFolder('none')">
              <el-icon><Box /></el-icon> Unfiled
            </button>
            <div
              v-for="f in folders"
              :key="f.id"
              class="fchip folder-chip"
              :class="{ active: folderFilter === f.id }"
              role="button"
              tabindex="0"
              @click="setFolder(f.id)"
              @keyup.enter="setFolder(f.id)"
            >
              <el-icon><Folder /></el-icon>
              <span class="fchip-name">{{ f.name }}</span>
              <span class="fchip-count">{{ folderCount(f.id) }}</span>
              <el-dropdown trigger="click" @command="(cmd: string) => onFolderCommand(cmd, f)" @click.stop>
                <button type="button" class="fchip-more" aria-label="Folder actions" @click.stop>
                  <el-icon><MoreFilled /></el-icon>
                </button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="rename"><el-icon><EditPen /></el-icon> Rename</el-dropdown-item>
                    <el-dropdown-item command="delete"><el-icon><Delete /></el-icon> Delete</el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
            <span v-if="!folders.length" class="org-hint">No folders yet — create one to group assets.</span>
          </div>
        </div>

        <div class="org-divider" />

        <div class="org-block">
          <div class="org-head">
            <h3><el-icon><PriceTag /></el-icon> Tags</h3>
            <el-button size="small" :icon="Plus" @click="openTagDialog">New tag</el-button>
          </div>
          <div class="tag-list">
            <span v-for="t in tags" :key="t.id" class="tag-pill" :style="tagStyle(t.color)">
              <span class="tag-dot" :style="{ background: t.color || '#e6a23c' }" />
              {{ t.name }}
              <button type="button" class="tag-x" :aria-label="`Delete tag ${t.name}`" @click="confirmDeleteTag(t)">
                <el-icon><Close /></el-icon>
              </button>
            </span>
            <span v-if="!tags.length" class="org-hint">No tags yet — add colored labels for quick organization.</span>
          </div>
        </div>
      </section>

      <!-- Assets -->
      <section class="panel assets-panel">
        <div class="panel-head">
          <div>
            <h3>Assets</h3>
            <p class="muted">
              {{ filteredAssets.length }} asset{{ filteredAssets.length === 1 ? '' : 's' }}
              <template v-if="folderFilter !== 'all'"> · {{ folderLabel }}</template>
              <template v-if="kindFilter"> · {{ kindFilter }}</template>
            </p>
          </div>
          <div class="head-actions">
            <el-radio-group v-model="kindFilter" size="small">
              <el-radio-button value="">All</el-radio-button>
              <el-radio-button value="image">Images</el-radio-button>
              <el-radio-button value="video">Videos</el-radio-button>
            </el-radio-group>
            <el-button type="primary" :icon="Upload" :loading="uploading" @click="pickFile">
              {{ uploading ? `Uploading ${uploadPct}%` : 'Upload' }}
            </el-button>
            <input ref="fileInput" type="file" class="hidden-input" accept="image/png,image/jpeg,image/webp,image/gif,video/mp4,video/webm,video/quicktime" multiple @change="onFilesPicked" />
          </div>
        </div>

        <el-alert v-if="assetsError" type="error" show-icon :closable="false" class="mx-20 mb-12">
          <template #title>
            {{ assetsError }}
            <el-button size="small" text type="primary" @click="loadAssets">Retry</el-button>
          </template>
        </el-alert>

        <div v-if="loadingAssets && !assets.length" class="assets-grid">
          <div v-for="i in 8" :key="i" class="asset-card">
            <div class="skeleton" style="aspect-ratio: 4/3; width: 100%; border-radius: 0" />
            <div class="asset-body">
              <div class="skeleton" style="height: 12px; width: 70%" />
              <div class="skeleton" style="height: 10px; width: 45%; margin-top: 8px" />
            </div>
          </div>
        </div>

        <div v-else-if="!filteredAssets.length" class="assets-empty">
          <EmptyState
            :icon="folderFilter !== 'all' || kindFilter ? 'Filter' : 'Picture'"
            :title="assets.length ? 'No assets match these filters' : 'This project has no assets yet'"
            :description="
              assets.length
                ? 'Try another folder or file type, or upload new media into this project.'
                : 'Upload reference images and videos, or generate new ones with Image Studio and Video Studio.'
            "
            compact
          >
            <el-button v-if="assets.length" @click="resetAssetFilters">Clear filters</el-button>
            <el-button :icon="Upload" @click="pickFile">Upload files</el-button>
            <router-link :to="{ path: '/app/create/image', query: { project_id: project.id } }">
              <el-button type="primary">Generate an image</el-button>
            </router-link>
          </EmptyState>
        </div>

        <div v-else class="assets-grid">
          <article v-for="a in filteredAssets" :key="a.id" class="asset-card">
            <button type="button" class="asset-thumb" :title="`Preview ${a.filename}`" @click="openPreview(a)">
              <img v-if="a.kind === 'image'" :src="a.content_url" :alt="a.filename" loading="lazy" />
              <video v-else-if="a.kind === 'video'" :src="a.content_url" muted preload="metadata" />
              <span v-else class="asset-other"><el-icon :size="28"><Document /></el-icon></span>
              <span class="asset-kind" :class="a.kind">
                <el-icon><component :is="a.kind === 'video' ? 'VideoCamera' : a.kind === 'image' ? 'Picture' : 'Document'" /></el-icon>
                {{ a.kind }}
              </span>
              <span v-if="a.kind === 'video'" class="play-badge"><el-icon :size="20"><VideoPlay /></el-icon></span>
            </button>
            <div class="asset-body">
              <div class="asset-name" :title="a.filename">{{ a.filename }}</div>
              <div class="asset-meta">
                <span>{{ a.source }}</span>
                <span>·</span>
                <span>{{ formatBytes(a.size_bytes) }}</span>
              </div>
              <div class="asset-folder">
                <el-icon><Folder /></el-icon>
                {{ a.folder_id ? folderName(a.folder_id) : 'Unfiled' }}
              </div>
              <div class="asset-actions">
                <el-tooltip content="Preview" placement="top">
                  <el-button size="small" :icon="View" @click="openPreview(a)" />
                </el-tooltip>
                <el-tooltip content="Download" placement="top">
                  <el-button size="small" :icon="Download" @click="downloadAsset(a)" />
                </el-tooltip>
                <el-tooltip content="Rename" placement="top">
                  <el-button size="small" :icon="EditPen" @click="openRename(a)" />
                </el-tooltip>
                <el-tooltip content="Move to folder" placement="top">
                  <el-button size="small" :icon="FolderOpened" @click="openMove(a)" />
                </el-tooltip>
                <el-tooltip content="Delete" placement="top">
                  <el-button size="small" :icon="Delete" :loading="busyAssetId === a.id" @click="confirmDeleteAsset(a)" />
                </el-tooltip>
              </div>
            </div>
          </article>
        </div>
      </section>

      <!-- Project tasks -->
      <section class="panel tasks-panel">
        <div class="panel-head">
          <div>
            <h3>Project tasks</h3>
            <p class="muted">Every generation submitted in this project.</p>
          </div>
          <router-link :to="{ path: '/app/tasks', query: { project_id: project.id } }" class="head-link">
            View all <el-icon><Right /></el-icon>
          </router-link>
        </div>

        <el-alert v-if="tasksError" type="error" show-icon :closable="false" class="mx-20 mb-12">
          <template #title>{{ tasksError }} <el-button size="small" text type="primary" @click="loadTasks">Retry</el-button></template>
        </el-alert>

        <div v-if="loadingTasks && !tasks.length" class="mx-20 mb-20">
          <div v-for="i in 3" :key="i" class="skeleton" style="height: 44px; margin-bottom: 10px" />
        </div>
        <div v-else-if="!tasks.length" class="tasks-empty">
          <EmptyState icon="MagicStick" title="No tasks in this project yet" description="Use the create buttons above to generate your first image or video here." compact>
            <router-link :to="{ path: '/app/create/image', query: { project_id: project.id } }">
              <el-button type="primary">Create an image</el-button>
            </router-link>
            <router-link :to="{ path: '/app/create/video', query: { project_id: project.id } }">
              <el-button>Create a video</el-button>
            </router-link>
          </EmptyState>
        </div>
        <div v-else class="table-scroll">
          <el-table :data="tasks" style="width: 100%" @row-click="(row: Task) => openTask(row)">
            <el-table-column label="Task" min-width="260">
              <template #default="{ row }">
                <div class="t-task">
                  <span class="t-task-icon" :class="row.modality === 'video' ? 'is-video' : 'is-image'">
                    <el-icon><component :is="row.modality === 'video' ? 'VideoCamera' : 'Picture'" /></el-icon>
                  </span>
                  <div class="t-task-text">
                    <span class="t-task-model">{{ row.model_name || row.model_slug }} · {{ row.model_version_label || row.model_version }}</span>
                    <span class="t-task-prompt">{{ row.prompt }}</span>
                  </div>
                </div>
              </template>
            </el-table-column>
            <el-table-column label="Status" width="130">
              <template #default="{ row }"><StatusTag :status="row.status" size="small" /></template>
            </el-table-column>
            <el-table-column label="Price" width="110" align="right">
              <template #default="{ row }"><span class="t-price">{{ formatUsd(row.price_micros) }}</span></template>
            </el-table-column>
            <el-table-column label="Created" width="170">
              <template #default="{ row }"><span class="muted">{{ formatDate(row.created_at) }}</span></template>
            </el-table-column>
          </el-table>
        </div>
      </section>
    </template>

    <!-- Edit project dialog -->
    <el-dialog v-model="editDialog" title="Edit project" width="460px" :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="saveProject">
        <el-form-item label="Project name" required>
          <el-input v-model="editForm.name" maxlength="80" show-word-limit @keyup.enter="saveProject" />
        </el-form-item>
        <el-form-item label="Description">
          <el-input v-model="editForm.description" type="textarea" :rows="3" maxlength="300" placeholder="What is this project for?" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editDialog = false">Cancel</el-button>
        <el-button type="primary" :loading="savingProject" @click="saveProject">Save changes</el-button>
      </template>
    </el-dialog>

    <!-- Folder dialog -->
    <el-dialog v-model="folderDialog" :title="editingFolder ? 'Rename folder' : 'New folder'" width="420px" :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="saveFolder">
        <el-form-item label="Folder name" required>
          <el-input v-model="folderNameInput" placeholder="e.g. References" maxlength="60" show-word-limit @keyup.enter="saveFolder" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="folderDialog = false">Cancel</el-button>
        <el-button type="primary" :loading="savingFolder" @click="saveFolder">{{ editingFolder ? 'Rename' : 'Create folder' }}</el-button>
      </template>
    </el-dialog>

    <!-- Tag dialog -->
    <el-dialog v-model="tagDialog" title="New tag" width="420px" :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="saveTag">
        <el-form-item label="Tag name" required>
          <el-input v-model="tagForm.name" placeholder="e.g. Approved" maxlength="40" show-word-limit @keyup.enter="saveTag" />
        </el-form-item>
        <el-form-item label="Color">
          <div class="color-row">
            <el-color-picker v-model="tagForm.color" :predefine="presetColors" />
            <div class="color-swatches">
              <button
                v-for="c in presetColors"
                :key="c"
                type="button"
                class="swatch"
                :class="{ active: tagForm.color === c }"
                :style="{ background: c }"
                :aria-label="c"
                @click="tagForm.color = c"
              />
            </div>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="tagDialog = false">Cancel</el-button>
        <el-button type="primary" :loading="savingTag" @click="saveTag">Create tag</el-button>
      </template>
    </el-dialog>

    <!-- Rename asset dialog -->
    <el-dialog v-model="renameDialog" title="Rename asset" width="420px" :close-on-click-modal="false">
      <el-form label-position="top" @submit.prevent="saveRename">
        <el-form-item label="File name" required>
          <el-input v-model="renameInput" maxlength="200" @keyup.enter="saveRename" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="renameDialog = false">Cancel</el-button>
        <el-button type="primary" :loading="savingAsset" @click="saveRename">Rename</el-button>
      </template>
    </el-dialog>

    <!-- Move asset dialog -->
    <el-dialog v-model="moveDialog" title="Move to folder" width="420px" :close-on-click-modal="false">
      <p class="dialog-hint">Choose a folder for <strong>{{ moveTarget?.filename }}</strong>.</p>
      <el-select v-model="moveFolderId" placeholder="Select folder" style="width: 100%" size="large">
        <el-option label="No folder (Unfiled)" value="__none__" />
        <el-option v-for="f in folders" :key="f.id" :label="f.name" :value="f.id" />
      </el-select>
      <template #footer>
        <el-button @click="moveDialog = false">Cancel</el-button>
        <el-button type="primary" :loading="savingAsset" @click="saveMove">Move</el-button>
      </template>
    </el-dialog>

    <!-- Preview dialog -->
    <el-dialog v-model="previewDialog" :title="previewAsset?.filename || 'Preview'" width="860px" class="preview-dialog" destroy-on-close>
      <div v-if="previewAsset" class="preview-body">
        <img v-if="previewAsset.kind === 'image'" :src="previewAsset.content_url" :alt="previewAsset.filename" class="preview-media" />
        <video v-else-if="previewAsset.kind === 'video'" :src="previewAsset.content_url" controls autoplay class="preview-media" />
        <div v-else class="preview-other">
          <el-icon :size="40"><Document /></el-icon>
          <span>No inline preview for this file type.</span>
        </div>
        <ReferenceLinks :asset="previewAsset" />
        <div class="preview-meta">
          <div class="pm-item"><span class="muted">Type</span><span>{{ previewAsset.content_type }}</span></div>
          <div class="pm-item"><span class="muted">Size</span><span>{{ formatBytes(previewAsset.size_bytes) }}</span></div>
          <div class="pm-item"><span class="muted">Source</span><span>{{ previewAsset.source }}</span></div>
          <div class="pm-item"><span class="muted">Folder</span><span>{{ previewAsset.folder_id ? folderName(previewAsset.folder_id) : 'Unfiled' }}</span></div>
          <div class="pm-item"><span class="muted">Created</span><span>{{ formatDate(previewAsset.created_at) }}</span></div>
        </div>
      </div>
      <template #footer>
        <el-button @click="previewDialog = false">Close</el-button>
        <el-button type="primary" :icon="Download" @click="downloadAsset(previewAsset)">Download</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  Plus,
  EditPen,
  Delete,
  Upload,
  Download,
  View,
  Picture,
  VideoCamera,
  FolderOpened,
} from '@element-plus/icons-vue'
import ReferenceLinks from '@/components/ReferenceLinks.vue'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import StatusTag from '@/components/StatusTag.vue'
import { webApi } from '@/api'
import { errorMessage } from '@/api/http'
import type { Asset, Folder, ProjectDetail, Tag, Task } from '@/types'
import { formatBytes, formatDate, formatUsd } from '@/utils/money'

const route = useRoute()
const router = useRouter()
const projectId = computed(() => String(route.params.id || ''))

const project = ref<ProjectDetail | null>(null)
const folders = ref<Folder[]>([])
const tags = ref<Tag[]>([])
const loadingProject = ref(false)
const projectError = ref('')

const assets = ref<Asset[]>([])
const assetsTotal = ref(0)
const loadingAssets = ref(false)
const assetsError = ref('')
const folderFilter = ref<'all' | 'none' | string>('all')
const kindFilter = ref('')

const tasks = ref<Task[]>([])
const tasksTotal = ref(0)
const loadingTasks = ref(false)
const tasksError = ref('')

const fileInput = ref<HTMLInputElement | null>(null)
const uploading = ref(false)
const uploadPct = ref(0)
const busyAssetId = ref('')

// Edit project
const editDialog = ref(false)
const savingProject = ref(false)
const editForm = reactive({ name: '', description: '' })

// Folder dialog
const folderDialog = ref(false)
const editingFolder = ref<Folder | null>(null)
const folderNameInput = ref('')
const savingFolder = ref(false)

// Tag dialog
const tagDialog = ref(false)
const savingTag = ref(false)
const tagForm = reactive({ name: '', color: '#e6a23c' })
const presetColors = ['#e6a23c', '#f2bd6d', '#93ac9c', '#93ac9c', '#9dc2a3', '#e3b264', '#dd7c68', '#94a3b8']

// Asset dialogs
const renameDialog = ref(false)
const renameInput = ref('')
const renameTarget = ref<Asset | null>(null)
const moveDialog = ref(false)
const moveFolderId = ref('__none__')
const moveTarget = ref<Asset | null>(null)
const savingAsset = ref(false)
const previewDialog = ref(false)
const previewAsset = ref<Asset | null>(null)

const folderLabel = computed(() => {
  if (folderFilter.value === 'all') return 'All assets'
  if (folderFilter.value === 'none') return 'Unfiled'
  return folderName(folderFilter.value)
})

// When a specific folder is chosen the API filters by folder; kind is always filtered client-side.
const filteredAssets = computed(() => {
  let list = assets.value
  if (folderFilter.value === 'none') list = list.filter((a) => !a.folder_id)
  if (kindFilter.value) list = list.filter((a) => a.kind === kindFilter.value)
  return list
})

function folderName(id: string) {
  return folders.value.find((f) => f.id === id)?.name || 'Unknown folder'
}
function folderCount(id: string) {
  return assets.value.filter((a) => a.folder_id === id).length
}
function tagStyle(color: string) {
  const c = color || '#e6a23c'
  return { borderColor: c + '66', background: c + '1a', color: c }
}

async function loadProject() {
  if (!projectId.value) return
  loadingProject.value = true
  projectError.value = ''
  try {
    const p = await webApi.project(projectId.value)
    project.value = p
    folders.value = p.folders || []
    tags.value = p.tags || []
  } catch (e) {
    projectError.value = errorMessage(e)
  } finally {
    loadingProject.value = false
  }
}

async function loadAssets() {
  if (!projectId.value) return
  loadingAssets.value = true
  assetsError.value = ''
  try {
    const specific = folderFilter.value !== 'all' && folderFilter.value !== 'none' ? folderFilter.value : undefined
    const res = await webApi.assets({
      project_id: projectId.value,
      folder_id: specific,
      page: 1,
      page_size: 100,
    })
    assets.value = res?.items || []
    assetsTotal.value = res?.total ?? assets.value.length
  } catch (e) {
    assetsError.value = errorMessage(e)
  } finally {
    loadingAssets.value = false
  }
}

async function loadTasks() {
  if (!projectId.value) return
  loadingTasks.value = true
  tasksError.value = ''
  try {
    const res = await webApi.tasks({ project_id: projectId.value, page: 1, page_size: 8 })
    tasks.value = res?.items || []
    tasksTotal.value = res?.total ?? tasks.value.length
  } catch (e) {
    tasksError.value = errorMessage(e)
  } finally {
    loadingTasks.value = false
  }
}

async function refreshCounts() {
  // Keep header counts in sync without a full skeleton flash.
  try {
    const p = await webApi.project(projectId.value)
    if (project.value) {
      project.value.assets_count = p.assets_count
      project.value.tasks_count = p.tasks_count
      project.value.name = p.name
      project.value.description = p.description
    }
    folders.value = p.folders || folders.value
    tags.value = p.tags || tags.value
  } catch {
    /* non-fatal */
  }
}

function setFolder(f: string) {
  if (folderFilter.value === f) return
  folderFilter.value = f
  loadAssets()
}
function resetAssetFilters() {
  folderFilter.value = 'all'
  kindFilter.value = ''
  loadAssets()
}

// ---------- Edit project ----------
function openEditProject() {
  if (!project.value) return
  editForm.name = project.value.name
  editForm.description = project.value.description || ''
  editDialog.value = true
}
async function saveProject() {
  if (savingProject.value || !project.value) return
  if (!editForm.name.trim()) {
    ElMessage.warning('Please enter a project name')
    return
  }
  savingProject.value = true
  try {
    const updated = await webApi.updateProject(project.value.id, {
      name: editForm.name.trim(),
      description: editForm.description.trim(),
    })
    project.value = { ...project.value, ...updated }
    ElMessage.success('Project updated')
    editDialog.value = false
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingProject.value = false
  }
}

// ---------- Folders ----------
function openFolderDialog(f?: Folder) {
  editingFolder.value = f || null
  folderNameInput.value = f?.name || ''
  folderDialog.value = true
}
async function saveFolder() {
  if (savingFolder.value || !project.value) return
  const name = folderNameInput.value.trim()
  if (!name) {
    ElMessage.warning('Please enter a folder name')
    return
  }
  savingFolder.value = true
  try {
    if (editingFolder.value) {
      const updated = await webApi.updateFolder(editingFolder.value.id, { name })
      const idx = folders.value.findIndex((x) => x.id === updated.id)
      if (idx >= 0) folders.value[idx] = updated
      ElMessage.success('Folder renamed')
    } else {
      const created = await webApi.createFolder(project.value.id, { name })
      folders.value.push(created)
      ElMessage.success('Folder created')
    }
    folderDialog.value = false
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingFolder.value = false
  }
}
async function confirmDeleteFolder(f: Folder) {
  try {
    await ElMessageBox.confirm(
      `Delete folder "${f.name}"? Assets inside will remain in the project but become unfiled.`,
      'Delete folder',
      { confirmButtonText: 'Delete folder', cancelButtonText: 'Cancel', type: 'warning' },
    )
  } catch {
    return
  }
  try {
    await webApi.deleteFolder(f.id)
    folders.value = folders.value.filter((x) => x.id !== f.id)
    if (folderFilter.value === f.id) folderFilter.value = 'all'
    ElMessage.success('Folder deleted')
    await loadAssets()
    refreshCounts()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}
function onFolderCommand(cmd: string, f: Folder) {
  if (cmd === 'rename') openFolderDialog(f)
  if (cmd === 'delete') confirmDeleteFolder(f)
}

// ---------- Tags ----------
function openTagDialog() {
  tagForm.name = ''
  tagForm.color = '#e6a23c'
  tagDialog.value = true
}
async function saveTag() {
  if (savingTag.value || !project.value) return
  const name = tagForm.name.trim()
  if (!name) {
    ElMessage.warning('Please enter a tag name')
    return
  }
  savingTag.value = true
  try {
    const created = await webApi.createTag(project.value.id, { name, color: tagForm.color })
    tags.value.push(created)
    ElMessage.success('Tag created')
    tagDialog.value = false
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingTag.value = false
  }
}
async function confirmDeleteTag(t: Tag) {
  try {
    await ElMessageBox.confirm(`Delete tag "${t.name}"? It will be removed from all assets.`, 'Delete tag', {
      confirmButtonText: 'Delete tag',
      cancelButtonText: 'Cancel',
      type: 'warning',
    })
  } catch {
    return
  }
  try {
    await webApi.deleteTag(t.id)
    tags.value = tags.value.filter((x) => x.id !== t.id)
    ElMessage.success('Tag deleted')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

// ---------- Assets ----------
function pickFile() {
  fileInput.value?.click()
}

async function onFilesPicked(ev: Event) {
  const input = ev.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  if (!files.length) return
  uploading.value = true
  uploadPct.value = 0
  let ok = 0
  const errors: string[] = []
  const folderId = folderFilter.value !== 'all' && folderFilter.value !== 'none' ? folderFilter.value : undefined
  for (const file of files) {
    try {
      await webApi.uploadAsset(file, {
        project_id: projectId.value,
        folder_id: folderId,
        onProgress: (p) => (uploadPct.value = p),
      })
      ok += 1
    } catch (e) {
      errors.push(`${file.name}: ${errorMessage(e)}`)
    }
  }
  uploading.value = false
  uploadPct.value = 0
  if (ok > 0) {
    ElMessage.success(`${ok} file${ok === 1 ? '' : 's'} uploaded`)
    await loadAssets()
    await refreshCounts()
  }
  if (errors.length) {
    ElMessage.error({ message: errors.join(' · '), duration: 6000, showClose: true })
  }
}

function openPreview(a: Asset) {
  previewAsset.value = a
  previewDialog.value = true
}

function downloadAsset(a: Asset | null) {
  if (!a) return
  const link = document.createElement('a')
  link.href = a.content_url
  link.target = '_blank'
  link.rel = 'noopener'
  link.download = a.filename
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
}

function openRename(a: Asset) {
  renameTarget.value = a
  renameInput.value = a.filename
  renameDialog.value = true
}
async function saveRename() {
  if (savingAsset.value || !renameTarget.value) return
  const name = renameInput.value.trim()
  if (!name) {
    ElMessage.warning('File name is required')
    return
  }
  savingAsset.value = true
  try {
    const updated = await webApi.updateAsset(renameTarget.value.id, { filename: name })
    replaceAsset(updated)
    if (previewAsset.value?.id === updated.id) previewAsset.value = updated
    ElMessage.success('Asset renamed')
    renameDialog.value = false
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingAsset.value = false
  }
}

function openMove(a: Asset) {
  moveTarget.value = a
  moveFolderId.value = a.folder_id || '__none__'
  moveDialog.value = true
}
async function saveMove() {
  if (savingAsset.value || !moveTarget.value) return
  savingAsset.value = true
  try {
    const target = moveFolderId.value === '__none__' ? null : moveFolderId.value
    const updated = await webApi.updateAsset(moveTarget.value.id, { folder_id: target })
    // Normalise in case the backend returns folder_id as empty string
    updated.folder_id = updated.folder_id || null
    replaceAsset(updated)
    if (previewAsset.value?.id === updated.id) previewAsset.value = updated
    ElMessage.success('Asset moved')
    moveDialog.value = false
    if (folderFilter.value !== 'all') await loadAssets()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingAsset.value = false
  }
}

function replaceAsset(updated: Asset) {
  const idx = assets.value.findIndex((x) => x.id === updated.id)
  if (idx >= 0) assets.value[idx] = updated
}

async function confirmDeleteAsset(a: Asset) {
  try {
    await ElMessageBox.confirm(
      `Delete "${a.filename}"? It will be removed from your asset library. This cannot be undone.`,
      'Delete asset',
      { confirmButtonText: 'Delete', cancelButtonText: 'Cancel', type: 'warning' },
    )
  } catch {
    return
  }
  busyAssetId.value = a.id
  try {
    await webApi.deleteAsset(a.id)
    assets.value = assets.value.filter((x) => x.id !== a.id)
    assetsTotal.value = Math.max(0, assetsTotal.value - 1)
    ElMessage.success('Asset deleted')
    refreshCounts()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyAssetId.value = ''
  }
}

function openTask(t: Task) {
  router.push(`/app/tasks/${t.id}`)
}

watch(projectId, (id, old) => {
  if (id && id !== old) {
    project.value = null
    assets.value = []
    tasks.value = []
    folderFilter.value = 'all'
    kindFilter.value = ''
    loadProject()
    loadAssets()
    loadTasks()
  }
})

onMounted(() => {
  loadProject()
  loadAssets()
  loadTasks()
})
</script>

<style scoped>
.mx-20 {
  margin-left: 20px;
  margin-right: 20px;
}
.mb-12 {
  margin-bottom: 12px;
}
.mb-20 {
  margin-bottom: 20px;
}
.hidden-input {
  display: none;
}
.summary-strip {
  display: flex;
  align-items: center;
  gap: 26px;
  flex-wrap: wrap;
  padding: 16px 20px;
  border-radius: 18px;
  background: var(--surface-glass);
  border: 1px solid var(--border-1);
  box-shadow: var(--shadow-card);
  margin-bottom: 20px;
}
.sum-item {
  display: flex;
  align-items: center;
  gap: 11px;
}
.sum-item.sum-date {
  margin-left: auto;
  text-align: right;
}
.sum-icon {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  font-size: 17px;
}
.si-coral {
  background: rgba(230, 162, 60, 0.14);
  color: #f2bd6d;
}
.si-violet {
  background: rgba(147, 172, 156, 0.16);
  color: #c4b5fd;
}
.si-amber {
  background: rgba(227, 178, 100, 0.13);
  color: #fcd34d;
}
.si-teal {
  background: rgba(147, 172, 156, 0.13);
  color: #7dd3fc;
}
.sum-value {
  font-size: 19px;
  font-weight: 720;
  font-variant-numeric: tabular-nums;
  line-height: 1.15;
}
.sum-value.small {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-2);
}
.sum-label {
  font-size: 11px;
  font-weight: 650;
  text-transform: uppercase;
  letter-spacing: 0.08em;
  color: var(--text-3);
}

/* Org panel */
.org-panel {
  padding: 18px 20px;
  margin-bottom: 20px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.org-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}
.org-head h3 {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 15px;
  font-weight: 650;
}
.org-head h3 .el-icon {
  color: var(--coral-soft);
}
.org-divider {
  height: 1px;
  background: var(--border-1);
}
.folder-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.fchip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 7px 12px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid var(--border-2);
  color: var(--text-2);
  font-size: 13px;
  font-weight: 550;
  font-family: inherit;
  cursor: pointer;
  transition: all 0.15s ease;
}
.fchip:hover {
  color: #fff;
  border-color: var(--border-strong);
}
.fchip.active {
  color: #fff;
  background: rgba(230, 162, 60, 0.14);
  border-color: rgba(230, 162, 60, 0.5);
}
.folder-chip {
  padding-right: 6px;
}
.fchip-name {
  max-width: 160px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.fchip-count {
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.08);
  color: var(--text-2);
}
.fchip-more {
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  border-radius: 50%;
  border: none;
  background: transparent;
  color: var(--text-3);
  cursor: pointer;
}
.fchip-more:hover {
  background: rgba(255, 255, 255, 0.1);
  color: #fff;
}
.org-hint {
  font-size: 13px;
  color: var(--text-4);
}
.tag-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.tag-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 6px 5px 11px;
  border-radius: 999px;
  border: 1px solid;
  font-size: 12.5px;
  font-weight: 600;
}
.tag-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
}
.tag-x {
  display: grid;
  place-items: center;
  width: 20px;
  height: 20px;
  border-radius: 50%;
  border: none;
  background: transparent;
  color: inherit;
  opacity: 0.7;
  cursor: pointer;
  font-size: 11px;
}
.tag-x:hover {
  opacity: 1;
  background: rgba(255, 255, 255, 0.14);
}

/* Assets */
.assets-panel {
  overflow: hidden;
  margin-bottom: 20px;
}
.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 14px;
  padding: 20px 20px 14px;
  flex-wrap: wrap;
}
.panel-head h3 {
  font-size: 17px;
  font-weight: 680;
}
.panel-head p {
  margin-top: 3px;
  font-size: 13px;
}
.head-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.assets-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(230px, 1fr));
  gap: 16px;
  padding: 4px 20px 22px;
}
.asset-card {
  border-radius: 16px;
  overflow: hidden;
  background: rgba(255, 255, 255, 0.028);
  border: 1px solid var(--border-1);
  display: flex;
  flex-direction: column;
  transition: transform 0.18s ease, border-color 0.18s ease;
  min-width: 0;
}
.asset-card:hover {
  transform: translateY(-2px);
  border-color: var(--border-2);
}
.asset-thumb {
  position: relative;
  display: block;
  width: 100%;
  aspect-ratio: 4 / 3;
  padding: 0;
  border: none;
  background: #07090e;
  cursor: pointer;
  overflow: hidden;
}
.asset-thumb img,
.asset-thumb video {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
  transition: transform 0.35s ease;
}
.asset-thumb:hover img,
.asset-thumb:hover video {
  transform: scale(1.04);
}
.asset-other {
  width: 100%;
  height: 100%;
  display: grid;
  place-items: center;
  color: var(--text-3);
  background: rgba(255, 255, 255, 0.03);
}
.asset-kind {
  position: absolute;
  top: 8px;
  left: 8px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 700;
  text-transform: capitalize;
  background: rgba(8, 10, 16, 0.72);
  border: 1px solid rgba(255, 255, 255, 0.14);
  color: #fff;
  backdrop-filter: blur(6px);
}
.asset-kind.video {
  color: #c4b5fd;
}
.asset-kind.image {
  color: #f2bd6d;
}
.play-badge {
  position: absolute;
  inset: 0;
  margin: auto;
  width: 42px;
  height: 42px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: rgba(8, 10, 16, 0.6);
  border: 1px solid rgba(255, 255, 255, 0.25);
  color: #fff;
}
.asset-body {
  padding: 12px 12px 12px;
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}
.asset-name {
  font-size: 13.5px;
  font-weight: 620;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.asset-meta {
  display: flex;
  gap: 5px;
  font-size: 11.5px;
  color: var(--text-3);
  text-transform: capitalize;
}
.asset-folder {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.asset-actions {
  display: flex;
  gap: 6px;
  margin-top: 8px;
}
.asset-actions .el-button {
  margin-left: 0;
  padding: 7px 9px;
}
.assets-empty {
  padding: 8px 20px 24px;
}
.tasks-panel {
  margin-bottom: 20px;
}
.tasks-empty {
  padding: 0 20px 16px;
}
.head-link {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  margin-top: 4px;
}
.table-scroll {
  overflow-x: auto;
  padding: 0 10px 10px;
}
.t-task {
  display: flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
}
.t-task-icon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  color: #fff;
}
.t-task-icon.is-image {
  background: linear-gradient(135deg, rgba(230, 162, 60, 0.8), rgba(242, 189, 109, 0.7));
}
.t-task-icon.is-video {
  background: linear-gradient(135deg, rgba(147, 172, 156, 0.85), rgba(147, 172, 156, 0.7));
}
.t-task-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.t-task-model {
  font-size: 11.5px;
  color: var(--text-3);
  font-weight: 600;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.t-task-prompt {
  font-size: 13.5px;
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 420px;
}
.t-price {
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}

/* dialogs */
.color-row {
  display: flex;
  align-items: center;
  gap: 14px;
}
.color-swatches {
  display: flex;
  gap: 7px;
  flex-wrap: wrap;
}
.swatch {
  width: 22px;
  height: 22px;
  border-radius: 50%;
  border: 2px solid transparent;
  cursor: pointer;
  padding: 0;
  transition: transform 0.12s ease;
}
.swatch:hover {
  transform: scale(1.12);
}
.swatch.active {
  border-color: #fff;
  box-shadow: 0 0 0 2px rgba(255, 255, 255, 0.25);
}
.dialog-hint {
  margin-bottom: 14px;
  color: var(--text-2);
  font-size: 13.5px;
}
.preview-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.preview-media {
  width: 100%;
  max-height: 62vh;
  object-fit: contain;
  border-radius: 12px;
  background: #05060a;
  border: 1px solid var(--border-1);
}
.preview-other {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  padding: 50px;
  color: var(--text-3);
  background: #05060a;
  border-radius: 12px;
}
.preview-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 24px;
  font-size: 12.5px;
}
.pm-item {
  display: flex;
  gap: 6px;
}
.pm-item span:last-child {
  color: var(--text-1);
  text-transform: capitalize;
}

@media (max-width: 700px) {
  .summary-strip { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px; }
  .sum-item.sum-date {
    grid-column: 1 / -1;
    margin-left: 0;
    text-align: left;
  }
  .assets-grid {
    grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
    padding: 4px 14px 18px;
    gap: 12px;
  }
  .t-task-prompt {
    max-width: 200px;
  }
}
</style>
