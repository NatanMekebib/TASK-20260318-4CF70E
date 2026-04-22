<script setup>
import { ref, onMounted, computed } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@/api/client'
import PageHeader from '@/components/PageHeader.vue'

const route = useRoute()
const candidate = ref(null)
const similar = ref([])
const loading = ref(false)

const skills = computed(() => candidate.value?.skills || [])

async function load() {
  loading.value = true
  try {
    const id = route.params.id
    candidate.value = await api.get(`/candidates/${id}`)
    const sim = await api.get(`/candidates/${id}/similar`)
    similar.value = sim.items || []
  } finally {
    loading.value = false
  }
}
onMounted(load)
</script>

<template>
  <div v-if="candidate">
    <PageHeader :title="candidate.name" :subtitle="candidate.current_title">
      <template #actions>
        <RouterLink class="btn secondary" to="/candidates">Back to list</RouterLink>
      </template>
    </PageHeader>

    <div class="grid">
      <section class="card">
        <h3>Profile</h3>
        <dl class="dl">
          <div><dt>Email</dt><dd>{{ candidate.email || '—' }}</dd></div>
          <div><dt>Phone</dt><dd>{{ candidate.phone || '—' }}</dd></div>
          <div><dt>ID number</dt><dd>{{ candidate.id_number || '—' }}</dd></div>
          <div><dt>Education</dt><dd>{{ candidate.education || '—' }} (level {{ candidate.education_level }})</dd></div>
          <div><dt>Experience</dt><dd>{{ candidate.years_experience }} years</dd></div>
        </dl>
        <h4>Skills</h4>
        <div>
          <span v-for="s in skills" :key="s" class="tag neutral" style="margin-right: 2px">{{ s }}</span>
        </div>
        <p v-if="candidate.summary" class="muted" style="margin-top: 1rem">{{ candidate.summary }}</p>
      </section>

      <section class="card">
        <h3>Similar candidates</h3>
        <p class="muted small">Jaccard similarity on skill sets, capped at top-N.</p>
        <table v-if="similar.length" class="table">
          <thead><tr><th>Name</th><th>Similarity</th><th>Skills</th></tr></thead>
          <tbody>
            <tr v-for="s in similar" :key="s.id">
              <td><RouterLink :to="`/candidates/${s.id}`">{{ s.name }}</RouterLink></td>
              <td><span class="score-pill">{{ Math.round(s.similarity * 100) }}%</span></td>
              <td>
                <span v-for="sk in s.skills.slice(0, 4)" :key="sk" class="tag neutral" style="margin-right: 2px">{{ sk }}</span>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-else class="empty">No candidates above the similarity threshold.</div>
      </section>
    </div>
  </div>
  <div v-else-if="loading" class="muted">Loading…</div>
</template>

<style scoped>
.grid { display: grid; grid-template-columns: 1.2fr 1fr; gap: 1.25rem; align-items: start; }
.dl { display: grid; grid-template-columns: 1fr 1fr; gap: 0.5rem 1rem; }
.dl dt { color: var(--muted); font-size: 12px; }
.dl dd { margin: 0; font-weight: 500; }
</style>
