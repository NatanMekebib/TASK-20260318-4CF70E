import { api } from '@/api/client'

// Chunked upload with resume support: idempotent chunk PUTs, server-tracked
// received mask, /complete to finalize. Returns { attachment_id, sha256, byte_size, deduped }.
export async function chunkedUpload(file, { purpose = null, institutionId = null, onProgress = null } = {}) {
  const init = await api.post('/attachments/uploads', {
    original_name: file.name,
    declared_size: file.size,
    purpose,
    institution_id: institutionId
  })
  const chunkSize = init.chunk_size
  const total = init.chunk_count

  const status = await api.get(`/attachments/uploads/${init.session_id}`)
  const receivedSet = new Set(status.received_indexes || [])

  for (let i = 0; i < total; i++) {
    if (receivedSet.has(i)) {
      onProgress?.({ index: i, total, skipped: true })
      continue
    }
    const start = i * chunkSize
    const end = Math.min(file.size, start + chunkSize)
    const blob = file.slice(start, end)
    await uploadChunk(init.session_id, i, blob)
    onProgress?.({ index: i, total })
  }
  return api.post(`/attachments/uploads/${init.session_id}/complete`)
}

async function uploadChunk(sessionId, index, blob) {
  const auth = (await import('@/stores/auth')).useAuthStore()
  const res = await fetch(`/api/v1/attachments/uploads/${sessionId}/chunks/${index}`, {
    method: 'PUT',
    headers: {
      Authorization: `Bearer ${auth.token}`,
      'Content-Type': 'application/octet-stream'
    },
    body: blob
  })
  if (!res.ok) {
    const payload = await res.json().catch(() => ({}))
    throw new Error(payload?.error?.message || `chunk ${index} failed (${res.status})`)
  }
}
