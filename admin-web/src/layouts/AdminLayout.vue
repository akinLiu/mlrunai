<script setup lang="ts">
import { computed, markRaw, ref, watch, type Component } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import { ElMessageBox } from 'element-plus'
import {
  Avatar,
  Box,
  Coin,
  Expand,
  Notebook,
  Odometer,
  OfficeBuilding,
  Setting,
  Share,
  SwitchButton,
  Tickets,
  User,
} from '@element-plus/icons-vue'
import { useAuthStore } from '@/stores/auth'
import { errorMessage } from '@/api/http'
import { roleLabel, roleType } from '@/utils/format'
import StatusTag from '@/components/StatusTag.vue'

interface NavItem {
  key: string
  label: string
  to: string
  icon: Component
}

interface NavGroup {
  label: string
  items: NavItem[]
}

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

const mobileNavOpen = ref(false)
const profileError = ref('')
const retryingProfile = ref(false)

const groups = computed<NavGroup[]>(() => {
  const accounts: NavItem[] = [{ key: 'users', label: 'Users', to: '/users', icon: markRaw(User) }]
  if (auth.isSuperAdmin) {
    accounts.push({ key: 'admins', label: 'Admins', to: '/admins', icon: markRaw(Avatar) })
  }
  return [
    {
      label: 'Overview',
      items: [{ key: 'dashboard', label: 'Dashboard', to: '/', icon: markRaw(Odometer) }],
    },
    { label: 'Accounts', items: accounts },
    {
      label: 'Catalog',
      items: [
        { key: 'suppliers', label: 'Suppliers', to: '/suppliers', icon: markRaw(OfficeBuilding) },
        { key: 'channels', label: 'Channels', to: '/channels', icon: markRaw(Share) },
        { key: 'models', label: 'Models', to: '/models', icon: markRaw(Box) },
      ],
    },
    {
      label: 'Operations',
      items: [
        { key: 'tasks', label: 'Tasks', to: '/tasks', icon: markRaw(Tickets) },
        { key: 'ledger', label: 'Ledger', to: '/ledger', icon: markRaw(Coin) },
        { key: 'audit-logs', label: 'Audit Logs', to: '/audit-logs', icon: markRaw(Notebook) },
      ],
    },
    {
      label: 'System',
      items: [{ key: 'settings', label: 'Settings', to: '/settings', icon: markRaw(Setting) }],
    },
  ]
})

const pageTitle = computed(() => (typeof route.meta.title === 'string' ? route.meta.title : 'Admin'))

const activeNav = computed(() => (typeof route.meta.nav === 'string' ? route.meta.nav : ''))

const email = computed(() => auth.user?.email ?? 'Administrator')
const roleText = computed(() => (auth.user ? roleLabel(auth.user.role) : '—'))

const initials = computed(() => {
  const source = auth.user?.name?.trim() || auth.user?.email || 'A'
  const parts = source.split(/[\s.@_\-.]+/).filter(Boolean)
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase()
  return source.slice(0, 2).toUpperCase()
})

watch(
  () => route.fullPath,
  () => {
    mobileNavOpen.value = false
  },
)

async function retryProfile(): Promise<void> {
  retryingProfile.value = true
  profileError.value = ''
  try {
    await auth.fetchMe()
  } catch (error) {
    profileError.value = errorMessage(error, 'Could not load your admin profile.')
  } finally {
    retryingProfile.value = false
  }
}

async function handleLogout(): Promise<void> {
  try {
    await ElMessageBox.confirm('Sign out of the admin console?', 'Sign out', {
      confirmButtonText: 'Sign out',
      cancelButtonText: 'Cancel',
      type: 'warning',
    })
  } catch {
    return
  }
  auth.logout()
  void router.replace('/login')
}
</script>

<template>
  <div class="shell">
    <aside class="sidebar" :class="{ 'is-open': mobileNavOpen }">
      <div class="sidebar__brand">
        <div class="brand-mark" aria-hidden="true">M</div>
        <div class="brand-text">
          <div class="brand-name">MLRun AI</div>
          <div class="brand-sub">Admin Console</div>
        </div>
      </div>

      <nav class="sidebar__nav" aria-label="Admin navigation">
        <div v-for="group in groups" :key="group.label" class="nav-group">
          <div class="nav-group__label">{{ group.label }}</div>
          <RouterLink
            v-for="item in group.items"
            :key="item.key"
            :to="item.to"
            class="nav-item"
            :class="{ 'is-active': activeNav === item.key }"
            :aria-current="activeNav === item.key ? 'page' : undefined"
          >
            <el-icon class="nav-item__icon"><component :is="item.icon" /></el-icon>
            <span class="nav-item__label">{{ item.label }}</span>
          </RouterLink>
        </div>
      </nav>

      <div class="sidebar__footer">
        <div class="admin-card">
          <div class="admin-card__avatar" aria-hidden="true">{{ initials }}</div>
          <div class="admin-card__meta">
            <div class="admin-card__email" :title="email">{{ email }}</div>
            <div class="admin-card__name">{{ auth.user?.name || 'Signed in' }}</div>
          </div>
        </div>
        <div class="sidebar__footer-row">
          <StatusTag :label="roleText" :type="roleType(auth.user?.role)" />
          <button type="button" class="logout-btn" @click="handleLogout">
            <el-icon><SwitchButton /></el-icon>
            <span>Logout</span>
          </button>
        </div>
      </div>
    </aside>

    <div v-if="mobileNavOpen" class="sidebar-scrim" @click="mobileNavOpen = false" />

    <div class="main">
      <header class="topbar">
        <button
          type="button"
          class="topbar__menu"
          aria-label="Toggle navigation"
          @click="mobileNavOpen = !mobileNavOpen"
        >
          <el-icon><Expand /></el-icon>
        </button>
        <div class="topbar__crumb">
          <span class="topbar__crumb-root">Admin</span>
          <span class="topbar__crumb-sep">/</span>
          <span class="topbar__crumb-current">{{ pageTitle }}</span>
        </div>
        <div class="topbar__right">
          <span class="topbar__env"><span class="topbar__env-dot" />admin-api</span>
          <span class="topbar__hint">All amounts in USD</span>
        </div>
      </header>

      <main class="content">
        <div v-if="profileError" class="profile-banner">
          <el-icon><WarningFilled /></el-icon>
          <span>{{ profileError }}</span>
          <el-button size="small" :loading="retryingProfile" @click="retryProfile">Retry</el-button>
        </div>
        <RouterView />
      </main>
    </div>
  </div>
</template>
