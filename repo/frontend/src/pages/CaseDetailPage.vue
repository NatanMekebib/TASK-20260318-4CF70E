<script setup>
import { ref, onMounted, computed } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@/api/client'
import { chunkedUpload } from '@/utils/upload'
import { useAuthStore } from '@/stores/auth'
import { useFeedbackStore } from '@/stores/feedback'
import PageHeader from '@/components/PageHeader.vue'

const route = useRoute()
const auth = useAuthStore()
const fb = useFeedbackStore()

const data = ref(null)
const fees = ref([])
const loading = ref(false)

const nextTransitions = computed(() => {
  const map = {
    submitted:    ['in_progress', 'rejected'],
    assigned:     ['in_progress', 'rejected'],
    in_progress:  ['pending_info', 'resolved', 'rejected'],
    pending_info: ['in_progress'],
    resolved:     ['closed'],
    closed:       ['reopened'],
    reopened:     ['in_progress'],
    rejected:     []
  }
  return map[data.value?.case?.status] || []
})

async function load() {
  loading.value = true
  try {
    data.value = await api.get(`/cases/${route.params.id}`)
    const feeRes = await api.get(`/cases/${route.params.id}/fees`)
    fees.value = feeRes.items || []
  } finally {
    loading.value = false
  }
}

async function assign() {
  const handlerID = prompt('Assign to user ID:', '')
  if (!handlerID) return
  const ok = await fb.confirm({
    title: 'Assign case?',
    message: `Assign case ${data.value.case.case_number} to user #${handlerID}.`,
    confirmLabel: 'Assign'
  })
  if (!ok) return
  await api.post(`/cases/${data.value.case.id}/assign`, { handler_id: Number(handlerID) })
  fb.success('Case assigned')
  await load()
}

async function transition(to) {
  let reason = null
  if (to === 'rejected') {
    reason = prompt('Reason for rejection:', '')
    if (!reason) return
  }
  const ok = await fb.confirm({
    title: `Transition case`,
    message: `Move ${data.value.case.case_number} → ${to}.`,
    confirmLabel: 'Confirm',
    danger: to === 'rejected' || to === 'closed'
  })
  if (!ok) return
  await api.post(`/cases/${data.value.case.id}/transition`, { to, reason: reason || undefined })
  fb.success(`Case is now ${to}`)
  await load()
}

async function attach(e) {
  const file = e.target.files?.[0]
  if (!file) return
  try {
    const res = await chunkedUpload(file, { purpose: 'case_evidence', institutionId: data.value.case.institution_id })
    await api.post(`/cases/${data.value.case.id}/attachments`, { attachment_id: res.attachment_id })
    fb.success(`Attached #${res.attachment_id}${res.deduped ? ' (dedup hit)' : ''}`)
    await load()
  } finally {
    e.target.value = ''
  }
}

async function addFee() {
  const amt = Number(prompt('Fee amount:', '0'))
  if (!amt || amt <= 0) return
  await api.post(`/cases/${data.value.case.id}/fees`, { amount: amt, currency: 'USD', status: 'pending' })
  fb.success('Fee recorded')
  await load()
}

function historyTag(action) {
  return { submit: 'ok', assign: 'warn', transition: 'neutral', attach: 'neutral' }[action] || 'neutral'
}

onMounted(load)
</script>

<template>
  <div v-if="data">
    <PageHeader :title="data.case.case_number" :subtitle="data.case.title">
      <template #actions>
        <span :class="['tag', data.case.status === 'closed' ? 'ok' : 'warn']">{{ data.case.status }}</span>
        <button v-if="auth.can('cases.assign') && ['submitted','assigned','in_progress'].includes(data.case.status)" class="btn secondary" @click="assign">Assign / reassign</button>
        <button v-for="t in nextTransitions" :key="t" class="btn secondary" @click="transition(t)">{{ t }}</button>
      </template>
    </PageHeader>

    <div class="grid">
      <section class="card">
        <h3>Case details</h3>
        <dl class="dl">
          <div><dt>Institution</dt><dd>#{{ data.case.institution_id }}</dd></div>
          <div><dt>Type</dt><dd>{{ data.case.case_type }}</dd></div>
          <div><dt>Subject ref</dt><dd>{{ data.case.subject_ref }}</dd></div>
          <div><dt>Occurred</dt><dd>{{ new Date(data.case.occurred_at).toLocaleString() }}</dd></div>
          <div><dt>Submitter</dt><dd>#{{ data.case.submitter_id }}</dd></div>
          <div><dt>Handler</dt><dd>{{ data.case.handler_id ? `#${data.case.handler_id}` : '—' }}</dd></div>
        </dl>
        <p class="muted" style="margin-top: 1rem">{{ data.case.description || '—' }}</p>

        <div class="divider" />
        <h4>Attachments</h4>
        <input v-if="auth.can('cases.write')" type="file" @change="attach" />

        <div class="divider" />
        <h4>Fees</h4>
        <table v-if="fees.length" class="table">
          <thead><tr><th>Amount</th><th>Currency</th><th>Status</th><th>Created</th></tr></thead>
          <tbody>
            <tr v-for="f in fees" :key="f.id">
              <td>{{ f.amount.toFixed(2) }}</td>
              <td>{{ f.currency }}</td>
              <td><span :class="['tag', f.status === 'paid' ? 'ok' : 'neutral']">{{ f.status }}</span></td>
              <td class="small muted">{{ new Date(f.created_at).toLocaleString() }}</td>
            </tr>
          </tbody>
        </table>
        <button v-if="auth.can('fees.write')" class="btn ghost" @click="addFee">+ Add fee</button>
      </section>

      <section class="card">
        <h3>History</h3>
        <ul class="history">
          <li v-for="h in data.history" :key="h.id">
            <span :class="['tag', historyTag(h.action)]">{{ h.action }}</span>
            <strong>{{ h.from_status || '—' }} → {{ h.to_status || '—' }}</strong>
            by {{ h.actor_user || `#${h.actor_id}` }}
            <div class="small muted">{{ new Date(h.created_at).toLocaleString() }}</div>
            <div v-if="h.note" class="small">{{ h.note }}</div>
          </li>
        </ul>
      </section>
    </div>
  </div>
  <div v-else-if="loading" class="muted">Loading…</div>
</template>

<style scoped>
.grid { display: grid; grid-template-columns: 1.3fr 1fr; gap: 1.25rem; align-items: start; }
.dl { display: grid; grid-template-columns: 1fr 1fr; gap: 0.5rem 1rem; }
.dl dt { color: var(--muted); font-size: 12px; }
.dl dd { margin: 0; font-weight: 500; }
.history { list-style: none; padding: 0; margin: 0; }
.history li { padding: 0.65rem 0; border-bottom: 1px solid var(--border); }
.history li:last-child { border-bottom: 0; }
</style>
