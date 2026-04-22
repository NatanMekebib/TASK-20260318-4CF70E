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
const paged = usePagedQuery((p) => api.get('/candidates', p))

function search() { paged.reset({ q: q.value.trim() }) }

// --- Bulk import state ---
const importFile = ref(null)
const importInstitution = ref(auth.user?.primary_institution_id || '')
const importResult = ref(null)
const importing = ref(false)

async function submitImport() {
  if (!importFile.value || !importInstitution.value) {
    fb.warn('Pick a CSV file and an institution first.')
    return
  }
  const ok = await fb.confirm({
    title: 'Run bulk import?',
    message: `Valid rows will be created, rows with matching phone or ID number will be merged. File: ${importFile.value.name}`,
    confirmLabel: 'Import'
  })
  if (!ok) return
  importing.value = true
  try {
    const form = new FormData()
    form.append('file', importFile.value)
    form.append('institution_id', String(importInstitution.value))
    importResult.value = await api.post('/candidates/import', form)
    fb.success(`Import finished: ${importResult.value.summary.created} created, ${importResult.value.summary.merged} merged, ${importResult.value.summary.failed} failed`)
    paged.reload()
  } finally {
    importing.value = false
  }
}
</script>

<template>
  <div>
    <PageHeader title="Candidates" subtitle="Browse, search, and bulk-import candidate records.">
      <template #actions>
        <input v-model="q" class="input" placeholder="Search name, title or skill…" style="width: 260px" @keyup.enter="search" />
        <button class="btn secondary" @click="search">Search</button>
      </template>
    </PageHeader>

    <section v-if="auth.can('candidates.import')" class="card" style="margin-bottom: 1rem">
      <h3 style="margin-top: 0">Bulk import</h3>
      <p class="muted small">
        CSV columns accepted: <code>name, email, phone, id_number, current_title, education, education_level, years_experience, skills, tags, summary</code>.
        Multi-value fields (skills, tags) use <code>;</code> separators. Duplicate phone or ID merges into the existing record.
      </p>
      <div class="hstack">
        <input type="file" accept=".csv" @change="e => importFile = e.target.files[0]" />
        <input v-model.number="importInstitution" type="number" class="input" style="max-width: 160px" placeholder="institution_id" />
        <button class="btn" :disabled="importing" @click="submitImport">
          {{ importing ? 'Importing…' : 'Import' }}
        </button>
      </div>
      <div v-if="importResult" class="divider" />
      <div v-if="importResult">
        <strong>Summary:</strong>
        <span class="tag ok">{{ importResult.summary.created }} created</span>
        <span class="tag warn" style="margin-left: 4px">{{ importResult.summary.merged }} merged</span>
        <span class="tag danger" style="margin-left: 4px">{{ importResult.summary.failed }} failed</span>
        <details v-if="importResult.results?.length" style="margin-top: 0.5rem">
          <summary>Per-row results</summary>
          <table class="table">
            <thead><tr><th>Row</th><th>Status</th><th>Detail</th></tr></thead>
            <tbody>
              <tr v-for="r in importResult.results" :key="r.row">
                <td>{{ r.row }}</td>
                <td><span :class="['tag', r.status === 'created' ? 'ok' : r.status === 'merged' ? 'warn' : 'danger']">{{ r.status }}</span></td>
                <td>{{ r.message || (r.id ? `candidate #${r.id}` : '') }}</td>
              </tr>
            </tbody>
          </table>
        </details>
      </div>
    </section>

    <section class="card">
      <table class="table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Current title</th>
            <th>Skills</th>
            <th>Experience</th>
            <th>Phone</th>
            <th>Updated</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="c in paged.items.value" :key="c.id" @click="router.push(`/candidates/${c.id}`)" style="cursor: pointer">
            <td><strong>{{ c.name }}</strong><div class="small muted">{{ c.email }}</div></td>
            <td>{{ c.current_title || '—' }}</td>
            <td>
              <span v-for="s in (c.skills || []).slice(0, 5)" :key="s" class="tag neutral" style="margin-right: 2px">{{ s }}</span>
              <span v-if="(c.skills || []).length > 5" class="small muted">+{{ c.skills.length - 5 }} more</span>
            </td>
            <td>{{ c.years_experience }} yr</td>
            <td>{{ c.phone || '—' }}</td>
            <td class="small muted">{{ new Date(c.updated_at).toLocaleString() }}</td>
          </tr>
        </tbody>
      </table>
      <div v-if="!paged.items.value.length && !paged.loading.value" class="empty">No candidates match the current filters.</div>
      <Pager :offset="paged.params.offset" :limit="paged.params.limit" :count="paged.items.value.length"
             @prev="paged.prev" @next="paged.next" />
    </section>
  </div>
</template>
