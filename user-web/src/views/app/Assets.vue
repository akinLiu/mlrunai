<template>
  <div class="page">
    <PageHeader title="Assets" subtitle="Browse uploads and results across projects.">
      <template #actions>
        <el-button :icon="Refresh" :loading="loading" @click="load">Refresh</el-button>
        <router-link to="/app/create/video"><el-button>New video</el-button></router-link>
        <router-link to="/app/create/image"><el-button type="primary" :icon="MagicStick">New image</el-button></router-link>
      </template>
    </PageHeader>

    <!-- Filters -->
    <div class="toolbar panel">
      <div class="tb-search">
        <el-input v-model="q" placeholder="Search assets by filename…" clearable :prefix-icon="Search" />
      </div>
      <el-select v-model="kind" class="tb-select" placeholder="All types" @change="applyFilters">
        <el-option label="All types" value="" />
        <el-option label="Images" value="image" />
        <el-option label="Videos" value="video" />
      </el-select>
      <el-select v-model="source" class="tb-select" placeholder="All sources" @change="applyFilters">
        <el-option label="All sources" value="" />
        <el-option label="Generated" value="generated" />
        <el-option label="Uploaded" value="upload" />
      </el-select>
      <el-select v-model="projectId" class="tb-project" placeholder="All projects" filterable @change="applyFilters">
        <el-option label="All projects" value="" />
        <el-option v-for="p in projects" :key="p.id" :label="p.name" :value="p.id" />
      </el-select>
      <el-button v-if="hasFilters" text type="primary" @click="clearFilters">Clear</el-button>
    </div>

    <el-alert v-if="error" type="error" show-icon :closable="false" class="mt-16">
      <template #title>
        {{ error }}
        <el-button size="small" text type="primary" class="retry-btn" @click="load">Retry</el-button>
      </template>
    </el-alert>

    <!-- Loading -->
    <div v-if="loading && !assets.length" class="assets-grid mt-20">
      <div v-for="i in 8" :key="i" class="asset-card">
        <div class="skeleton" style="aspect-ratio: 4/3; width: 100%; border-radius: 0" />
        <div class="asset-body">
          <div class="skeleton" style="height: 13px; width: 72%" />
          <div class="skeleton" style="height: 11px; width: 45%; margin-top: 8px" />
          <div class="skeleton" style="height: 30px; width: 100%; margin-top: 12px" />
        </div>
      </div>
    </div>

    <!-- Empty -->
    <div v-else-if="!assets.length" class="mt-20">
      <EmptyState
        icon="Collection"
        :title="hasFilters ? 'No assets match these filters' : 'Your asset library is empty'"
        :description="
          hasFilters
            ? 'Try a different search term, type, source or project.'
            : 'Generated images and videos, plus anything you upload, are collected here automatically.'
        "
      >
        <el-button v-if="hasFilters" @click="clearFilters">Clear filters</el-button>
        <router-link to="/app/create/image"><el-button type="primary">Create an image</el-button></router-link>
        <router-link to="/app/projects"><el-button>Upload in a project</el-button></router-link>
      </EmptyState>
    </div>

    <!-- Grid -->
    <div v-else class="assets-grid mt-20">
      <article v-for="a in assets" :key="a.id" class="asset-card fade-up">
        <button type="button" class="asset-thumb" :title="`Preview ${a.filename}`" @click="openPreview(a)">
          <img v-if="a.kind === 'image'" :src="a.content_url" :alt="a.filename" loading="lazy" />
          <video v-else-if="a.kind === 'video'" :src="a.content_url" muted preload="metadata" />
          <span v-else class="asset-other"><el-icon :size="30"><Document /></el-icon></span>
          <span class="asset-kind" :class="a.kind">
            <el-icon><component :is="a.kind === 'video' ? 'VideoCamera' : a.kind === 'image' ? 'Picture' : 'Document'" /></el-icon>
            {{ a.kind }}
          </span>
          <span class="asset-source" :class="a.source">{{ a.source === 'generated' ? 'Generated' : 'Uploaded' }}</span>
          <span v-if="a.kind === 'video'" class="play-badge"><el-icon :size="20"><VideoPlay /></el-icon></span>
        </button>
        <div class="asset-body">
          <div class="asset-name" :title="a.filename">{{ a.filename }}</div>
          <div class="asset-meta">
            <span>{{ formatBytes(a.size_bytes) }}</span>
            <span>·</span>
            <span>{{ formatDate(a.created_at) }}</span>
          </div>
          <div class="asset-project">
            <el-icon><Folder /></el-icon>
            <router-link v-if="a.project_id" :to="`/app/projects/${a.project_id}`">{{ projectName(a.project_id) }}</router-link>
            <span v-else>No project</span>
          </div>
          <div class="asset-actions">
            <el-button size="small" type="primary" :icon="View" class="flex-1" @click="openPreview(a)">Preview</el-button>
            <el-tooltip content="Download" placement="top">
              <el-button size="small" :icon="Download" @click="downloadAsset(a)" />
            </el-tooltip>
            <el-tooltip content="Delete" placement="top">
              <el-button size="small" :icon="Delete" :loading="busyId === a.id" @click="confirmDelete(a)" />
            </el-tooltip>
          </div>
        </div>
      </article>
    </div>

    <!-- Pagination -->
    <div v-if="total > pageSize" class="pager">
      <span class="muted pager-info">Showing {{ pageStart }}–{{ pageEnd }} of {{ total }} asset{{ total === 1 ? '' : 's' }}</span>
      <el-pagination
        v-model:current-page="page"
        :page-size="pageSize"
        :total="total"
        background
        layout="prev, pager, next"
        @current-change="load"
      />
    </div>

    <!-- Preview dialog -->
    <el-dialog v-model="previewOpen" :title="previewAsset?.filename || 'Preview'" width="860px" destroy-on-close>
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
          <div class="pm-item"><span class="muted">Project</span><span>{{ previewAsset.project_id ? projectName(previewAsset.project_id) : 'No project' }}</span></div>
          <div class="pm-item"><span class="muted">Created</span><span>{{ formatDate(previewAsset.created_at) }}</span></div>
        </div>
      </div>
      <template #footer>
        <el-button @click="previewOpen = false">Close</el-button>
        <el-button v-if="previewAsset?.project_id" @click="openProject(previewAsset.project_id)">Open project</el-button>
        <el-button type="primary" :icon="Download" @click="downloadAsset(previewAsset)">Download</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh, Search, MagicStick, View, Download, Delete } from '@element-plus/icons-vue'
import ReferenceLinks from '@/components/ReferenceLinks.vue'
import PageHeader from '@/components/PageHeader.vue'
import EmptyState from '@/components/EmptyState.vue'
import { webApi } from '@/api'
import { errorMessage } from '@/api/http'
import type { Asset, Project } from '@/types'
import { formatBytes, formatDate } from '@/utils/money'

const route = useRoute()
const router = useRouter()

const assets = ref<Asset[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 12
const q = ref('')
const kind = ref('')
const source = ref('')
const projectId = ref('')
const loading = ref(false)
const error = ref('')
const busyId = ref('')
const projects = ref<Project[]>([])
const previewOpen = ref(false)
const previewAsset = ref<Asset | null>(null)

let searchTimer: ReturnType<typeof setTimeout> | null = null

const hasFilters = computed(() => q.value.trim() !== '' || kind.value !== '' || source.value !== '' || projectId.value !== '')
const pageStart = computed(() => (total.value === 0 ? 0 : (page.value - 1) * pageSize + 1))
const pageEnd = computed(() => Math.min(total.value, page.value * pageSize))

function projectName(id: string) {
  return projects.value.find((p) => p.id === id)?.name || 'Project'
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await webApi.assets({
      page: page.value,
      page_size: pageSize,
      q: q.value.trim() || undefined,
      kind: kind.value || undefined,
      source: source.value || undefined,
      project_id: projectId.value || undefined,
    })
    assets.value = res?.items || []
    total.value = res?.total ?? assets.value.length
    if (assets.value.length === 0 && page.value > 1 && total.value > 0) {
      page.value = Math.max(1, Math.ceil(total.value / pageSize))
      await load()
    }
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function loadProjects() {
  try {
    const res = await webApi.projects({ page: 1, page_size: 100 })
    projects.value = res?.items || []
  } catch {
    /* filter still works without project names */
  }
}

function applyFilters() {
  page.value = 1
  load()
}

function clearFilters() {
  q.value = ''
  kind.value = ''
  source.value = ''
  projectId.value = ''
  applyFilters()
}

watch(q, () => {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    applyFilters()
  }, 350)
})

function openPreview(a: Asset) {
  previewAsset.value = a
  previewOpen.value = true
}

function openProject(id: string) {
  previewOpen.value = false
  router.push(`/app/projects/${id}`)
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

async function confirmDelete(a: Asset) {
  try {
    await ElMessageBox.confirm(
      `Delete "${a.filename}"? It will be removed from your library. This cannot be undone.`,
      'Delete asset',
      { confirmButtonText: 'Delete', cancelButtonText: 'Cancel', type: 'warning' },
    )
  } catch {
    return
  }
  busyId.value = a.id
  try {
    await webApi.deleteAsset(a.id)
    ElMessage.success('Asset deleted')
    if (assets.value.length === 1 && page.value > 1) page.value -= 1
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyId.value = ''
  }
}

onMounted(() => {
  if (typeof route.query.project_id === 'string') projectId.value = route.query.project_id
  loadProjects()
  load()
})

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
})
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
.tb-select {
  width: 160px;
}
.tb-project {
  width: 200px;
}
.assets-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(250px, 1fr));
  gap: 18px;
}
.asset-card {
  border-radius: 18px;
  overflow: hidden;
  background: var(--surface-glass);
  border: 1px solid var(--border-1);
  box-shadow: var(--shadow-card);
  display: flex;
  flex-direction: column;
  transition: transform 0.18s ease, border-color 0.18s ease;
  min-width: 0;
}
.asset-card:hover {
  transform: translateY(-3px);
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
  top: 9px;
  left: 9px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 9px;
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
.asset-source {
  position: absolute;
  top: 9px;
  right: 9px;
  padding: 3px 9px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 700;
  background: rgba(8, 10, 16, 0.72);
  border: 1px solid rgba(255, 255, 255, 0.14);
  backdrop-filter: blur(6px);
}
.asset-source.generated {
  color: #c4b5fd;
}
.asset-source.upload {
  color: #7dd3fc;
}
.play-badge {
  position: absolute;
  inset: 0;
  margin: auto;
  width: 44px;
  height: 44px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: rgba(8, 10, 16, 0.6);
  border: 1px solid rgba(255, 255, 255, 0.25);
  color: #fff;
}
.asset-body {
  padding: 13px 14px 14px;
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
  flex: 1;
}
.asset-name {
  font-size: 14px;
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
}
.asset-project {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.asset-project a {
  color: var(--text-2);
}
.asset-project a:hover {
  color: var(--coral-soft);
}
.asset-actions {
  display: flex;
  gap: 6px;
  margin-top: 10px;
}
.asset-actions .el-button {
  margin-left: 0;
}
.flex-1 {
  flex: 1;
}
.pager {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 22px;
  gap: 12px;
  flex-wrap: wrap;
}
.pager-info {
  font-size: 13px;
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
  .toolbar { display: grid; grid-template-columns: repeat(2, minmax(0,1fr)); gap: 8px; padding: 10px; }
  .tb-search, .tb-project, .tb-select.small, .filter-chip { grid-column: 1 / -1; min-width: 0; }
  .tb-select,
  .tb-project {
    width: 100%;
  }
  .assets-grid {
    grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
    gap: 12px;
  }
}
</style>
