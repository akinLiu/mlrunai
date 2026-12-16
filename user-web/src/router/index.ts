import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { getToken } from '@/api/http'

const APP_NAME = 'MLRun AI'

const routes: RouteRecordRaw[] = [
  {
    path: '/',
    name: 'landing',
    component: () => import('@/views/Landing.vue'),
    meta: { title: 'AI image & video studio', public: true },
  },
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/auth/Login.vue'),
    meta: { title: 'Sign in', public: true, guestOnly: true },
  },
  {
    path: '/register',
    name: 'register',
    component: () => import('@/views/auth/Register.vue'),
    meta: { title: 'Create account', public: true, guestOnly: true },
  },
  {
    path: '/verify-email',
    name: 'verify-email',
    component: () => import('@/views/auth/VerifyEmail.vue'),
    meta: { title: 'Verify email', public: true },
  },
  {
    path: '/forgot-password',
    name: 'forgot-password',
    component: () => import('@/views/auth/ForgotPassword.vue'),
    meta: { title: 'Forgot password', public: true },
  },
  {
    path: '/reset-password',
    name: 'reset-password',
    component: () => import('@/views/auth/ResetPassword.vue'),
    meta: { title: 'Reset password', public: true },
  },
  {
    path: '/app',
    component: () => import('@/layouts/AppLayout.vue'),
    meta: { requiresAuth: true },
    children: [
      {
        path: '',
        name: 'dashboard',
        component: () => import('@/views/app/Dashboard.vue'),
        meta: { title: 'Dashboard' },
      },
      {
        path: 'projects',
        name: 'projects',
        component: () => import('@/views/app/Projects.vue'),
        meta: { title: 'Projects' },
      },
      {
        path: 'projects/:id',
        name: 'project-detail',
        component: () => import('@/views/app/ProjectDetail.vue'),
        meta: { title: 'Project' },
      },
      {
        path: 'create/image',
        name: 'create-image',
        component: () => import('@/views/app/ImageStudio.vue'),
        meta: { title: 'Image Studio' },
      },
      {
        path: 'create/video',
        name: 'create-video',
        component: () => import('@/views/app/VideoStudio.vue'),
        meta: { title: 'Video Studio' },
      },
      {
        path: 'tasks',
        name: 'tasks',
        component: () => import('@/views/app/Tasks.vue'),
        meta: { title: 'Tasks' },
      },
      {
        path: 'tasks/:id',
        name: 'task-detail',
        component: () => import('@/views/app/TaskDetail.vue'),
        meta: { title: 'Task' },
      },
      {
        path: 'assets',
        name: 'assets',
        component: () => import('@/views/app/Assets.vue'),
        meta: { title: 'Assets' },
      },
      {
        path: 'wallet',
        name: 'wallet',
        component: () => import('@/views/app/Wallet.vue'),
        meta: { title: 'Wallet' },
      },
      {
        path: 'developer',
        name: 'developer',
        component: () => import('@/views/app/Developer.vue'),
        meta: { title: 'Developer' },
      },
      {
        path: 'docs/api',
        name: 'api-docs',
        component: () => import('@/views/app/ApiDocs.vue'),
        meta: { title: 'API Reference' },
      },
      {
        path: 'settings',
        name: 'settings',
        component: () => import('@/views/app/Settings.vue'),
        meta: { title: 'Settings' },
      },
    ],
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('@/views/NotFound.vue'),
    meta: { public: true, title: 'Page not found' },
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior(to, from, saved) {
    if (saved) return saved
    if (to.hash) return { el: to.hash, behavior: 'smooth' }
    return { top: 0 }
  },
})

router.beforeEach((to) => {
  const token = getToken()
  const requiresAuth = to.matched.some((r) => r.meta.requiresAuth)
  if (requiresAuth && !token) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }
  if (to.meta.guestOnly && token) {
    return { path: '/app' }
  }
  return true
})

router.afterEach((to) => {
  const title = (to.meta.title as string) || ''
  document.title = title ? `${title} · ${APP_NAME}` : APP_NAME
})

export default router
