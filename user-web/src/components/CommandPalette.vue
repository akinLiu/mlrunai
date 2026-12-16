<template>
  <Teleport to="body">
    <Transition name="palette">
      <div v-if="open" class="cp-backdrop" @mousedown.self="close">
        <div class="cp-panel" role="dialog" aria-modal="true" aria-label="Command palette">
          <div class="cp-input-row">
            <Search :size="17" class="cp-input-icon" />
            <input
              ref="inputEl"
              v-model="query"
              class="cp-input"
              type="text"
              placeholder="Search pages, models, tasks…"
              spellcheck="false"
              autocomplete="off"
              @keydown="onKeydown"
            />
            <kbd class="cp-kbd">ESC</kbd>
          </div>

          <div v-if="groups.length" ref="listEl" class="cp-list" role="listbox">
            <div v-for="g in groups" :key="g.label" class="cp-group">
              <div class="cp-group-label">{{ g.label }}</div>
              <button
                v-for="item in g.items"
                :key="item.id"
                type="button"
                role="option"
                :aria-selected="activeId === item.id"
                class="cp-item"
                :class="{ active: activeId === item.id }"
                @mousemove="activeId = item.id"
                @click="run(item)"
              >
                <span class="cp-item-icon"><component :is="item.icon" :size="16" /></span>
                <span class="cp-item-text">
                  <span class="cp-item-title">{{ item.title }}</span>
                  <span v-if="item.subtitle" class="cp-item-sub">{{ item.subtitle }}</span>
                </span>
                <span v-if="item.hint" class="cp-item-hint">{{ item.hint }}</span>
              </button>
            </div>
          </div>
          <div v-else class="cp-empty">
            No matches for “{{ query }}”.
          </div>

          <div class="cp-foot">
            <span><kbd>↑</kbd><kbd>↓</kbd> navigate</span>
            <span><kbd>↵</kbd> open</span>
            <span><kbd>⌘K</kbd> toggle</span>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch, type Component } from 'vue'
import { useRouter } from 'vue-router'
import { useEventListener } from '@vueuse/core'
import {
  Search,
  LayoutDashboard,
  FolderKanban,
  ListChecks,
  Images,
  Wallet,
  KeyRound,
  BookOpen,
  Settings,
  Sparkles,
  Clapperboard,
  ArrowUpRight,
} from 'lucide-vue-next'
import { webApi } from '@/api'
import { useCatalogStore } from '@/stores/catalog'
import type { Task } from '@/types'
import { shortId, statusMeta } from '@/utils/money'

interface PaletteItem {
  id: string
  title: string
  subtitle?: string
  hint?: string
  icon: Component
  group: string
  action: () => void
}

const open = ref(false)
const query = ref('')
const activeIndex = ref(0)
const inputEl = ref<HTMLInputElement | null>(null)
const listEl = ref<HTMLElement | null>(null)
const recentTasks = ref<Task[]>([])

const router = useRouter()
const catalog = useCatalogStore()

const pages: PaletteItem[] = [
  { id: 'p-dashboard', title: 'Dashboard', icon: LayoutDashboard, group: 'Go to', action: () => router.push('/app') },
  { id: 'p-projects', title: 'Projects', icon: FolderKanban, group: 'Go to', action: () => router.push('/app/projects') },
  { id: 'p-tasks', title: 'Tasks', icon: ListChecks, group: 'Go to', action: () => router.push('/app/tasks') },
  { id: 'p-assets', title: 'Assets', icon: Images, group: 'Go to', action: () => router.push('/app/assets') },
  { id: 'p-wallet', title: 'Wallet', icon: Wallet, group: 'Go to', action: () => router.push('/app/wallet') },
  { id: 'p-developer', title: 'Developer — API keys', icon: KeyRound, group: 'Go to', action: () => router.push('/app/developer') },
  { id: 'p-docs', title: 'API Reference', icon: BookOpen, group: 'Go to', action: () => router.push('/app/docs/api') },
  { id: 'p-settings', title: 'Settings', icon: Settings, group: 'Go to', action: () => router.push('/app/settings') },
]

const modelItems = computed<PaletteItem[]>(() => {
  const out: PaletteItem[] = []
  for (const m of catalog.models) {
    for (const v of m.versions || []) {
      if (!v.available) continue
      out.push({
        id: `m-${v.id}`,
        title: `${m.name} · ${v.label || v.version}`,
        subtitle: m.description || m.vendor,
        hint: 'Open studio',
        icon: m.modality === 'video' ? Clapperboard : Sparkles,
        group: 'Create with',
        action: () => router.push(`/app/create/${m.modality === 'video' ? 'video' : 'image'}?version=${v.id}`),
      })
    }
  }
  return out
})

const taskItems = computed<PaletteItem[]>(() =>
  recentTasks.value.map((t) => ({
    id: `t-${t.id}`,
    title: t.prompt || shortId(t.id),
    subtitle: `${t.model_name || 'Task'} · ${statusMeta(t.status).label} · ${shortId(t.id)}`,
    hint: 'Open task',
    icon: ListChecks,
    group: 'Recent tasks',
    action: () => router.push(`/app/tasks/${t.id}`),
  })),
)

const createItems: PaletteItem[] = [
  {
    id: 'c-image',
    title: 'New image',
    subtitle: 'Open Image Studio',
    hint: 'Create',
    icon: Sparkles,
    group: 'Create',
    action: () => router.push('/app/create/image'),
  },
  {
    id: 'c-video',
    title: 'New video',
    subtitle: 'Open Video Studio',
    hint: 'Create',
    icon: Clapperboard,
    group: 'Create',
    action: () => router.push('/app/create/video'),
  },
]

function score(text: string, q: string): number {
  const t = text.toLowerCase()
  if (!q) return 1
  if (t.startsWith(q)) return 4
  if (t.includes(q)) return 3
  const parts = q.split(/\s+/).filter(Boolean)
  if (parts.length > 1 && parts.every((p) => t.includes(p))) return 2
  // subsequence match
  let i = 0
  for (const ch of t) {
    if (ch === q[i]) i++
    if (i === q.length) return 0.5
  }
  return 0
}

const filtered = computed<PaletteItem[]>(() => {
  const q = query.value.trim().toLowerCase()
  const pool = [...createItems, ...pages, ...modelItems.value, ...taskItems.value]
  const scored = pool
    .map((item) => ({ item, s: score(`${item.title} ${item.subtitle || ''}`, q) }))
    .filter((x) => x.s > 0)
    .sort((a, b) => b.s - a.s)
  return scored.slice(0, 24).map((x) => x.item)
})

const groups = computed(() => {
  const order = ['Create', 'Go to', 'Create with', 'Recent tasks']
  const map = new Map<string, PaletteItem[]>()
  for (const item of filtered.value) {
    if (!map.has(item.group)) map.set(item.group, [])
    map.get(item.group)!.push(item)
  }
  return order
    .filter((g) => map.has(g))
    .map((label) => ({ label, items: map.get(label)! }))
    .filter((g) => g.items.length > 0)
})

const flat = computed(() => groups.value.flatMap((g) => g.items))
const activeId = computed(() => flat.value[activeIndex.value]?.id || '')

watch(query, () => {
  activeIndex.value = 0
})

watch(open, async (v) => {
  if (!v) return
  query.value = ''
  activeIndex.value = 0
  await nextTick()
  inputEl.value?.focus()
  if (!recentTasks.value.length) {
    webApi
      .tasks({ page: 1, page_size: 12 })
      .then((res) => {
        recentTasks.value = res?.items || []
      })
      .catch(() => {})
  }
})

function show() {
  open.value = true
}

function close() {
  open.value = false
}

function run(item: PaletteItem) {
  close()
  item.action()
}

function scrollActiveIntoView() {
  nextTick(() => {
    const el = listEl.value?.querySelector<HTMLElement>('.cp-item.active')
    el?.scrollIntoView({ block: 'nearest' })
  })
}

function move(delta: number) {
  const n = flat.value.length
  if (!n) return
  activeIndex.value = (activeIndex.value + delta + n) % n
  scrollActiveIntoView()
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    move(1)
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    move(-1)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const item = flat.value[activeIndex.value]
    if (item) run(item)
  } else if (e.key === 'Escape') {
    e.preventDefault()
    close()
  } else if (e.key === 'Tab') {
    e.preventDefault()
    move(e.shiftKey ? -1 : 1)
  }
}

useEventListener(window, 'keydown', (e: KeyboardEvent) => {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    open.value = !open.value
  } else if (e.key === 'Escape' && open.value) {
    close()
  }
})

defineExpose({ open: show })
</script>

<style scoped>
.cp-backdrop {
  position: fixed;
  inset: 0;
  z-index: 200;
  background: rgba(8, 7, 6, 0.68);
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding: 12vh 16px 16px;
}
.cp-panel {
  width: 100%;
  max-width: 600px;
  background: var(--bg-2);
  border: 1px solid var(--border-2);
  border-top: 2px solid var(--accent);
  box-shadow: 0 40px 90px -30px rgba(0, 0, 0, 0.9);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
.cp-input-row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 15px 18px;
  border-bottom: 1px solid var(--border-1);
}
.cp-input-icon {
  color: var(--accent);
  flex-shrink: 0;
}
.cp-input {
  flex: 1;
  min-width: 0;
  background: transparent;
  border: none;
  outline: none;
  color: var(--text-1);
  font-family: var(--font-sans);
  font-size: 16px;
  letter-spacing: -0.01em;
}
.cp-input::placeholder {
  color: var(--text-4);
}
.cp-kbd,
.cp-foot kbd {
  font-family: var(--font-mono);
  font-size: 10px;
  letter-spacing: 0.06em;
  color: var(--text-3);
  border: 1px solid var(--border-2);
  padding: 2px 5px;
  border-radius: 3px;
  background: var(--well);
}
.cp-list {
  max-height: 56vh;
  overflow-y: auto;
  padding: 8px;
}
.cp-group + .cp-group {
  margin-top: 6px;
}
.cp-group-label {
  font-family: var(--font-mono);
  font-size: 10px;
  letter-spacing: 0.14em;
  text-transform: uppercase;
  color: var(--text-4);
  padding: 8px 10px 5px;
}
.cp-item {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 9px 10px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: var(--text-2);
  text-align: left;
  cursor: pointer;
  font-family: var(--font-sans);
  font-size: 14px;
}
.cp-item.active {
  background: rgba(243, 239, 228, 0.07);
  color: var(--text-1);
}
.cp-item.active .cp-item-icon {
  color: var(--accent-hi);
}
.cp-item-icon {
  width: 30px;
  height: 30px;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  border: 1px solid var(--border-1);
  border-radius: 3px;
  color: var(--text-3);
  background: var(--well);
}
.cp-item-text {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  line-height: 1.3;
}
.cp-item-title {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 500;
}
.cp-item-sub {
  font-size: 12px;
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.cp-item-hint {
  font-family: var(--font-mono);
  font-size: 10px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--text-4);
  flex-shrink: 0;
}
.cp-empty {
  padding: 36px 20px;
  text-align: center;
  color: var(--text-3);
  font-size: 13.5px;
}
.cp-foot {
  display: flex;
  align-items: center;
  gap: 18px;
  padding: 10px 18px;
  border-top: 1px solid var(--border-1);
  background: var(--well);
  font-family: var(--font-mono);
  font-size: 10.5px;
  color: var(--text-4);
}
.cp-foot span {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.cp-foot kbd {
  font-size: 9.5px;
  padding: 1px 4px;
}

.palette-enter-active,
.palette-leave-active {
  transition: opacity 0.16s ease;
}
.palette-enter-active .cp-panel,
.palette-leave-active .cp-panel {
  transition: transform 0.18s cubic-bezier(0.22, 0.8, 0.24, 1), opacity 0.18s ease;
}
.palette-enter-from,
.palette-leave-to {
  opacity: 0;
}
.palette-enter-from .cp-panel,
.palette-leave-to .cp-panel {
  transform: translateY(-8px) scale(0.985);
  opacity: 0;
}
</style>
