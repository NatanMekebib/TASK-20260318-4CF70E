<script setup>
import { useFeedbackStore } from '@/stores/feedback'

const fb = useFeedbackStore()

function confirm(val) {
  if (!fb.pendingConfirm) return
  fb.pendingConfirm.resolve(val)
}
</script>

<template>
  <div class="toast-stack">
    <div v-for="t in fb.toasts" :key="t.id" :class="['toast', t.type]">
      <span>{{ t.message }}</span>
      <button class="close" @click="fb.dismiss(t.id)">×</button>
    </div>
  </div>

  <div v-if="fb.pendingConfirm" class="modal-overlay" @click.self="confirm(false)">
    <div class="modal">
      <h3>{{ fb.pendingConfirm.title || 'Confirm' }}</h3>
      <p class="modal-body">{{ fb.pendingConfirm.message }}</p>
      <div class="modal-actions">
        <button class="btn secondary" @click="confirm(false)">{{ fb.pendingConfirm.cancelLabel }}</button>
        <button
          :class="['btn', fb.pendingConfirm.danger ? 'danger' : '']"
          @click="confirm(true)"
        >{{ fb.pendingConfirm.confirmLabel }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.toast-stack {
  position: fixed;
  right: 1rem;
  bottom: 1rem;
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
  z-index: 999;
}
.toast {
  min-width: 280px;
  padding: 0.65rem 1rem;
  border-radius: 6px;
  background: #1d2433;
  color: white;
  display: flex;
  justify-content: space-between;
  gap: 1rem;
  box-shadow: 0 2px 10px rgba(0, 0, 0, 0.2);
}
.toast.success { background: var(--ok); }
.toast.error { background: var(--danger); }
.toast.warn { background: var(--warn); color: white; }
.toast.info { background: var(--accent); }
.close {
  background: transparent;
  color: inherit;
  border: 0;
  cursor: pointer;
  font-size: 18px;
  line-height: 1;
}

.modal-overlay {
  position: fixed; inset: 0; background: rgba(16, 22, 36, 0.45);
  display: flex; align-items: center; justify-content: center; z-index: 1000;
}
.modal {
  background: white; border-radius: 8px; padding: 1.5rem; min-width: 360px; max-width: 520px;
  box-shadow: 0 20px 60px rgba(0, 0, 0, 0.25);
}
.modal h3 { margin: 0 0 0.75rem 0; }
.modal-body { color: var(--muted); white-space: pre-line; }
.modal-actions { display: flex; justify-content: flex-end; gap: 0.5rem; margin-top: 1rem; }
</style>
