import { defineStore } from 'pinia'
import { ref } from 'vue'

// Centralised feedback (toast) + confirmation dialog state so that every
// mutating action has a consistent UX and every destructive action is
// second-confirmed.
export const useFeedbackStore = defineStore('feedback', () => {
  const toasts = ref([])
  const pendingConfirm = ref(null)
  let nextId = 1

  function push(type, message, { ttl = 5000 } = {}) {
    const id = nextId++
    toasts.value.push({ id, type, message })
    if (ttl > 0) {
      setTimeout(() => dismiss(id), ttl)
    }
  }
  function dismiss(id) {
    toasts.value = toasts.value.filter((t) => t.id !== id)
  }

  const success = (msg) => push('success', msg)
  const error = (msg) => push('error', msg, { ttl: 8000 })
  const info = (msg) => push('info', msg)
  const warn = (msg) => push('warn', msg)

  // Confirm() resolves with true if the user confirms; false otherwise.
  // The caller awaits it, so the flow reads top-to-bottom.
  function confirm({ title, message, confirmLabel = 'Confirm', cancelLabel = 'Cancel', danger = false }) {
    return new Promise((resolve) => {
      pendingConfirm.value = {
        title, message, confirmLabel, cancelLabel, danger,
        resolve: (val) => { pendingConfirm.value = null; resolve(val) }
      }
    })
  }

  return { toasts, pendingConfirm, dismiss, success, error, info, warn, confirm }
})
