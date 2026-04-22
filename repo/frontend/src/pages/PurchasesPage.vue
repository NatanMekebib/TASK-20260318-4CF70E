<script setup>
import { ref, onMounted } from 'vue'
import { api } from '@/api/client'
import { usePagedQuery } from '@/composables/usePagedQuery'
import { useAuthStore } from '@/stores/auth'
import { useFeedbackStore } from '@/stores/feedback'
import { chunkedUpload } from '@/utils/upload'
import PageHeader from '@/components/PageHeader.vue'
import Pager from '@/components/Pager.vue'

const auth = useAuthStore()
const fb = useFeedbackStore()

const meds = ref([])
const paged = usePagedQuery((p) => api.get('/purchases', p))

const form = ref({
  party_id: '',
  sku: '',
  quantity: 1,
  prescription_attachment_id: null,
  institution_id: auth.user?.primary_institution_id || ''
})
const uploadingRx = ref(false)

onMounted(async () => {
  const res = await api.get('/medications')
  meds.value = res.items || []
})

async function uploadRx(e) {
  const file = e.target.files?.[0]
  if (!file) return
  uploadingRx.value = true
  try {
    const res = await chunkedUpload(file, { purpose: 'prescription', institutionId: form.value.institution_id })
    form.value.prescription_attachment_id = res.attachment_id
    fb.success(`Prescription uploaded${res.deduped ? ' (dedup hit)' : ''}`)
  } finally {
    uploadingRx.value = false
  }
}

async function record() {
  const med = meds.value.find(m => m.sku === form.value.sku)
  if (med?.requires_prescription && !form.value.prescription_attachment_id) {
    fb.warn('Upload the prescription attachment first.')
    return
  }
  const ok = await fb.confirm({
    title: 'Record purchase?',
    message: `Record ${form.value.quantity} × ${form.value.sku} for party #${form.value.party_id}.`
              + (med?.controlled_class_code ? `\nControlled class: ${med.controlled_class_code}. ${med.min_days_between_purchases}-day window will be enforced.` : ''),
    confirmLabel: 'Record'
  })
  if (!ok) return
  try {
    await api.post('/purchases', form.value)
    fb.success('Purchase recorded')
    form.value.prescription_attachment_id = null
    paged.reload()
  } catch (e) {
    if (e.code === 'PURCHASE_RESTRICTED' && e.details?.next_eligible_at) {
      fb.error(`Blocked until ${new Date(e.details.next_eligible_at).toLocaleString()}`)
    }
  }
}
</script>

<template>
  <div>
    <PageHeader title="Purchases" subtitle="Controlled/prescription purchases enforce per-class 7-day windows and prescription attachments." />

    <section v-if="auth.can('purchases.write')" class="card" style="margin-bottom: 1rem">
      <h3 style="margin-top: 0">Record purchase</h3>
      <div class="grid">
        <div class="field"><label>Party ID</label><input v-model.number="form.party_id" type="number" class="input" required /></div>
        <div class="field"><label>Medication SKU</label>
          <select v-model="form.sku" class="select" required>
            <option value="">—</option>
            <option v-for="m in meds" :key="m.sku" :value="m.sku">
              {{ m.sku }} — {{ m.name }}{{ m.controlled_class_code ? ` (${m.controlled_class_code})` : '' }}
            </option>
          </select>
        </div>
        <div class="field"><label>Quantity</label><input v-model.number="form.quantity" type="number" min="1" class="input" required /></div>
        <div class="field"><label>Institution ID</label><input v-model.number="form.institution_id" type="number" class="input" required /></div>
      </div>
      <div class="field" style="margin-top: 0.5rem">
        <label>Prescription (required for controlled meds)</label>
        <input type="file" accept=".pdf,.png,.jpg,.jpeg" :disabled="uploadingRx" @change="uploadRx" />
        <div class="small muted" v-if="form.prescription_attachment_id">Attached #{{ form.prescription_attachment_id }}</div>
      </div>
      <div class="hstack" style="justify-content: flex-end; margin-top: 0.5rem">
        <button class="btn" @click="record">Record</button>
      </div>
    </section>

    <section class="card">
      <table class="table">
        <thead><tr><th>Purchased at</th><th>Party</th><th>SKU</th><th>Class</th><th>Qty</th><th>Prescription</th></tr></thead>
        <tbody>
          <tr v-for="p in paged.items.value" :key="p.id">
            <td class="small muted">{{ new Date(p.purchased_at).toLocaleString() }}</td>
            <td>#{{ p.party_id }}</td>
            <td><code>{{ p.sku }}</code></td>
            <td><span v-if="p.controlled_class_code" class="tag warn">{{ p.controlled_class_code }}</span></td>
            <td>{{ p.quantity }}</td>
            <td>
              <span v-if="p.prescription_attachment_id" class="tag ok">attached</span>
              <span v-else class="small muted">—</span>
            </td>
          </tr>
        </tbody>
      </table>
      <div v-if="!paged.items.value.length && !paged.loading.value" class="empty">No purchases recorded yet.</div>
      <Pager :offset="paged.params.offset" :limit="paged.params.limit" :count="paged.items.value.length"
             @prev="paged.prev" @next="paged.next" />
    </section>
  </div>
</template>

<style scoped>
.grid { display: grid; grid-template-columns: repeat(2, 1fr); gap: 0.75rem; }
</style>
