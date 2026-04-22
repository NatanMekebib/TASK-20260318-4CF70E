<script setup>
import { ref } from 'vue'
import { api } from '@/api/client'
import { usePagedQuery } from '@/composables/usePagedQuery'
import { useAuthStore } from '@/stores/auth'
import PageHeader from '@/components/PageHeader.vue'
import Pager from '@/components/Pager.vue'

const auth = useAuthStore()
const filters = ref({ entity: '', entity_id: '', actor_id: '', action: '', from: '', to: '' })
const paged = usePagedQuery((p) => api.get('/audit/events', p))

function apply() { paged.reset({ ...filters.value }) }

function exportCsv() {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filters.value)) if (v) params.set(k, v)
  const token = auth.token
  const url = `/api/v1/audit/export?${params.toString()}`
  fetch(url, { headers: { Authorization: `Bearer ${token}` } })
    .then(async (res) => {
      const blob = await res.blob()
      const link = document.createElement('a')
      link.href = URL.createObjectURL(blob)
      link.download = 'audit.csv'
      link.click()
    })
}
</script>

<template>
  <div>
    <PageHeader title="Audit log" subtitle="Append-only. Database user has no UPDATE/DELETE on this table.">
      <template #actions>
        <button v-if="auth.can('audit.export')" class="btn secondary" @click="exportCsv">Export CSV</button>
      </template>
    </PageHeader>

    <section class="card" style="margin-bottom: 1rem">
      <div class="grid">
        <div class="field"><label>Entity</label><input v-model="filters.entity" class="input" placeholder="candidate, case, qualification…" /></div>
        <div class="field"><label>Entity ID</label><input v-model="filters.entity_id" class="input" /></div>
        <div class="field"><label>Actor ID</label><input v-model="filters.actor_id" class="input" /></div>
        <div class="field"><label>Action</label><input v-model="filters.action" class="input" /></div>
        <div class="field"><label>From (UTC)</label><input v-model="filters.from" type="datetime-local" class="input" /></div>
        <div class="field"><label>To (UTC)</label><input v-model="filters.to" type="datetime-local" class="input" /></div>
      </div>
      <div class="hstack" style="justify-content: flex-end; margin-top: 0.5rem">
        <button class="btn" @click="apply">Apply filters</button>
      </div>
    </section>

    <section class="card">
      <table class="table">
        <thead>
          <tr><th>When</th><th>Actor</th><th>Action</th><th>Entity</th><th>Field</th><th>Before</th><th>After</th></tr>
        </thead>
        <tbody>
          <tr v-for="e in paged.items.value" :key="e.id">
            <td class="small muted">{{ new Date(e.at).toLocaleString() }}</td>
            <td>{{ e.actor_user || `#${e.actor_id}` }}</td>
            <td><code>{{ e.action }}</code></td>
            <td>{{ e.entity }}{{ e.entity_id ? ` #${e.entity_id}` : '' }}</td>
            <td><code>{{ e.field }}</code></td>
            <td class="small" style="max-width: 220px; word-break: break-word">{{ e.before }}</td>
            <td class="small" style="max-width: 220px; word-break: break-word">{{ e.after }}</td>
          </tr>
        </tbody>
      </table>
      <div v-if="!paged.items.value.length && !paged.loading.value" class="empty">No audit events match the filters.</div>
      <Pager :offset="paged.params.offset" :limit="paged.params.limit" :count="paged.items.value.length"
             @prev="paged.prev" @next="paged.next" />
    </section>
  </div>
</template>

<style scoped>
.grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 0.75rem; }
</style>
