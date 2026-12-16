<template>
  <div class="app-shell" :class="{ 'sidebar-open': mobileOpen }">
    <aside id="app-sidebar" class="sidebar" aria-label="Sidebar">
      <div class="sb-brand">
        <router-link to="/app" class="brand-link" @click="mobileOpen = false">
          <BrandMark :size="26" />
          <span class="brand-text">
            <span class="brand-name">{{ platformName }}</span>
            <span class="brand-tag">Studio</span>
          </span>
        </router-link>
        <button class="sb-close" type="button" aria-label="Close navigation" @click="mobileOpen = false">
          <X :size="18" />
        </button>
      </div>

      <nav class="sb-nav" aria-label="Main navigation">
        <div class="sb-group-label">Workspace</div>
        <router-link
          v-for="item in primaryNav"
          :key="item.to"
          :to="item.to"
          class="sb-item"
          :class="{ active: isActive(item) }"
          @click="mobileOpen = false"
        >
          <component :is="item.icon" :size="17" class="sb-ico" />
          <span>{{ item.label }}</span>
        </router-link>

        <div class="sb-group-label">Create</div>
        <router-link
          v-for="item in createNav"
          :key="item.to"
          :to="item.to"
          class="sb-item sb-create"
          :class="{ active: route.path === item.to }"
          @click="mobileOpen = false"
        >
          <component :is="item.icon" :size="17" class="sb-ico" />
          <span>{{ item.label }}</span>
          <ArrowUpRight :size="14" class="sb-arrow" />
        </router-link>

        <div class="sb-group-label">Account</div>
        <router-link
          v-for="item in accountNav"
          :key="item.to"
          :to="item.to"
          class="sb-item"
          :class="{ active: isActive(item) }"
          @click="mobileOpen = false"
        >
          <component :is="item.icon" :size="17" class="sb-ico" />
          <span>{{ item.label }}</span>
        </router-link>
      </nav>

      <div class="sb-footer">
        <router-link to="/app/wallet" class="sb-wallet-mini" @click="mobileOpen = false">
          <span class="sbw-label">Available balance</span>
          <span class="sbw-value">{{ formatUsd(wallet?.available_micros ?? 0) }}</span>
          <span v-if="(wallet?.frozen_micros ?? 0) > 0" class="sbw-frozen">
            {{ formatUsd(wallet?.frozen_micros) }} on hold
          </span>
          <span class="sbw-link">Wallet <ArrowRight :size="13" /></span>
        </router-link>
      </div>
    </aside>

    <div class="sb-overlay" @click="mobileOpen = false" />

    <div class="main-col">
      <header class="topbar">
        <div class="tb-left">
          <button class="tb-menu" type="button" aria-label="Open navigation" aria-controls="app-sidebar" :aria-expanded="mobileOpen" @click="mobileOpen = true">
            <Menu :size="19" />
          </button>
          <div class="tb-crumb">
            <span class="tb-crumb-root">{{ platformName }}</span>
            <ChevronRight :size="13" class="tb-sep" />
            <span class="tb-crumb-current">{{ currentTitle }}</span>
          </div>
        </div>

        <div class="tb-right">
          <button class="tb-search" type="button" aria-label="Open command palette" @click="palette?.open()">
            <Search :size="15" />
            <span class="tb-search-text">Search or jump to…</span>
            <kbd class="tb-kbd">⌘K</kbd>
          </button>
          <router-link to="/app/create/image" class="tb-quick" title="New image">
            <ImagePlus :size="16" />
            <span>New image</span>
          </router-link>
          <router-link to="/app/create/video" class="tb-quick" title="New video">
            <Film :size="16" />
            <span>New video</span>
          </router-link>
          <router-link to="/app/wallet" class="wallet-chip" title="Available balance">
            <span class="wc-dot" />
            <span class="wc-label">Balance</span>
            <span class="wc-value">{{ formatUsd(wallet?.available_micros ?? 0) }}</span>
          </router-link>

          <el-dropdown trigger="click" @command="onUserCommand">
            <button class="user-btn" type="button" aria-label="Account menu">
              <span class="avatar">{{ auth.initials }}</span>
              <span class="user-meta">
                <span class="user-name">{{ auth.displayName }}</span>
                <span class="user-role">{{ auth.user?.role || 'member' }}</span>
              </span>
              <ChevronDown :size="14" class="user-caret" />
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="settings">
                  <Settings :size="15" style="margin-right: 8px" /> Account settings
                </el-dropdown-item>
                <el-dropdown-item command="wallet">
                  <WalletIcon :size="15" style="margin-right: 8px" /> Wallet
                </el-dropdown-item>
                <el-dropdown-item command="developer">
                  <KeyRound :size="15" style="margin-right: 8px" /> Developer
                </el-dropdown-item>
                <el-dropdown-item command="logout" divided>
                  <LogOut :size="15" style="margin-right: 8px" /> Sign out
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </header>

      <main class="content">
        <router-view v-slot="{ Component }">
          <transition name="page-fade" mode="out-in">
            <component :is="Component" />
          </transition>
        </router-view>
      </main>
    </div>

    <CommandPalette ref="palette" />
  </div>
</template>

<script setup lang="ts">
import { onKeyStroke, useMediaQuery } from '@vueuse/core'
import { computed, onMounted, ref, watch, type Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  LayoutDashboard,
  FolderKanban,
  ListChecks,
  Images,
  Sparkles,
  Clapperboard,
  Wallet as WalletIcon,
  KeyRound,
  BookOpen,
  Settings,
  Menu,
  X,
  Search,
  ChevronRight,
  ChevronDown,
  ImagePlus,
  Film,
  ArrowRight,
  ArrowUpRight,
  LogOut,
} from 'lucide-vue-next'
import BrandMark from '@/components/BrandMark.vue'
import CommandPalette from '@/components/CommandPalette.vue'
import { useAuthStore } from '@/stores/auth'
import { useCatalogStore } from '@/stores/catalog'
import { publicApi } from '@/api'
import { formatUsd } from '@/utils/money'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const catalog = useCatalogStore()

const mobileOpen = ref(false)
const narrow = useMediaQuery('(max-width: 960px)')
watch(narrow, () => { mobileOpen.value = false })
onKeyStroke('Escape', () => { mobileOpen.value = false })
const platformName = ref('MLRun AI')
const palette = ref<InstanceType<typeof CommandPalette> | null>(null)

interface NavItem {
  to: string
  label: string
  icon: Component
  exact?: boolean
}
const primaryNav: NavItem[] = [
  { to: '/app', label: 'Dashboard', icon: LayoutDashboard, exact: true },
  { to: '/app/projects', label: 'Projects', icon: FolderKanban },
  { to: '/app/tasks', label: 'Tasks', icon: ListChecks },
  { to: '/app/assets', label: 'Assets', icon: Images },
]
const createNav: NavItem[] = [
  { to: '/app/create/image', label: 'Image Studio', icon: Sparkles },
  { to: '/app/create/video', label: 'Video Studio', icon: Clapperboard },
]
const accountNav: NavItem[] = [
  { to: '/app/wallet', label: 'Wallet', icon: WalletIcon },
  { to: '/app/developer', label: 'Developer', icon: KeyRound },
  { to: '/app/docs/api', label: 'API Reference', icon: BookOpen },
  { to: '/app/settings', label: 'Settings', icon: Settings },
]

function isActive(item: { to: string; exact?: boolean }) {
  if (item.exact) return route.path === item.to
  return route.path === item.to || route.path.startsWith(item.to + '/')
}

const wallet = computed(() => auth.wallet)

const currentTitle = computed(() => {
  const t = (route.meta.title as string) || ''
  if (route.name === 'project-detail') return 'Project'
  if (route.name === 'task-detail') return 'Task detail'
  return t || 'Dashboard'
})

watch(
  () => route.fullPath,
  () => {
    mobileOpen.value = false
  },
)

async function onUserCommand(cmd: string) {
  if (cmd === 'logout') {
    auth.logout()
    catalog.reset()
    ElMessage.success('Signed out')
    router.push('/login')
    return
  }
  if (cmd === 'settings') router.push('/app/settings')
  if (cmd === 'wallet') router.push('/app/wallet')
  if (cmd === 'developer') router.push('/app/developer')
}

onMounted(async () => {
  publicApi
    .config()
    .then((c) => {
      if (c?.platform_name) platformName.value = c.platform_name
    })
    .catch(() => {})

  if (auth.token && !auth.loaded) {
    try {
      await auth.fetchMe()
    } catch {
      /* 401 handled globally */
    }
  }
  if (!catalog.loaded) {
    catalog.load().catch(() => {})
  }
})
</script>

<style scoped>
.app-shell {
  display: flex;
  min-height: 100vh;
  background: var(--bg-1);
}

/* ---------- Sidebar ---------- */
.sidebar {
  width: var(--sidebar-w);
  flex: 0 0 var(--sidebar-w);
  position: sticky;
  top: 0;
  height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--bg-0);
  border-right: 1px solid var(--border-1);
  z-index: 40;
  padding: 0 12px 14px;
}
.sb-brand {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: var(--topbar-h);
  padding: 0 8px;
  border-bottom: 1px solid var(--border-1);
  margin-bottom: 4px;
}
.brand-link {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--text-1);
  min-width: 0;
}
.brand-text {
  display: flex;
  flex-direction: column;
  line-height: 1.1;
  min-width: 0;
}
.brand-name {
  font-family: var(--font-display);
  font-weight: 400;
  font-size: 20px;
  letter-spacing: -0.01em;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.brand-tag {
  font-family: var(--font-mono);
  font-size: 9px;
  letter-spacing: 0.2em;
  text-transform: uppercase;
  color: var(--text-3);
  margin-top: 2px;
}
.sb-close {
  display: none;
  background: transparent;
  border: none;
  color: var(--text-2);
  cursor: pointer;
  padding: 6px;
  border-radius: 4px;
}
.sb-nav {
  flex: 1;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 1px;
  padding: 4px 0 12px;
}
.sb-group-label {
  font-family: var(--font-mono);
  font-size: 9.5px;
  font-weight: 500;
  letter-spacing: 0.18em;
  text-transform: uppercase;
  color: var(--text-4);
  padding: 18px 10px 7px;
}
.sb-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 4px;
  color: var(--text-2);
  font-size: 13.5px;
  font-weight: 500;
  position: relative;
  transition: background 0.14s ease, color 0.14s ease;
}
.sb-item .sb-ico {
  color: var(--text-3);
  transition: color 0.14s ease;
}
.sb-item:hover {
  background: rgba(243, 239, 228, 0.045);
  color: var(--text-1);
}
.sb-item:hover .sb-ico {
  color: var(--text-2);
}
.sb-item.active {
  background: rgba(243, 239, 228, 0.07);
  color: var(--text-1);
}
.sb-item.active .sb-ico {
  color: var(--accent);
}
.sb-item.active::before {
  content: '';
  position: absolute;
  left: -12px;
  top: 6px;
  bottom: 6px;
  width: 2px;
  background: var(--accent);
}
.sb-arrow {
  margin-left: auto;
  color: var(--text-4);
  opacity: 0;
  transition: opacity 0.14s ease, transform 0.14s ease;
}
.sb-item:hover .sb-arrow,
.sb-item.active .sb-arrow {
  opacity: 1;
}
.sb-footer {
  padding-top: 12px;
  border-top: 1px solid var(--border-1);
}
.sb-wallet-mini {
  display: flex;
  flex-direction: column;
  padding: 12px;
  border: 1px solid var(--border-1);
  border-radius: 4px;
  background: var(--bg-2);
  transition: border-color 0.14s ease;
}
.sb-wallet-mini:hover {
  border-color: var(--border-strong);
}
.sbw-label {
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: var(--text-3);
}
.sbw-value {
  font-family: var(--font-mono);
  font-size: 20px;
  font-weight: 500;
  letter-spacing: -0.02em;
  margin-top: 6px;
  color: var(--text-1);
  font-variant-numeric: tabular-nums;
}
.sbw-frozen {
  font-size: 11.5px;
  color: var(--accent-hi);
  margin-top: 2px;
}
.sbw-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-top: 10px;
  font-size: 12px;
  font-weight: 500;
  color: var(--text-2);
}
.sb-wallet-mini:hover .sbw-link {
  color: var(--accent-hi);
}
.sb-overlay {
  display: none;
  position: fixed;
  inset: 0;
  background: rgba(5, 4, 3, 0.68);
  z-index: 35;
}

/* ---------- Main column ---------- */
.main-col {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}
.topbar {
  height: var(--topbar-h);
  position: sticky;
  top: 0;
  z-index: 30;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 0 24px;
  background: rgba(17, 16, 14, 0.86);
  border-bottom: 1px solid var(--border-1);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
}
.tb-left {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.tb-menu {
  display: none;
  background: transparent;
  border: 1px solid var(--border-2);
  color: var(--text-1);
  width: 34px;
  height: 34px;
  border-radius: 4px;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}
.tb-crumb {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 13px;
  min-width: 0;
}
.tb-crumb-root {
  color: var(--text-4);
  font-family: var(--font-mono);
  font-size: 11px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}
.tb-sep {
  color: var(--text-4);
  flex-shrink: 0;
}
.tb-crumb-current {
  color: var(--text-1);
  font-weight: 550;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.tb-right {
  display: flex;
  align-items: center;
  gap: 8px;
}
.tb-search {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 34px;
  padding: 0 8px 0 11px;
  min-width: 210px;
  border-radius: 4px;
  border: 1px solid var(--border-2);
  background: var(--well);
  color: var(--text-3);
  font-family: var(--font-sans);
  font-size: 13px;
  cursor: pointer;
  transition: border-color 0.14s ease, color 0.14s ease;
}
.tb-search:hover {
  border-color: var(--border-strong);
  color: var(--text-2);
}
.tb-search-text {
  flex: 1;
  text-align: left;
  white-space: nowrap;
}
.tb-kbd {
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--text-3);
  border: 1px solid var(--border-2);
  padding: 1px 5px;
  border-radius: 3px;
  background: var(--bg-2);
}
.tb-quick {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 34px;
  padding: 0 11px;
  border-radius: 4px;
  font-size: 13px;
  font-weight: 500;
  color: var(--text-2);
  border: 1px solid transparent;
  transition: color 0.14s ease, background 0.14s ease, border-color 0.14s ease;
}
.tb-quick:hover {
  color: var(--text-1);
  background: rgba(243, 239, 228, 0.05);
  border-color: var(--border-1);
}
.wallet-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 34px;
  padding: 0 11px;
  border-radius: 4px;
  border: 1px solid var(--border-1);
  color: var(--text-1);
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
  transition: border-color 0.14s ease;
}
.wallet-chip:hover {
  border-color: var(--border-strong);
  color: var(--text-1);
}
.wc-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--success);
}
.wc-label {
  color: var(--text-3);
  font-family: var(--font-mono);
  font-size: 9.5px;
  letter-spacing: 0.12em;
  text-transform: uppercase;
}
.wc-value {
  font-family: var(--font-mono);
  font-size: 12.5px;
  font-variant-numeric: tabular-nums;
}
.user-btn {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 34px;
  background: transparent;
  border: 1px solid var(--border-1);
  border-radius: 4px;
  padding: 0 8px 0 4px;
  cursor: pointer;
  color: var(--text-1);
  transition: border-color 0.14s ease, background 0.14s ease;
}
.user-btn:hover {
  border-color: var(--border-strong);
  background: rgba(243, 239, 228, 0.04);
}
.avatar {
  width: 25px;
  height: 25px;
  border-radius: 2px;
  display: grid;
  place-items: center;
  font-family: var(--font-mono);
  font-size: 10.5px;
  font-weight: 600;
  color: var(--accent-ink);
  background: var(--accent);
}
.user-meta {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  line-height: 1.15;
  max-width: 120px;
}
.user-name {
  font-size: 12.5px;
  font-weight: 550;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 120px;
}
.user-role {
  font-family: var(--font-mono);
  font-size: 9px;
  color: var(--text-3);
  text-transform: uppercase;
  letter-spacing: 0.08em;
}
.user-caret {
  color: var(--text-3);
}
.content {
  flex: 1;
  min-width: 0;
}

.page-fade-enter-active,
.page-fade-leave-active {
  transition: opacity 0.16s ease, transform 0.16s ease;
}
.page-fade-enter-from {
  opacity: 0;
  transform: translateY(5px);
}
.page-fade-leave-to {
  opacity: 0;
}

/* ---------- Responsive ---------- */
@media (max-width: 1240px) {
  .tb-search {
    min-width: 0;
    width: 34px;
    padding: 0;
    justify-content: center;
  }
  .tb-search-text,
  .tb-kbd {
    display: none;
  }
  .tb-quick span {
    display: none;
  }
}
@media (max-width: 1100px) {
  .wc-label {
    display: none;
  }
  .user-meta {
    display: none;
  }
}
@media (max-width: 960px) {
  .sidebar {
    position: fixed;
    left: 0;
    top: 0;
    visibility: hidden;
    transform: translateX(-104%);
    transition: transform 0.24s cubic-bezier(0.22, 0.8, 0.24, 1);
    width: 264px;
    flex-basis: 264px;
    z-index: 50;
  }
  .sidebar-open .sidebar {
    visibility: visible;
    transform: translateX(0);
    box-shadow: var(--shadow-pop);
  }
  .sidebar-open .sb-overlay {
    display: block;
  }
  .sb-close {
    display: inline-flex;
  }
  .tb-menu {
    display: inline-flex;
  }
  .topbar {
    padding: 0 14px;
  }
}
@media (max-width: 640px) {
  .tb-crumb-root,
  .tb-sep {
    display: none;
  }
  .tb-quick {
    display: none;
  }
  .wallet-chip {
    display: none;
  }
}
</style>
