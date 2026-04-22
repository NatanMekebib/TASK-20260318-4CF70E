import { defineStore } from 'pinia'
import { ref, computed } from 'vue'

const STORAGE_KEY = 'pharmaops.session'

export const useAuthStore = defineStore('auth', () => {
  const token = ref(null)
  const user = ref(null)
  const expiresAt = ref(null)

  const isAuthenticated = computed(() => !!token.value && (!expiresAt.value || Date.now() < new Date(expiresAt.value).getTime()))
  const permissions = computed(() => new Set(user.value?.permissions || []))
  const roles = computed(() => new Set(user.value?.roles || []))

  function persist() {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ token: token.value, user: user.value, expiresAt: expiresAt.value }))
  }

  function hydrate() {
    try {
      const raw = localStorage.getItem(STORAGE_KEY)
      if (!raw) return
      const parsed = JSON.parse(raw)
      if (parsed?.expiresAt && new Date(parsed.expiresAt).getTime() <= Date.now()) {
        localStorage.removeItem(STORAGE_KEY)
        return
      }
      token.value = parsed.token
      user.value = parsed.user
      expiresAt.value = parsed.expiresAt
    } catch (_) {
      localStorage.removeItem(STORAGE_KEY)
    }
  }

  async function login(username, password) {
    const { api } = await import('@/api/client')
    const res = await api.post('/auth/login', { username, password })
    token.value = res.token
    user.value = res.user
    expiresAt.value = res.expires_at
    persist()
    return res
  }

  async function logout() {
    if (!token.value) return
    try {
      const { api } = await import('@/api/client')
      await api.post('/auth/logout')
    } finally {
      clear()
    }
  }

  function clear() {
    token.value = null
    user.value = null
    expiresAt.value = null
    localStorage.removeItem(STORAGE_KEY)
  }

  function can(permission) {
    if (!user.value) return false
    return permissions.value.has(permission)
  }

  return { token, user, expiresAt, isAuthenticated, permissions, roles, hydrate, login, logout, clear, can }
})
