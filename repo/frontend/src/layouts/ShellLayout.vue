<script setup>
import { computed } from 'vue'
import { RouterLink, RouterView, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useFeedbackStore } from '@/stores/feedback'

const auth = useAuthStore()
const fb = useFeedbackStore()
const router = useRouter()

const navGroups = computed(() => [
  {
    label: 'Recruitment',
    items: [
      { to: '/candidates', label: 'Candidates', perm: 'candidates.read' },
      { to: '/positions',  label: 'Positions',  perm: 'positions.read' }
    ]
  },
  {
    label: 'Compliance',
    items: [
      { to: '/parties',         label: 'Parties',         perm: 'parties.read' },
      { to: '/qualifications',  label: 'Qualifications',  perm: 'qualifications.read' },
      { to: '/purchases',       label: 'Purchases',       perm: 'purchases.read' }
    ]
  },
  {
    label: 'Operations',
    items: [
      { to: '/cases', label: 'Cases', perm: 'cases.read' }
    ]
  },
  {
    label: 'Admin',
    items: [
      { to: '/audit', label: 'Audit log', perm: 'audit.read' },
      { to: '/admin', label: 'Users & scopes', perm: 'users.read' }
    ]
  }
].map(group => ({
  ...group,
  items: group.items.filter(item => auth.can(item.perm))
})).filter(group => group.items.length > 0))

async function logout() {
  const ok = await fb.confirm({
    title: 'Log out?',
    message: 'Your session token will be invalidated. You will need to sign in again to continue.',
    confirmLabel: 'Log out'
  })
  if (!ok) return
  await auth.logout()
  router.push({ name: 'login' })
}
</script>

<template>
  <div class="shell">
    <aside class="sidebar">
      <div class="brand">
        <strong>PharmaOps</strong>
        <div class="small muted">Intranet deployment</div>
      </div>
      <nav>
        <div v-for="g in navGroups" :key="g.label" class="nav-group">
          <div class="nav-group-label">{{ g.label }}</div>
          <RouterLink v-for="item in g.items" :key="item.to" :to="item.to" class="nav-link">
            {{ item.label }}
          </RouterLink>
        </div>
      </nav>
      <div class="user">
        <div class="small muted">Signed in as</div>
        <div>{{ auth.user?.display_name || auth.user?.username }}</div>
        <div class="small muted">{{ auth.user?.roles?.join(', ') }}</div>
        <button class="btn ghost" @click="logout">Log out</button>
      </div>
    </aside>
    <main class="content">
      <RouterView />
    </main>
  </div>
</template>

<style scoped>
.shell { display: grid; grid-template-columns: 240px 1fr; min-height: 100vh; }
.sidebar {
  background: #fff;
  border-right: 1px solid var(--border);
  padding: 1rem 0.75rem;
  display: flex;
  flex-direction: column;
  gap: 1rem;
}
.brand { padding: 0.25rem 0.5rem 0.75rem; border-bottom: 1px solid var(--border); }
.nav-group { display: flex; flex-direction: column; margin-bottom: 1rem; }
.nav-group-label {
  font-size: 11px; text-transform: uppercase; letter-spacing: 0.06em;
  color: var(--muted); padding: 0 0.5rem 0.25rem;
}
.nav-link {
  padding: 0.4rem 0.5rem; border-radius: 6px; color: var(--fg);
}
.nav-link.router-link-active { background: var(--accent-soft); color: var(--accent); font-weight: 500; }
.nav-link:hover { background: #f2f5fa; text-decoration: none; }
.user { margin-top: auto; padding: 0.75rem 0.5rem; border-top: 1px solid var(--border); }
.content { padding: 1.5rem 2rem; overflow: auto; }
</style>
