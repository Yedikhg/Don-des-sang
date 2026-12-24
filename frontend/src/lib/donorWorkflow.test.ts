import { describe, expect, it, vi, afterEach } from 'vitest'
import { activeMatches, visiblePolling, type PollVisibility } from './donorWorkflow'

afterEach(() => vi.useRealTimers())

describe('active participation', () => {
  const now = Date.UTC(2027, 0, 1)
  const active = {
    alert_id: 'alert-a', response_id: 'response-1', confirmation_code: 'CODE1',
    status: 'en_route', expires_at: new Date(now + 60_000).toISOString(), hospital_name: 'Demo',
  }
  it('uses the server response only for a valid, matching, unexpired participation', () => {
    expect(activeMatches(active, 'alert-a', now)).toBe(true)
    expect(activeMatches(active, 'alert-b', now)).toBe(false)
    expect(activeMatches(null, 'alert-a', now)).toBe(false)
    expect(activeMatches({...active, status: 'declined'}, 'alert-a', now)).toBe(false)
    expect(activeMatches({...active, status: 'completed'}, 'alert-a', now)).toBe(false)
    expect(activeMatches({...active, expires_at: 'invalid'}, 'alert-a', now)).toBe(false)
    expect(activeMatches(active, 'alert-a', now + 60_000)).toBe(false)
  })
})

function mockVisibility() {
  let state = 'visible'
  const listeners = new Set<() => void>()
  const visibility: PollVisibility = {
    get visibilityState() { return state },
    addEventListener: (_event, listener) => listeners.add(listener),
    removeEventListener: (_event, listener) => listeners.delete(listener),
  }
  return { visibility, set(next: string) {state = next; listeners.forEach(listener => listener())} }
}

describe('foreground polling', () => {
  it('refreshes immediately, every 30s while visible, and on visible return; stops after cleanup', async () => {
    vi.useFakeTimers()
    const browser = mockVisibility()
    const refresh = vi.fn(async () => {})
    const dispose = visiblePolling(refresh, browser.visibility)
    await vi.advanceTimersByTimeAsync(0)
    expect(refresh).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(refresh).toHaveBeenCalledTimes(2)
    browser.set('hidden')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(refresh).toHaveBeenCalledTimes(2)
    browser.set('visible')
    await vi.advanceTimersByTimeAsync(0)
    expect(refresh).toHaveBeenCalledTimes(3)
    dispose()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(refresh).toHaveBeenCalledTimes(3)
  })

  it('does not overlap slow requests', async () => {
    vi.useFakeTimers()
    const browser = mockVisibility()
    let resolve = () => {}
    const refresh = vi.fn(() => new Promise<void>(r => { resolve = r }))
    const dispose = visiblePolling(refresh, browser.visibility)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(refresh).toHaveBeenCalledTimes(1)
    resolve()
    await vi.advanceTimersByTimeAsync(30_000)
    expect(refresh).toHaveBeenCalledTimes(2)
    dispose()
    resolve()
  })
})

import { protectedAlertVideoUrl } from './protectedAlertVideo'

describe('protected alert video URLs', () => {
  const api = 'https://urgence-sang-api.onrender.com/api/v1'
  it('permits only alert video paths on the configured API, with no query or fragments', () => {
    expect(protectedAlertVideoUrl(api + '/files/alert-videos/demo.mp4', api)).toBe(api + '/files/alert-videos/demo.mp4')
    expect(protectedAlertVideoUrl('/api/v1/files/alert-videos/demo.mp4', api)).toBe(api + '/files/alert-videos/demo.mp4')
    expect(protectedAlertVideoUrl('https://external.invalid/api/v1/files/alert-videos/demo.mp4', api)).toBeNull()
    expect(protectedAlertVideoUrl(api + '/files/licenses/demo.pdf', api)).toBeNull()
    expect(protectedAlertVideoUrl(api + '/files/alert-videos/demo.mp4?token=abc', api)).toBeNull()
    expect(protectedAlertVideoUrl(api + '/files/alert-videos/../licenses/demo.pdf', api)).toBeNull()
  })
})
