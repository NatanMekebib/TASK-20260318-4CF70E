import { useAuthStore } from '@/stores/auth'
import { useFeedbackStore } from '@/stores/feedback'

const BASE = '/api/v1'

async function request(method, path, { body, query, headers, raw } = {}) {
  const auth = useAuthStore()
  const fb = useFeedbackStore()

  let url = BASE + path
  if (query) {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v === undefined || v === null || v === '') continue
      params.set(k, v)
    }
    const qs = params.toString()
    if (qs) url += (path.includes('?') ? '&' : '?') + qs
  }

  const init = {
    method,
    headers: {
      Accept: 'application/json',
      ...(headers || {})
    }
  }
  if (body instanceof FormData) {
    init.body = body
  } else if (body instanceof Blob || body instanceof ArrayBuffer) {
    init.body = body
  } else if (body !== undefined) {
    init.headers['Content-Type'] = 'application/json'
    init.body = JSON.stringify(body)
  }
  if (auth.token) {
    init.headers.Authorization = `Bearer ${auth.token}`
  }

  const res = await fetch(url, init)

  if (res.status === 401) {
    auth.clear()
  }
  if (raw) return res

  const ct = res.headers.get('content-type') || ''
  const payload = ct.includes('application/json') ? await res.json().catch(() => ({})) : await res.text()

  if (!res.ok) {
    const message = payload?.error?.message || payload?.message || res.statusText
    const code = payload?.error?.code || String(res.status)
    fb.error(`${code}: ${message}`)
    const err = new Error(message)
    err.code = code
    err.status = res.status
    err.details = payload?.error?.details
    throw err
  }
  return payload
}

export const api = {
  get:    (path, query)       => request('GET',    path, { query }),
  post:   (path, body, opts)  => request('POST',   path, { body, ...(opts || {}) }),
  put:    (path, body, opts)  => request('PUT',    path, { body, ...(opts || {}) }),
  patch:  (path, body)        => request('PATCH',  path, { body }),
  delete: (path)              => request('DELETE', path),
  raw:    (method, path, opts) => request(method, path, { ...(opts || {}), raw: true })
}
