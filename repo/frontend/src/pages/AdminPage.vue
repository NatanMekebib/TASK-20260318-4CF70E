<script setup>
import { ref, onMounted } from 'vue'
import { api } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { useFeedbackStore } from '@/stores/feedback'
import PageHeader from '@/components/PageHeader.vue'

const auth = useAuthStore()
const fb = useFeedbackStore()

const users = ref([])
const institutions = ref([])
const loading = ref(false)

const showCreate = ref(false)
const form = ref({ username: '', display_name: '', password: '', primary_institution_id: '', roles: [] })

const ROLES = ['system_admin', 'compliance_admin', 'recruitment_specialist', 'business_specialist']

async function load() {
  loading.value = true
  try {
    const u = await api.get('/users')
    users.value = u.items || []
    const i = await api.get('/institutions')
    institutions.value = i.items || []
  } finally {
    loading.value = false
  }
}

async function createUser() {
  const ok = await fb.confirm({
    title: 'Create user?',
    message: `Create ${form.value.username} with roles: ${form.value.roles.join(', ') || '(none)'}`,
    confirmLabel: 'Create'
  })
  if (!ok) return
  await api.post('/users', form.value)
  fb.success('User created')
  showCreate.value = false
  form.value = { username: '', display_name: '', password: '', primary_institution_id: '', roles: [] }
  await load()
}

async function editRoles(u) {
  const raw = prompt(`Roles for ${u.username} (comma-separated):`, (u.roles || []).join(','))
  if (raw === null) return
  const roles = raw.split(',').map(s => s.trim()).filter(Boolean)
  const ok = await fb.confirm({
    title: 'Update roles?',
    message: `Set ${u.username}'s roles to: ${roles.join(', ') || '(none)'}`,
    confirmLabel: 'Save'
  })
  if (!ok) return
  await api.post(`/users/${u.id}/roles`, { roles })
  fb.success('Roles updated')
  await load()
}

async function editScopes(u) {
  const raw = prompt(`Scope institution IDs for ${u.username} (comma-separated):`, '')
  if (raw === null) return
  const ids = raw.split(',').map(s => Number(s.trim())).filter(n => !Number.isNaN(n) && n > 0)
  const ok = await fb.confirm({
    title: 'Update data scope?',
    message: `Replace ${u.username}'s scope grants with institutions: ${ids.join(', ') || '(none)'}`,
    confirmLabel: 'Save'
  })
  if (!ok) return
  await api.post(`/users/${u.id}/scopes`, { institution_ids: ids })
  fb.success('Scopes updated')
}

onMounted(load)
</script>

<template>
  <div>
    <PageHeader title="Users & scopes" subtitle="System administrators do NOT automatically bypass data scope — grants still apply (Q4).">
      <template #actions>
        <button v-if="auth.can('users.write')" class="btn" @click="showCreate = true">New user</button>
      </template>
    </PageHeader>

    <section class="card">
      <h3 style="margin-top: 0">Institutions</h3>
      <ul class="small muted">
        <li v-for="i in institutions" :key="i.id">
          #{{ i.id }} <code>{{ i.code }}</code> · {{ i.name }} <span class="tag neutral">{{ i.kind }}</span>
          <span v-if="i.parent_id" class="small muted"> (parent #{{ i.parent_id }})</span>
        </li>
      </ul>
    </section>

    <section class="card" style="margin-top: 1rem">
      <h3 style="margin-top: 0">Users</h3>
      <table class="table">
        <thead><tr><th>ID</th><th>Username</th><th>Display name</th><th>Primary inst.</th><th>Roles</th><th>Status</th><th></th></tr></thead>
        <tbody>
          <tr v-for="u in users" :key="u.id">
            <td>#{{ u.id }}</td>
            <td><code>{{ u.username }}</code></td>
            <td>{{ u.display_name }}</td>
            <td>{{ u.primary_institution_id || '—' }}</td>
            <td>
              <span v-for="r in u.roles" :key="r" class="tag neutral" style="margin-right: 2px">{{ r }}</span>
            </td>
            <td><span :class="['tag', u.status === 'active' ? 'ok' : 'danger']">{{ u.status }}</span></td>
            <td>
              <button v-if="auth.can('users.write')" class="btn ghost" @click="editRoles(u)">Roles</button>
              <button v-if="auth.can('users.write')" class="btn ghost" @click="editScopes(u)">Scopes</button>
            </td>
          </tr>
        </tbody>
      </table>
    </section>

    <div v-if="showCreate" class="modal-overlay" @click.self="showCreate = false">
      <div class="modal">
        <h3>New user</h3>
        <form class="vstack" @submit.prevent="createUser">
          <div class="field"><label>Username</label><input v-model="form.username" class="input" required /></div>
          <div class="field"><label>Display name</label><input v-model="form.display_name" class="input" required /></div>
          <div class="field"><label>Password</label><input v-model="form.password" type="password" class="input" required /></div>
          <div class="field"><label>Primary institution ID</label><input v-model.number="form.primary_institution_id" type="number" class="input" /></div>
          <div class="field">
            <label>Roles</label>
            <div>
              <label v-for="r in ROLES" :key="r" style="display: inline-flex; align-items: center; gap: 0.25rem; margin-right: 0.75rem">
                <input type="checkbox" :value="r" v-model="form.roles" /> {{ r }}
              </label>
            </div>
          </div>
          <div class="hstack" style="justify-content: flex-end">
            <button type="button" class="btn secondary" @click="showCreate = false">Cancel</button>
            <button type="submit" class="btn">Create</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-overlay { position: fixed; inset: 0; background: rgba(16, 22, 36, 0.45); display: flex; align-items: center; justify-content: center; z-index: 1000; }
.modal { background: white; border-radius: 8px; padding: 1.5rem; min-width: 420px; box-shadow: 0 20px 60px rgba(0, 0, 0, 0.25); }
</style>
