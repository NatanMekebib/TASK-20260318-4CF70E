<script setup>
import { ref, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { useFeedbackStore } from '@/stores/feedback'
import PageHeader from '@/components/PageHeader.vue'
import Pager from '@/components/Pager.vue'

const route = useRoute()
const auth = useAuthStore()
const fb = useFeedbackStore()

const position = ref(null)
const matches = ref([])
const matchesParams = ref({ limit: 25, offset: 0 })
const similar = ref([])
const loading = ref(false)
const recomputing = ref(false)

async function load() {
  loading.value = true
  try {
    position.value = await api.get(`/positions/${route.params.id}`)
    await reloadMatches()
    const sim = await api.get(`/positions/${route.params.id}/similar`)
    similar.value = sim.items || []
  } finally {
    loading.value = false
  }
}
async function reloadMatches() {
  const res = await api.get(`/positions/${route.params.id}/matches`, matchesParams.value)
  matches.value = res.items || []
}

async function recompute() {
  const ok = await fb.confirm({
    title: 'Recompute matches?',
    message: 'This will re-score every in-scope candidate against the position. The previous ranking will be replaced.',
    confirmLabel: 'Recompute'
  })
  if (!ok) return
  recomputing.value = true
  try {
    const res = await api.post(`/positions/${route.params.id}/matches/recompute`)
    fb.success(`Scored ${res.matched_candidates} candidates`)
    matchesParams.value.offset = 0
    await reloadMatches()
  } finally {
    recomputing.value = false
  }
}

async function transition(to) {
  const ok = await fb.confirm({
    title: `Change position status?`,
    message: `Transition status to "${to}". Matching is only available while status = open.`,
    confirmLabel: 'Confirm'
  })
  if (!ok) return
  await api.post(`/positions/${route.params.id}/transition`, { to })
  fb.success('Status updated')
  await load()
}

function scoreClass(s) {
  if (s >= 80) return 'high'
  if (s >= 50) return 'mid'
  return 'low'
}

onMounted(load)
</script>

<template>
  <div v-if="position">
    <PageHeader :title="`${position.code} — ${position.title}`" :subtitle="`Institution ${position.institution_id} • ${position.status}`">
      <template #actions>
        <button v-if="auth.can('matches.compute')" class="btn" :disabled="recomputing || position.status !== 'open'" @click="recompute">
          {{ recomputing ? 'Scoring…' : 'Recompute matches' }}
        </button>
        <button v-if="auth.can('positions.write') && position.status === 'draft'" class="btn secondary" @click="transition('open')">Open position</button>
        <button v-if="auth.can('positions.write') && position.status === 'open'" class="btn secondary" @click="transition('closed')">Close</button>
      </template>
    </PageHeader>

    <div class="grid">
      <section class="card">
        <h3>Requirements</h3>
        <p v-if="position.description" class="muted">{{ position.description }}</p>
        <strong>Required skills:</strong>
        <div>
          <span v-for="s in position.required_skills" :key="s" class="tag neutral" style="margin-right: 2px">{{ s }}</span>
        </div>
        <strong style="display: block; margin-top: 0.75rem">Nice to have:</strong>
        <div>
          <span v-for="s in position.nice_to_have" :key="s" class="tag neutral" style="margin-right: 2px">{{ s }}</span>
        </div>
        <div class="divider" />
        <div class="hstack">
          <div>Min education level: <strong>{{ position.min_education_level }}</strong></div>
          <div>Min experience: <strong>{{ position.min_experience_years }} yr</strong></div>
        </div>
        <div class="divider" />
        <h4>Similar open positions</h4>
        <ul>
          <li v-for="p in similar" :key="p.id">
            <RouterLink :to="`/positions/${p.id}`">{{ p.code }} — {{ p.title }}</RouterLink>
            <span class="small muted"> · {{ Math.round(p.similarity * 100) }}% similar</span>
          </li>
          <li v-if="!similar.length" class="muted small">No similar positions above threshold.</li>
        </ul>
      </section>

      <section class="card">
        <h3>Match results</h3>
        <p class="muted small">
          Ranked by <code>score DESC, updated_at DESC, id ASC</code>. Reasons are rendered from the
          feature bag captured at score time.
        </p>
        <table v-if="matches.length" class="table">
          <thead><tr><th>Candidate</th><th>Score</th><th>Reasons</th></tr></thead>
          <tbody>
            <tr v-for="m in matches" :key="m.candidate_id">
              <td><RouterLink :to="`/candidates/${m.candidate_id}`">{{ m.name }}</RouterLink></td>
              <td><span :class="['score-pill', scoreClass(m.score)]">{{ m.score }}</span></td>
              <td>
                <ul class="reasons">
                  <li v-for="r in m.reasons" :key="r">{{ r }}</li>
                </ul>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-else class="empty">No match results yet. Run <em>Recompute matches</em> to score candidates.</div>
        <Pager v-if="matches.length" :offset="matchesParams.offset" :limit="matchesParams.limit" :count="matches.length"
               @prev="() => { matchesParams.offset = Math.max(0, matchesParams.offset - matchesParams.limit); reloadMatches() }"
               @next="() => { matchesParams.offset += matchesParams.limit; reloadMatches() }" />
      </section>
    </div>
  </div>
  <div v-else-if="loading" class="muted">Loading…</div>
</template>

<style scoped>
.grid { display: grid; grid-template-columns: 1fr 1.3fr; gap: 1.25rem; align-items: start; }
.reasons { margin: 0; padding-left: 1.1rem; font-size: 13px; color: var(--muted); }
</style>
