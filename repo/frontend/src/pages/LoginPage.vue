<script setup>
import { ref } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useFeedbackStore } from '@/stores/feedback'

const username = ref('')
const password = ref('')
const submitting = ref(false)
const auth = useAuthStore()
const fb = useFeedbackStore()
const router = useRouter()
const route = useRoute()

async function submit() {
  if (submitting.value) return
  submitting.value = true
  try {
    await auth.login(username.value.trim(), password.value)
    fb.success('Signed in')
    const redirect = route.query.redirect
    router.replace(typeof redirect === 'string' ? redirect : '/')
  } catch (_) {
    // error was toasted by the api client
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="login-shell">
    <form class="card login-card" @submit.prevent="submit">
      <h1>PharmaOps</h1>
      <p class="muted small">Intranet sign-in</p>
      <div class="field">
        <label for="u">Username</label>
        <input id="u" v-model="username" class="input" autocomplete="username" autofocus required />
      </div>
      <div class="field">
        <label for="p">Password</label>
        <input id="p" v-model="password" type="password" class="input" autocomplete="current-password" required />
      </div>
      <button class="btn" type="submit" :disabled="submitting">
        {{ submitting ? 'Signing in…' : 'Sign in' }}
      </button>
    </form>
  </div>
</template>

<style scoped>
.login-shell {
  min-height: 100vh; display: flex; align-items: center; justify-content: center;
  background: linear-gradient(135deg, var(--accent-soft), #fff);
}
.login-card { width: 360px; display: flex; flex-direction: column; gap: 0.9rem; }
.login-card h1 { margin: 0; }
</style>
