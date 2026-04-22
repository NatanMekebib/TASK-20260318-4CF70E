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

const statusFilter = ref('')
const paged = usePagedQuery((p) => api.get('/positions', p))
function filter() { paged.reset({ status: statusFilter.value || undefined }) }

// --- Create modal state ---
const showCreate = ref(false)
const form = ref({
  code: '',
  title: '',
  required_skills: '',
  nice_to_have: '',
  min_education_level: 0,
  min_experience_years: 0,
  institution_id: auth.user?.primary_institution_id || ''
})
const submitting = ref(false)

async function createPosition() {
  submitting.value = true
  try {
    const payload = {
      ...form.value,
      required_skills: splitTokens(form.value.required_skills),
      nice_to_have: splitTokens(form.value.nice_to_have)
    }
    await api.post('/positions', payload)
    fb.success('Position created')
    showCreate.value = false
    form.value.code = ''
    form.value.title = ''
    form.value.required_skills = ''
    form.value.nice_to_have = ''
    paged.reload()
  } finally {
    submitting.value = false
  }
}
function splitTokens(s) {
  return (s || '').split(/[,;]/).map(x => x.trim()).filter(Boolean)
}
function statusClass(s) {
  return { open: 'ok', draft: 'neutral', closed: 'warn', archived: 'neutral' }[s] || 'neutral'
}
</script>

<template>
  <div>
    <PageHeader title="Positions" subtitle="Manage openings and launch matches against the candidate pool.">
      <template #actions>
        <select v-model="statusFilter" class="select" @change="filter">
          <option value="">All statuses</option>
          <option>draft</option>
          <option>open</option>
          <option>closed</option>
          <option>archived</option>
        </select>
        <button v-if="auth.can('positions.write')" class="btn" @click="showCreate = true">New position</button>
      </template>
    </PageHeader>

    <section class="card">
      <table class="table">
        <thead><tr><th>Code</th><th>Title</th><th>Status</th><th>Required skills</th><th>Min exp</th><th>Updated</th></tr></thead>
        <tbody>
          <tr v-for="p in paged.items.value" :key="p.id" style="cursor: pointer" @click="router.push(`/positions/${p.id}`)">
            <td><code>{{ p.code }}</code></td>
            <td><strong>{{ p.title }}</strong></td>
            <td><span :class="['tag', statusClass(p.status)]">{{ p.status }}</span></td>
            <td>
              <span v-for="s in p.required_skills.slice(0, 5)" :key="s" class="tag neutral" style="margin-right: 2px">{{ s }}</span>
            </td>
            <td>{{ p.min_experience_years }} yr</td>
            <td class="small muted">{{ new Date(p.updated_at).toLocaleString() }}</td>
          </tr>
        </tbody>
      </table>
      <div v-if="!paged.items.value.length && !paged.loading.value" class="empty">No positions found.</div>
      <Pager :offset="paged.params.offset" :limit="paged.params.limit" :count="paged.items.value.length"
             @prev="paged.prev" @next="paged.next" />
    </section>

    <div v-if="showCreate" class="modal-overlay" @click.self="showCreate = false">
      <div class="modal" style="min-width: 480px">
        <h3>New position</h3>
        <form class="vstack" @submit.prevent="createPosition">
          <div class="field"><label>Code</label><input v-model="form.code" class="input" required /></div>
          <div class="field"><label>Title</label><input v-model="form.title" class="input" required /></div>
          <div class="field"><label>Institution ID</label><input v-model.number="form.institution_id" type="number" class="input" required /></div>
          <div class="field"><label>Required skills (comma or ; separated)</label><input v-model="form.required_skills" class="input" /></div>
          <div class="field"><label>Nice to have</label><input v-model="form.nice_to_have" class="input" /></div>
          <div class="hstack">
            <div class="field grow"><label>Min education level (0–5)</label><input v-model.number="form.min_education_level" type="number" min="0" max="5" class="input" /></div>
            <div class="field grow"><label>Min years experience</label><input v-model.number="form.min_experience_years" type="number" min="0" class="input" /></div>
          </div>
          <div class="hstack" style="justify-content: flex-end">
            <button type="button" class="btn secondary" @click="showCreate = false">Cancel</button>
            <button type="submit" class="btn" :disabled="submitting">{{ submitting ? 'Saving…' : 'Create' }}</button>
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
