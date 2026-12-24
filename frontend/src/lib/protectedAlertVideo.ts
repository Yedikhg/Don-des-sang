/** Never attach a bearer token to a URL outside the configured alert-video endpoint. */
export function protectedAlertVideoUrl(value: string, apiBase: string, pageOrigin = globalThis.location?.origin): string | null {
  try {
    const base = new URL(apiBase, pageOrigin)
    const pathPrefix = base.pathname.replace(/\/$/, '') + '/files/alert-videos/'
    const url = new URL(value, base.origin)
    if (url.origin !== base.origin || !['https:', 'http:'].includes(url.protocol)
      || url.username || url.password || url.search || url.hash || !url.pathname.startsWith(pathPrefix)
      || !/^[A-Za-z0-9][A-Za-z0-9_.-]*$/.test(url.pathname.slice(pathPrefix.length))) return null
    return url.href
  } catch {
    return null
  }
}
