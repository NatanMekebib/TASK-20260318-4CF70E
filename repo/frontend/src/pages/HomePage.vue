<script setup>
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const tiles = [
  { perm: 'candidates.read', to: '/candidates', title: 'Candidates', body: 'Browse, import, and merge candidate records.' },
  { perm: 'positions.read', to: '/positions', title: 'Positions', body: 'Manage openings and compute match scores.' },
  { perm: 'qualifications.read', to: '/qualifications', title: 'Qualifications', body: 'Track expiry and renewals for client & supplier qualifications.' },
  { perm: 'parties.read', to: '/parties', title: 'Parties', body: 'Client and supplier profiles with encrypted contact details.' },
  { perm: 'purchases.read', to: '/purchases', title: 'Purchases', body: 'Record controlled/prescription purchases with built-in restrictions.' },
  { perm: 'cases.read', to: '/cases', title: 'Cases', body: 'Submit, assign and resolve cases against the numbered ledger.' },
  { perm: 'audit.read', to: '/audit', title: 'Audit log', body: 'Search, filter, and export append-only audit entries.' },
  { perm: 'users.read', to: '/admin', title: 'Users & scopes', body: 'Assign roles and institution scopes.' }
].filter(t => auth.can(t.perm))
</script>

<template>
  <div class="home">
    <header class="home-hero card">
      <h1>Welcome, {{ auth.user?.display_name || auth.user?.username }}</h1>
      <p class="muted">
        Your effective data scope covers
        <strong>{{ auth.user?.scope_institution_ids?.length || 0 }}</strong>
        institution node{{ (auth.user?.scope_institution_ids?.length || 0) === 1 ? '' : 's' }}.
        Permissions: <em>{{ auth.user?.permissions?.length || 0 }}</em>.
      </p>
    </header>
    <div class="tiles">
      <RouterLink v-for="t in tiles" :key="t.to" :to="t.to" class="card tile">
        <h3>{{ t.title }}</h3>
        <p class="muted small">{{ t.body }}</p>
      </RouterLink>
    </div>
  </div>
</template>

<style scoped>
.home { display: flex; flex-direction: column; gap: 1.5rem; }
.home-hero h1 { margin: 0 0 0.25rem 0; }
.tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(240px, 1fr)); gap: 1rem; }
.tile { text-decoration: none; color: inherit; transition: transform 0.1s ease; }
.tile:hover { transform: translateY(-1px); box-shadow: var(--shadow); text-decoration: none; }
.tile h3 { margin: 0 0 0.35rem 0; }
</style>
