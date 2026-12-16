import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { isApiError } from '@/api/http'
import AdminLayout from '@/layouts/AdminLayout.vue'

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { public: true, title: 'Sign in' },
  },
  {
    path: '/',
    component: AdminLayout,
    children: [
      {
        path: '',
        name: 'dashboard',
        component: () => import('@/views/DashboardView.vue'),
        meta: { title: 'Dashboard', nav: 'dashboard' },
      },
      {
        path: 'users',
        name: 'users',
        component: () => import('@/views/UsersView.vue'),
        meta: { title: 'Users', nav: 'users' },
      },
      {
        path: 'users/:id',
        name: 'user-detail',
        component: () => import('@/views/UserDetailView.vue'),
        meta: { title: 'User Detail', nav: 'users' },
      },
      {
        path: 'suppliers',
        name: 'suppliers',
        component: () => import('@/views/SuppliersView.vue'),
        meta: { title: 'Suppliers', nav: 'suppliers' },
      },
      {
        path: 'channels',
        name: 'channels',
        component: () => import('@/views/ChannelsView.vue'),
        meta: { title: 'Channels', nav: 'channels' },
      },
      {
        path: 'models',
        name: 'models',
        component: () => import('@/views/ModelsView.vue'),
        meta: { title: 'Models', nav: 'models' },
      },
      {
        path: 'tasks',
        name: 'tasks',
        component: () => import('@/views/TasksView.vue'),
        meta: { title: 'Tasks', nav: 'tasks' },
      },
      {
        path: 'tasks/:id',
        name: 'task-detail',
        component: () => import('@/views/TaskDetailView.vue'),
        meta: { title: 'Task Detail', nav: 'tasks' },
      },
      {
        path: 'ledger',
        name: 'ledger',
        component: () => import('@/views/LedgerView.vue'),
        meta: { title: 'Ledger', nav: 'ledger' },
      },
      {
        path: 'audit-logs',
        name: 'audit-logs',
        component: () => import('@/views/AuditLogsView.vue'),
        meta: { title: 'Audit Logs', nav: 'audit-logs' },
      },
      {
        path: 'settings',
        name: 'settings',
        component: () => import('@/views/SettingsView.vue'),
        meta: { title: 'Settings', nav: 'settings' },
      },
      {
        path: 'admins',
        name: 'admins',
        component: () => import('@/views/AdminsView.vue'),
        meta: { title: 'Admins', nav: 'admins' },
      },
    ],
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('@/views/NotFoundView.vue'),
    meta: { public: true, title: 'Not Found' },
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior() {
    return { top: 0 }
  },
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()

  if (to.meta.public) {
    // Signed-in admins visiting /login go straight to the dashboard.
    if (to.name === 'login' && auth.token) {
      try {
        await auth.ensureUser()
        if (auth.isAuthenticated) return { path: '/' }
      } catch (error) {
        // Clear only on an explicit 401; on network errors keep the token so the login page can show the outage.
        if (isApiError(error) && error.status === 401) auth.clear()
      }
    }
    return true
  }

  if (!auth.token) {
    return { path: '/login', query: to.fullPath && to.fullPath !== '/' ? { redirect: to.fullPath } : {} }
  }

  try {
    await auth.ensureUser()
  } catch (error) {
    if (isApiError(error) && error.status === 401) {
      auth.clear()
      return { path: '/login', query: { reason: 'expired' } }
    }
    // Network / 5xx errors: keep the token and let the page show an error banner with retry.
    return true
  }

  return true
})

router.afterEach((to) => {
  const title = typeof to.meta.title === 'string' ? to.meta.title : ''
  document.title = title ? `${title} · MLRun AI Admin` : 'MLRun AI · Admin Console'
})

export default router
