import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { authApi, webApi } from '@/api'
import { getToken, setToken } from '@/api/http'
import type { User, Wallet, StudioPrefill } from '@/types'

export const useAuthStore = defineStore('auth', () => {
  const token = ref<string>(getToken())
  const user = ref<User | null>(null)
  const wallet = ref<Wallet | null>(null)
  const studioDrafts = ref<Partial<Record<'image' | 'video', StudioPrefill & { reference?: string }>>>({})
  const loaded = ref(false)
  const loadingMe = ref(false)

  const isAuthenticated = computed(() => !!token.value)
  const displayName = computed(() => user.value?.name || user.value?.email || 'Account')
  const initials = computed(() => {
    const n = (user.value?.name || user.value?.email || '?').trim()
    const parts = n.split(/\s+/).filter(Boolean)
    if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase()
    return n.slice(0, 2).toUpperCase()
  })

  function applyToken(t: string) {
    token.value = t
    setToken(t)
  }

  function setWallet(w: Wallet | null) {
    wallet.value = w
  }

  async function login(email: string, password: string) {
    const res = await authApi.login({ email, password })
    applyToken(res.token)
    user.value = res.user
    loaded.value = true
    // Fetch wallet in the background; failures are non-fatal here.
    try {
      const me = await webApi.me()
      user.value = me.user
      wallet.value = me.wallet
    } catch {
      /* ignore */
    }
    return res
  }

  async function fetchMe() {
    if (!token.value) return null
    loadingMe.value = true
    try {
      const res = await webApi.me()
      user.value = res.user
      wallet.value = res.wallet
      loaded.value = true
      return res
    } finally {
      loadingMe.value = false
    }
  }

  async function refreshWallet() {
    if (!token.value) return
    try {
      wallet.value = await webApi.wallet()
    } catch {
      /* ignore */
    }
  }

  function setUser(u: User) {
    user.value = u
  }

  function clear() {
    studioDrafts.value = {}
    token.value = ''
    user.value = null
    wallet.value = null
    loaded.value = false
    setToken('')
  }

  function logout() {
    clear()
  }

  return {
    token,
    studioDrafts,
    user,
    wallet,
    loaded,
    loadingMe,
    isAuthenticated,
    displayName,
    initials,
    login,
    logout,
    clear,
    fetchMe,
    refreshWallet,
    setWallet,
    setUser,
  }
})
