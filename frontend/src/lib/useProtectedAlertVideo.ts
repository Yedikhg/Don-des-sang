import { useEffect, useState } from 'react'
import { getSessionToken } from '../services/session'
import { protectedAlertVideoUrl } from './protectedAlertVideo'

const API = import.meta.env.VITE_API_URL ?? '/api/v1'

/** Fetch only same-API protected alert videos. Revoke blobs on URL changes/unmount. */
export function useProtectedAlertVideo(value: string | undefined): string | undefined {
  const [loaded, setLoaded] = useState<{ source: string; blobUrl: string }>()
  useEffect(() => {
    if (!value) return
    const url = protectedAlertVideoUrl(value, API)
    const token = getSessionToken()
    if (!url || !token) return
    const controller = new AbortController()
    let objectUrl: string | undefined
    void fetch(url, {
      headers: { Authorization: `Bearer ${token}` },
      signal: controller.signal,
      redirect: 'error',
      cache: 'no-store',
    }).then(async response => {
      if (!response.ok || !response.headers.get('content-type')?.startsWith('video/')) return
      const blob = await response.blob()
      if (controller.signal.aborted) return
      objectUrl = URL.createObjectURL(blob)
      setLoaded({ source: value, blobUrl: objectUrl })
    }).catch(() => { /* Never fall back to an unauthenticated or external URL. */ })
    return () => {
      controller.abort()
      if (objectUrl) URL.revokeObjectURL(objectUrl)
    }
  }, [value])
  return loaded?.source === value ? loaded?.blobUrl : undefined
}
