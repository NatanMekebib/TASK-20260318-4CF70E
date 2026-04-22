<script setup>
import { ref } from 'vue'
import { api } from '@/api/client'
import { usePagedQuery } from '@/composables/usePagedQuery'
import { useAuthStore } from '@/stores/auth'
import { useFeedbackStore } from '@/stores/feedback'
import PageHeader from '@/components/PageHeader.vue'
import Pager from '@/components/Pager.vue'

const auth = useAuthStore()
const fb = useFeedbackStore()

const statusFilter = ref('')
const paged = usePagedQuery((p) => api.get('/qualifications', p))
function filter() { paged.reset({ status: statusFilter.value || undefined }) }

const showCreate = ref(false)
const form = ref({
  party_id: '',
  institution_id: auth.user?.primary_institution_id || '',
  qualification_type: '',
  identifier: '',
  issued_at: '',
  expires_at: '',
  notes: ''
})

async function createQualification() {
  await api.post('/qualifications', {
    ...form.value,
    issued_at: form.value.issued_at || null
  })
  fb.success('Qualification recorded')
  showCreate.value = false
  form.value.identifier = ''
  form.value.expires_at = ''
  paged.reload()
}

async function renew(q) {
  const newDate = prompt('New expires_at (YYYY-MM-DD):', '')
  if (!newDate) return
  const ok = await fb.confirm({
    title: 'Renew qualification?',
    message: `Set expires_at to ${newDate}. This will reset status to active.`,
    confirmLabel: 'Renew'
  })
  if (!ok) return
  await api.post(`/qualifications/${q.id}/renew`, { expires_at: newDate })
  fb.success('Qualification renewed')
  paged.reload()
}

async function revoke(q) {
  const reason = prompt('Reason for revocation:', '')
  if (!reason) return
  const ok = await fb.confirm({
    title: 'Revoke qualification?',
    message: 'This cannot be undone via the UI; a revoked qualification must be re-issued as a new record.',
    confirmLabel: 'Revoke',
    danger: true
  })
  if (!ok) return
  await api.post(`/qualifications/${q.id}/revoke`, { reason })
  fb.success('Qualification revoked')
  paged.reload()
}

function rowClass(q) {
  if (q.status === 'expired' || q.status === 'revoked') return 'expiry-row danger'
  if (q.status === 'expiring_soon') return 'expiry-row warn'
  return ''
}
</script>

<template>
  <div>
    <PageHeader title="Qualifications" subtitle="Expiry is flagged within the reminder window (default 30 days, overridable per institution).">
      <template #actions>
        <select v-model="statusFilter" class="select" @change="filter">
          <option value="">All statuses</option>
          <option>active</option>
          <option>expiring_soon</option>
          <option>expired</option>
          <option>revoked</option>
          <option>archived</option>
        </select>
        <button v-if="auth.can('qualifications.write')" class="btn" @click="showCreate = true">New qualification</button>
      </template>
    </PageHeader>

    <section class="card">
      <table class="table">
        <thead><tr><th>Party</th><th>Type</th><th>Identifier</th><th>Expires</th><th>Status</th><th></th></tr></thead>
        <tbody>
          <tr v-for="q in paged.items.value" :key="q.id" :class="rowClass(q)">
            <td>#{{ q.party_id }}</td>
            <td>{{ q.qualification_type }}</td>
            <td><code>{{ q.identifier }}</code></td>
            <td>
              {{ q.expires_at.slice(0, 10) }}
              <span class="small muted"> · {{ q.days_until_expiry }} day{{ q.days_until_expiry === 1 ? '' : 's' }}</span>
            </td>
            <td>
              <span :class="['tag', q.status === 'active' ? 'ok' : q.status === 'expiring_soon' ? 'warn' : 'danger']">
                {{ q.status }}
              </span>
            </td>
            <td>
              <button v-if="auth.can('qualifications.write')" class="btn ghost" @click="renew(q)">Renew</button>
              <button v-if="auth.can('qualifications.write') && q.status !== 'revoked'" class="btn ghost" @click="revoke(q)">Revoke</button>
            </td>
          </tr>
        </tbody>
      </table>
      <div v-if="!paged.items.value.length && !paged.loading.value" class="empty">No qualifications to show.</div>
      <Pager :offset="paged.params.offset" :limit="paged.params.limit" :count="paged.items.value.length"
             @prev="paged.prev" @next="paged.next" />
    </section>

    <div v-if="showCreate" class="modal-overlay" @click.self="showCreate = false">
      <div class="modal">
        <h3>New qualification</h3>
        <form class="vstack" @submit.prevent="createQualification">
          <div class="field"><label>Party ID</label><input v-model.number="form.party_id" type="number" class="input" required /></div>
          <div class="field"><label>Institution ID</label><input v-model.number="form.institution_id" type="number" class="input" required /></div>
          <div class="field"><label>Type</label><input v-model="form.qualification_type" class="input" placeholder="e.g. business_license" required /></div>
          <div class="field"><label>Identifier</label><input v-model="form.identifier" class="input" required /></div>
          <div class="field"><label>Issued at</label><input v-model="form.issued_at" type="date" class="input" /></div>
          <div class="field"><label>Expires at</label><input v-model="form.expires_at" type="date" class="input" required /></div>
          <div class="field"><label>Notes</label><textarea v-model="form.notes" class="input" /></div>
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
