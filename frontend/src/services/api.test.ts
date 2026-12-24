import { afterEach, describe, expect, it, vi } from 'vitest'
import { ai, auth, normalizeDonorAlertDetail } from './api'

afterEach(() => vi.unstubAllGlobals())

describe('API reliability', () => {
  it('does not accept a failed assistant HTTP response as a chat reply', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({error: 'invalide'}), {status: 400, headers: {'content-type':'application/json'}})))
    await expect(ai.chat('Bonjour', [])).rejects.toThrow('invalide')
  })

  it('does not send donor identity, medical data, or an overlong history to the demo assistant', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({reply: 'Bonjour', eligible: true}), {headers: {'content-type':'application/json'}}))
    vi.stubGlobal('fetch', fetchMock)
    const history = Array.from({length: 41}, (_, i) => ({role: 'user' as const, content: 'message ' + i}))
    const response = await Reflect.apply(ai.chat, null, ['Bonjour', history, 'private-name', 'A+'])
    const body = JSON.parse(fetchMock.mock.calls[0][1].body)
    expect(body.donor_name).toBeUndefined()
    expect(body.blood_type).toBeUndefined()
    expect(body.history).toHaveLength(40)
    expect(response).toEqual({reply: 'Bonjour', eligible: null})
  })

  it('uses a tab-scoped session token instead of a persistent local token', async () => {
    vi.stubGlobal('localStorage', {getItem: () => 'old-secret'})
    vi.stubGlobal('sessionStorage', {getItem: () => 'tab-secret'})
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({data: {}}), {headers: {'content-type':'application/json'}}))
    vi.stubGlobal('fetch', fetchMock)
    await auth.me()
    expect(new Headers(fetchMock.mock.calls[0][1].headers).get('authorization')).toBe('Bearer tab-secret')
  })

  it('never sends bearer credentials with public auth requests', async () => {
    vi.stubGlobal('localStorage', {getItem: () => 'old-secret'})
    vi.stubGlobal('sessionStorage', {getItem: () => 'tab-secret'})
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({data: {}}), {headers: {'content-type':'application/json'}}))
    vi.stubGlobal('fetch', fetchMock)
    await auth.login({email:'fake@example.invalid', password:'fictional'})
    expect(new Headers(fetchMock.mock.calls[0][1].headers).has('authorization')).toBe(false)
  })

  it('rejects undefined or impossible alert coordinates', () => {
    expect(() => normalizeDonorAlertDetail(null)).toThrow()
    expect(() => normalizeDonorAlertDetail({latitude: 91, longitude: 181})).toThrow(/Coordonnées/)
  })

  it('does not synthesize a fresh expiry for an unknown alert expiry', () => {
    expect(() => normalizeDonorAlertDetail({latitude: -1.6, longitude: 29.2})).toThrow()
  })
})

describe('cached demo navigation', () => {
  const cached = JSON.stringify({alert_id: 'demo-alert', cached_alert: { id: 'demo-alert', latitude: -1.6, longitude: 29.2, expires_at: '2099-01-01T00:00:00Z' }})
  it('never revives an alert rejected by the API as missing or forbidden', async () => {
    const { getOfflineCachedAlert, ApiError } = await import('./api')
    expect(getOfflineCachedAlert(new ApiError(404,'missing'), cached, 'demo-alert')).toBeNull()
    expect(getOfflineCachedAlert(new ApiError(403,'forbidden'), cached, 'demo-alert')).toBeNull()
  })
  it('only allows matching unexpired cached alerts on transport failure', async () => {
    const { getOfflineCachedAlert } = await import('./api')
    expect(getOfflineCachedAlert(new TypeError('network unavailable'), cached, 'demo-alert')?.id).toBe('demo-alert')
    expect(getOfflineCachedAlert(new TypeError('network unavailable'), cached, 'different-alert')).toBeNull()
    expect(getOfflineCachedAlert(new TypeError('network unavailable'), cached.replace('2099','2000'), 'demo-alert')).toBeNull()
    expect(getOfflineCachedAlert(new TypeError('network unavailable'), '<bad>', 'demo-alert')).toBeNull()
  })
})

describe('registration must reject invalid data before making a request', () => {
  const base = {email: 'fake@example.invalid', password: 'DemoPassword!', first_name: 'Fictif', last_name: 'Fictif', phone: '000000000', blood_type:'O+', latitude:-1.6, longitude:29.2}
  it.each([
    {password:'1234567'},
    {password:'é'.repeat(37)},
    {email:'not-an-address'},
    {latitude:91},
    {longitude:NaN},
  ])('rejects invalid registration fields (%j)', async changes => {
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({data: {}}), {headers:{'content-type':'application/json'}}))
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('sessionStorage',{getItem: () => null})
    await expect(auth.registerDonor({...base,...changes})).rejects.toThrow()
    expect(fetchMock).not.toHaveBeenCalled()
  })
})

describe('admin verification transport', () => {
  it('only downloads protected license files from the configured API and transmits token as header', async () => {
    const { admin } = await import('./api')
    const fetchMock = vi.fn().mockResolvedValue(new Response('%PDF-1.7', { headers: {'content-type':'application/pdf'} }))
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('sessionStorage', {getItem: () => 'admin-test-token'})
    const blob = await admin.downloadLicense('http://localhost/api/v1/files/licenses/demo.pdf')
    expect(blob.type).toBe('application/pdf')
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('http://localhost/api/v1/files/licenses/demo.pdf')
    expect(new Headers(init.headers).get('authorization')).toBe('Bearer admin-test-token')
    expect(init.redirect).toBe('error')
    expect(init.cache).toBe('no-store')
  })

  it.each([
    'https://external.invalid/api/v1/files/licenses/demo.pdf',
    'http://localhost/api/v1/alerts/demo.pdf',
    'http://localhost/api/v1/files/licenses/../alerts/demo.pdf',
    'http://localhost/api/v1/files/licenses/demo.pdf?token=secret',
    'http://localhost/api/v1/files/licenses/demo.pdf#fragment',
    'http://localhost/api/v1/files/licenses/%2fadmin.pdf',
  ])('refuses unsafe license URL %s without attempting fetch', async url => {
    const { admin } = await import('./api')
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('sessionStorage', {getItem: () => 'admin-test-token'})
    await expect(admin.downloadLicense(url)).rejects.toThrow()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('refuses unsafe downloaded document MIME types', async () => {
    const { admin } = await import('./api')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('<script>void 0</script>', {headers: {'content-type':'text/html'}})))
    vi.stubGlobal('sessionStorage', {getItem: () => 'admin-test-token'})
    await expect(admin.downloadLicense('http://localhost/api/v1/files/licenses/demo.pdf')).rejects.toThrow()
  })

  it('sends hospital review decision and reason to the authenticated review endpoint', async () => {
    const { admin } = await import('./api')
    const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({message:'ok'}), {headers: {'content-type':'application/json'}}))
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('sessionStorage', {getItem: () => 'admin-test-token'})
    await admin.reviewHospital('review-id', 'rejected', 'Document fictif incomplet')
    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/admin/hospitals/review-id/review')
    expect(fetchMock.mock.calls[0][1].method).toBe('PATCH')
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({decision:'rejected', reason:'Document fictif incomplet'})
    expect(new Headers(fetchMock.mock.calls[0][1].headers).get('authorization')).toBe('Bearer admin-test-token')
  })
})
