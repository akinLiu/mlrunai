import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import * as adminApi from '@/api/admin'
import { TOKEN_KEY, isApiError } from '@/api/http'
import type { User } from '@/types'

function readToken(): string | null {
  try {
    return localStorage.getItem(TOKEN_KEY)
  } catch {
    return null
  }
}

function writeToken(token: string | null): void {
  try {
    if (token) localStorage.setItem(TOKEN_KEY, token)
    else localStorage.removeItem(TOKEN_KEY)
  } catch {
    // ignore storage failures
  }
}

export const useAuthStore = defineStore('auth', () => {
  const token = ref<string | null>(readToken())
  const user = ref<User | null>(null)
  const booted = ref(false)
  const loadingMe = ref(false)

  const isAuthenticated = computed(() => !!token.value)
  const isSuperAdmin = computed(() => user.value?.role === 'super_admin')
  const isAdmin = computed(() => user.value?.role === 'admin' || user.value?.role === 'super_admin')

  async function login(email: string, password: string): Promise<User> {
    const result = await adminApi.login(email, password)
    token.value = result.token
    writeToken(result.token)
    user.value = result.user ?? null
    booted.value = true
    if (!user.value) {
      await fetchMe()
    }
    return user.value as User
  }

  /** Fetch GET /api/admin/me and store the admin user. Clears the session on 401. */
  async function fetchMe(): Promise<User | null> {
    if (!token.value) return null
    loadingMe.value = true
    try {
      const me = await adminApi.getMe()
      user.value = me
      booted.value = true
      return me
    } catch (error) {
      if (isApiError(error) && error.status === 401) {
        clear()
      }
      throw error
    } finally {
      loadingMe.value = false
      booted.value = true
    }
  }

  /** Ensure `/me` has been fetched at least once for the current token. */
  async function ensureUser(): Promise<User | null> {
    if (!token.value) return null
    if (user.value) return user.value
    return fetchMe()
  }

  function setUser(next: User): void {
    user.value = next
  }

  function clear(): void {
    token.value = null
    user.value = null
    writeToken(null)
  }

  function logout(): void {
    clear()
    booted.value = true
  }

  return {
    token,
    user,
    booted,
    loadingMe,
    isAuthenticated,
    isSuperAdmin,
    isAdmin,
    login,
    fetchMe,
    ensureUser,
    setUser,
    clear,
    logout,
  }
})
