import type { ActiveDonorResponse } from '../services/api'

export function activeMatches(response: ActiveDonorResponse | null, alertId: string, now = Date.now()): boolean {
  return Boolean(response && response.alert_id === alertId
    && (response.status === 'accepted' || response.status === 'en_route')
    && Date.parse(response.expires_at) > now)
}

export interface PollVisibility {
  readonly visibilityState: string
  addEventListener(type: 'visibilitychange', listener: () => void): void
  removeEventListener(type: 'visibilitychange', listener: () => void): void
}

/** Foreground-only, non-overlapping polling. Cleanup aborts outstanding requests when supported. */
export function visiblePolling(
  refresh: (signal: AbortSignal) => Promise<unknown>,
  visibility: PollVisibility = document,
  interval = 30_000,
): () => void {
  let stopped = false
  let pending: AbortController | null = null
  const check = () => {
    if (stopped || pending || visibility.visibilityState !== 'visible') return
    const controller = new AbortController()
    pending = controller
    void Promise.resolve(refresh(controller.signal))
      .catch(() => { /* the caller chooses how to show errors */ })
      .finally(() => { if (pending === controller) pending = null })
  }
  const onVisibility = () => {
    if (visibility.visibilityState === 'visible') check()
    else {
      pending?.abort()
      pending = null
    }
  }
  visibility.addEventListener('visibilitychange', onVisibility)
  const timer = setInterval(check, interval)
  check()
  return () => {
    stopped = true
    pending?.abort()
    clearInterval(timer)
    visibility.removeEventListener('visibilitychange', onVisibility)
  }
}
