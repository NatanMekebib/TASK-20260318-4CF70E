import { ref, reactive, watch } from 'vue'

export function usePagedQuery(fetcher, initial = {}) {
  const items = ref([])
  const loading = ref(false)
  const error = ref(null)
  const params = reactive({ limit: 25, offset: 0, ...initial })

  async function reload() {
    loading.value = true
    error.value = null
    try {
      const res = await fetcher({ ...params })
      items.value = res.items || []
      return res
    } catch (err) {
      error.value = err
      throw err
    } finally {
      loading.value = false
    }
  }

  watch(() => ({ ...params }), reload, { immediate: true, deep: true })

  function next() { params.offset = (params.offset || 0) + params.limit }
  function prev() { params.offset = Math.max(0, (params.offset || 0) - params.limit) }
  function reset(patch = {}) { Object.assign(params, patch); params.offset = 0 }

  return { items, loading, error, params, reload, next, prev, reset }
}
