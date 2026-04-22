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

const type = ref('')
const q = ref('')
const paged = usePagedQuery((p) => api.get('/parties', p))
function filter() { paged.reset({ type: type.value || undefined, q: q.value.trim() || undefined }) }

const showCreate = ref(false)
const form = ref({
  party_type: 'client',
  name: '',
  external_code: '',
  contact_name: '',
  contact_phone: '',
  id_number: '',
  institution_id: auth.user?.primary_institution_id || ''
})

async function createParty() {
  await api.post('/parties', form.value)
  fb.success('Party created')
  showCreate.value = false
  form.value.name = ''
  form.value.contact_phone = ''
  form.value.id_number = ''
  paged.reload()
}
</script>

<template>
  <div>
    <PageHeader title="Parties" subtitle="Clients and suppliers share one record type. Sensitive fields are encrypted at rest and masked on read.">
      <template #actions>
        <select v-model="type" class="select" @change="filter">
          <option value="">All</option>
          <option value="client">Clients</option>
          <option value="supplier">Suppliers</option>
        </select>
        <input v-model="q" class="input" placeholder="Search name or code…" @keyup.enter="filter" />
        <button v-if="auth.can('parties.write')" class="btn" @click="showCreate = true">New party</button>
      </template>
    </PageHeader>

    <section class="card">
      <table class="table">
        <thead><tr><th>Type</th><th>Name</th><th>External code</th><th>Contact</th><th>ID</th><th>Status</th></tr></thead>
        <tbody>
          <tr v-for="p in paged.items.value" :key="p.id">
            <td><span :class="['tag', p.party_type === 'client' ? 'ok' : 'neutral']">{{ p.party_type }}</span></td>
            <td><strong>{{ p.name }}</strong></td>
            <td><code>{{ p.external_code || '—' }}</code></td>
            <td>
              <div>{{ p.contact_name || '—' }}</div>
              <div class="small muted">{{ p.contact_phone || '—' }}</div>
            </td>
            <td>{{ p.id_number || '—' }}</td>
            <td><span :class="['tag', p.status === 'active' ? 'ok' : 'danger']">{{ p.status }}</span></td>
          </tr>
        </tbody>
      </table>
      <div v-if="!paged.items.value.length && !paged.loading.value" class="empty">No parties found.</div>
      <Pager :offset="paged.params.offset" :limit="paged.params.limit" :count="paged.items.value.length"
             @prev="paged.prev" @next="paged.next" />
    </section>

    <div v-if="showCreate" class="modal-overlay" @click.self="showCreate = false">
      <div class="modal">
        <h3>New party</h3>
        <form class="vstack" @submit.prevent="createParty">
          <div class="field"><label>Type</label>
            <select v-model="form.party_type" class="select"><option>client</option><option>supplier</option></select>
          </div>
          <div class="field"><label>Name</label><input v-model="form.name" class="input" required /></div>
          <div class="field"><label>External code</label><input v-model="form.external_code" class="input" /></div>
          <div class="field"><label>Contact name</label><input v-model="form.contact_name" class="input" /></div>
          <div class="field"><label>Contact phone</label><input v-model="form.contact_phone" class="input" /></div>
          <div class="field"><label>ID number</label><input v-model="form.id_number" class="input" /></div>
          <div class="field"><label>Institution ID</label><input v-model.number="form.institution_id" type="number" class="input" required /></div>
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
