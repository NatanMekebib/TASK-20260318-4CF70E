import { beforeEach, describe, expect, it } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useFeedbackStore } from './feedback'

describe('feedback store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('queues toast messages', () => {
    const fb = useFeedbackStore()
    fb.info('hello')
    expect(fb.toasts).toHaveLength(1)
    expect(fb.toasts[0].type).toBe('info')
  })

  it('dismisses toasts by id', () => {
    const fb = useFeedbackStore()
    fb.warn('one')
    const id = fb.toasts[0].id
    fb.dismiss(id)
    expect(fb.toasts).toHaveLength(0)
  })

  it('confirm() resolves with user choice', async () => {
    const fb = useFeedbackStore()
    const p = fb.confirm({ title: 't', message: 'm' })
    expect(fb.pendingConfirm).not.toBeNull()
    fb.pendingConfirm.resolve(true)
    await expect(p).resolves.toBe(true)
    expect(fb.pendingConfirm).toBeNull()
  })
})
