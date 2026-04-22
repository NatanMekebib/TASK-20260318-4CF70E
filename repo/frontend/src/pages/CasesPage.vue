<script setup>
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '@/api/client'
import { usePagedQuery } from '@/composables/usePagedQuery'
import { useAuthStore } from '@/stores/auth'
import { useFeedbackStore } from '@/stores/feedback'
import PageHeader from '@/components/PageHeader.vue'
import Pager from '@/components/Pager.vue'

const auth = useAuthStore()
const fb = useFeedbackStore()
const router = useRouter()

const q = ref('')
const statusFilter = ref('')
const paged = usePagedQuery((p) => api.get('/cases', p))
function filter() { paged.reset({ q: q.value.trim() || undefined, status: statusFilter.value || undefined }) }

const showSubmit = ref(false)
const form = ref({
  institution_id: auth.user?.primary_institution_id || '',
  case_type: '',
  subject_ref: '',
  title: '',
  description: '',
  occurred_at: new Date().toISOString().slice(0, 16)
})
const submitting = ref(false)

async function submitCase() {
  submitting.value = true
  try {
    const body = { ...form.value, occurred_at: new Date(form.value.occurred_at).toISOString() }
    const res = await api.post('/cases', body)
    fb.success(`Case ${res.case_number} submitted`)
    showSubmit.value = false
    paged.reload()
  } catch (e) {
    if (e.code === 'DUPLICATE_SUBMISSION' && e.details?.case_id) {
      router.push(`/cases/${e.details.case_id}`)
    }
  } finally {
    submitting.value = false
  }
}
function statusClass(s) {
  return { submitted: 'neutral', assigned: 'warn', in_progress: 'warn',
           resolved: 'ok', closed: 'ok', rejected: 'danger', pending_info: 'warn', reopened: 'warn' }[s] || 'neutral'
}
</script>

<template>
  <div>
    <PageHeader title="Cases" subtitle="Searchable ledger. Case numbers follow YYYYMMDD-institution-serial; duplicate submissions within 5 minutes are blocked.">
      <template #actions>
        <input v-model="q" class="input" placeholder="Search by number, title, subject…" @keyup.enter="filter" />
        <select v-model="statusFilter" class="select" @change="filter">
          <option value="">All statuses</option>
          <option v-for="s in ['submitted','assigned','in_progress','pending_info','resolved','closed','rejected','reopened']" :key="s">{{ s }}</option>
        </select>
        <button v-if="auth.can('cases.write')" class="btn" @click="showSubmit = true">Submit case</button>
      </template>
    </PageHeader>

    <section class="card">
      <table class="table">
        <thead><tr><th>Case #</th><th>Title</th><th>Type</th><th>Status</th><th>Submitted</th></tr></thead>
        <tbody>
          <tr v-for="c in paged.items.value" :key="c.id" style="cursor: pointer" @click="router.push(`/cases/${c.id}`)">
            <td><code>{{ c.case_number }}</code></td>
            <td>{{ c.title }}</td>
            <td>{{ c.case_type }}</td>
            <td><span :class="['tag', statusClass(c.status)]">{{ c.status }}</span></td>
            <td class="small muted">{{ new Date(c.created_at).toLocaleString() }}</td>
          </tr>
        </tbody>
      </table>
      <div v-if="!paged.items.value.length && !paged.loading.value" class="empty">No cases match the current filters.</div>
      <Pager :offset="paged.params.offset" :limit="paged.params.limit" :count="paged.items.value.length"
             @prev="paged.prev" @next="paged.next" />
    </section>

    <div v-if="showSubmit" class="modal-overlay" @click.self="showSubmit = false">
      <div class="modal" style="min-width: 500px">
        <h3>Submit new case</h3>
        <form class="vstack" @submit.prevent="submitCase">
          <div class="hstack">
            <div class="field grow"><label>Institution ID</label><input v-model.number="form.institution_id" type="number" class="input" required /></div>
            <div class="field grow"><label>Case type</label><input v-model="form.case_type" class="input" placeholder="incident, complaint, adr…" required /></div>
          </div>
          <div class="field"><label>Subject reference</label>
            <input v-model="form.subject_ref" class="input" placeholder="e.g. patient_id, product_lot, employee_id" required />
          </div>
          <div class="field"><label>Title</label><input v-model="form.title" class="input" required /></div>
          <div class="field"><label>Occurred at</label><input v-model="form.occurred_at" type="datetime-local" class="input" required /></div>
          <div class="field"><label>Description</label><textarea v-model="form.description" class="input" rows="4" /></div>
          <div class="hstack" style="justify-content: flex-end">
            <button type="button" class="btn secondary" @click="showSubmit = false">Cancel</button>
            <button type="submit" class="btn" :disabled="submitting">{{ submitting ? 'Submitting…' : 'Submit' }}</button>
          </div>
        </form>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-overlay { position: fixed; inset: 0; background: rgba(16, 22, 36, 0.45); display: flex; align-items: center; justify-content: center; z-index: 1000; }
.modal { background: white; border-radius: 8px; padding: 1.5rem; box-shadow: 0 20px 60px rgba(0, 0, 0, 0.25); }
</style>
