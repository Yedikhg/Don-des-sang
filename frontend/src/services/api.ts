const API = import.meta.env.VITE_API_URL ?? '/api/v1'
const AI  = import.meta.env.VITE_AI_URL  ?? '/ai'
import { getSessionToken } from './session'

export class ApiError extends Error {
  readonly status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function req<T>(url: string, opts: RequestInit = {}, authenticated = true): Promise<T> {
  const headers = new Headers(opts.headers)
  const isFormDataBody = typeof FormData !== 'undefined' && opts.body instanceof FormData
  if (!isFormDataBody && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json')
  const token = authenticated ? getSessionToken() : null
  if (token) headers.set('Authorization', `Bearer ${token}`)
  const res = await fetch(url, { ...opts, headers, cache: 'no-store' })
  const contentType = res.headers.get('content-type') ?? ''
  let json: unknown = null
  if (contentType.includes('application/json')) {
    try {
      json = await res.json()
    } catch {
      throw new ApiError(res.status, 'Réponse JSON invalide')
    }
  }
  if (!res.ok) {
    const details = json && typeof json === 'object' ? json as Record<string, unknown> : {}
    const message = details.error ?? details.message
    throw new ApiError(res.status, typeof message === 'string' ? message : `HTTP ${res.status}`)
  }
  if (json === null) throw new ApiError(res.status, 'Réponse JSON manquante')
  return json as T
}

// ── Auth ──────────────────────────────────────────────────────────────────────
export interface RegisterDonorPayload {
  email: string; password: string
  first_name: string; last_name: string; phone: string
  blood_type: string; latitude: number; longitude: number
}

export interface RegisterHospitalPayload {
  email: string; password: string; hospital_name: string
  first_name: string; last_name: string
  phone: string; latitude: number; longitude: number
  license: File | null
}

export interface LoginPayload { email: string; password: string }

export interface AuthResponse {
  token: string
  user: {
    id: string; email: string; role: 'donor' | 'hospital' | 'admin'
    first_name: string; last_name: string
    phone: string; blood_type?: string
    latitude: number; longitude: number
    status: string; donation_count: number
  }
}

export function isValidRegistrationEmail(email: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim())
}

export function isValidRegistrationPassword(password: string): boolean {
  const size = new TextEncoder().encode(password).length
  return size >= 8 && size <= 72
}

export function isValidCoordinates(latitude: number, longitude: number): boolean {
  return Number.isFinite(latitude) && Math.abs(latitude) <= 90
    && Number.isFinite(longitude) && Math.abs(longitude) <= 180
}

function validateRegistration(p: { email: string; password: string; latitude: number; longitude: number }) {
  if (!isValidRegistrationEmail(p.email)) throw new Error('Adresse e-mail invalide')
  if (!isValidRegistrationPassword(p.password)) throw new Error('Le mot de passe doit contenir entre 8 et 72 octets')
  if (!isValidCoordinates(p.latitude, p.longitude)) throw new Error('Coordonnées invalides')
}

export const auth = {
  registerDonor: async (p: RegisterDonorPayload) => {
    validateRegistration(p)
    return req<{ data: AuthResponse }>(`${API}/auth/register`, {
      method: 'POST',
      body: JSON.stringify({ ...p, email: p.email.trim(), role: 'donor' }),
    }, false)
  },

  registerHospital: async (p: RegisterHospitalPayload) => {
    validateRegistration(p)
    const fd = new FormData()
    fd.append('email', p.email.trim())
    fd.append('password', p.password)
    fd.append('role', 'hospital')
    fd.append('first_name', p.first_name)
    fd.append('last_name', p.last_name)
    fd.append('phone', p.phone)
    fd.append('latitude', String(p.latitude))
    fd.append('longitude', String(p.longitude))
    fd.append('hospital_name', p.hospital_name)
    if (p.license) fd.append('license', p.license)
    return req<{ data: AuthResponse }>(`${API}/auth/register`, {
      method: 'POST',
      body: fd,
    }, false)
  },

  login: (p: LoginPayload) =>
    req<{ data: AuthResponse }>(`${API}/auth/login`, {
      method: 'POST', body: JSON.stringify(p),
    }, false),

  me: () => req<{ data: AuthResponse['user'] }>(`${API}/auth/me`),
}

// ── Donor ─────────────────────────────────────────────────────────────────────
export interface DonorStats {
  donation_count: number
  lives_impacted: number
  alerts_received: number
  responses_accepted: number
  responses_declined: number
  completed_donations: number
  impact_score: number
  last_donation_at: string | null
  next_eligible_at: string | null
  rank_label: string | null
}

export interface DonorAlert {
  id: string
  hospital_name: string
  blood_type: string
  quantity_units: number
  distance_km: number
  emergency_level: string
  video_url?: string
  message?: string
  created_at: string
}

export interface DonorAlertDetail {
  id: string
  hospital_name: string
  blood_type: string
  units_needed: number
  emergency_level: string
  /** Destination (hôpital) — toujours renseigné après normalisation API. */
  latitude: number
  longitude: number
  distance_km: number
  contact_phone: string
  created_at: string
  expires_at: string
  message?: string
  video_url?: string
}

/** Backend GET /donors/alerts/:id utilise hospital_lat / hospital_lng / quantity_units / hospital_phone. */
export function normalizeDonorAlertDetail(raw: unknown): DonorAlertDetail {
  if (!raw || typeof raw !== 'object') throw new Error("Alerte invalide")
  const r = raw as Record<string, unknown>
  const lat = Number(r.latitude ?? r.hospital_lat ?? NaN)
  const lng = Number(r.longitude ?? r.hospital_lng ?? NaN)
  const units = Number(r.units_needed ?? r.quantity_units)
  const dist = Number(r.distance_km)
  const created = typeof r.created_at === 'string' ? r.created_at : ''
  const expiresRaw = typeof r.expires_at === 'string' ? r.expires_at : ''
  const phone =
    typeof r.contact_phone === 'string'
      ? r.contact_phone
      : typeof r.hospital_phone === 'string'
        ? r.hospital_phone
        : ''
  const emergency =
    typeof r.emergency_level === 'string' && r.emergency_level
      ? r.emergency_level
      : 'high'
  const video = typeof r.video_url === 'string' ? r.video_url : undefined

  if (!Number.isFinite(lat) || !Number.isFinite(lng) || Math.abs(lat) > 90 || Math.abs(lng) > 180) {
    throw new Error("Coordonnées de l'hôpital manquantes ou invalides")
  }

  if (!expiresRaw || !Number.isFinite(Date.parse(expiresRaw))) {
    throw new Error("Date d’expiration indisponible ou invalide")
  }
  const expiresAt = expiresRaw

  return {
    id: String(r.id ?? ''),
    hospital_name: String(r.hospital_name ?? ''),
    blood_type: String(r.blood_type ?? ''),
    units_needed: Number.isFinite(units) && units > 0 ? units : 1,
    emergency_level: emergency,
    latitude: lat,
    longitude: lng,
    distance_km: Number.isFinite(dist) ? dist : 0,
    contact_phone: phone,
    created_at: created || new Date().toISOString(),
    expires_at: expiresAt,
    ...(typeof r.message==='string' && r.message ? {message:r.message} : {}),
    ...(video ? { video_url: video } : {}),
  }
}

// Only transport failures may use a matching, unexpired map snapshot.
// Server rejections (including 404/403) must never be bypassed by cache.
export function getOfflineCachedAlert(error: unknown, raw: string | null, alertId: string): DonorAlertDetail | null {
  if (!(error instanceof TypeError) || !raw) return null
  try {
    const parsed = JSON.parse(raw) as { alert_id?: string; cached_alert?: unknown }
    if (parsed.alert_id !== alertId) return null
    const detail = normalizeDonorAlertDetail(parsed.cached_alert)
    return detail.id === alertId && Date.parse(detail.expires_at) > Date.now() ? detail : null
  } catch {
    return null
  }
}

export interface DonorHistoryItem {
  id?: string
  alert_id?: string
  hospital_name?: string
  blood_type?: string
  status?: string
  response_status?: string
  emergency_level?: string
  units_needed?: number
  distance_km?: number
  responded_at?: string
  updated_at?: string
  created_at?: string
  completed_at?: string
}

export interface ActiveDonorResponse {
  alert_id: string
  response_id: string
  confirmation_code: string
  status: string
  expires_at: string
  hospital_name: string
}

export const donor = {
  activeResponse: () => req<{data: ActiveDonorResponse | null}>(`${API}/donors/active-response`),

  setStatus: (status: 'available' | 'unavailable' | 'busy') =>
    req<{ message: string }>(`${API}/donors/status`, {
      method: 'PATCH', body: JSON.stringify({ status }),
    }),

  updateLocation: (latitude: number, longitude: number) =>
    req<{ message: string }>(`${API}/donors/location`, {
      method: 'PATCH',
      body: JSON.stringify({ latitude, longitude }),
    }),

  nearbyAlerts: () =>
    req<{ data: DonorAlert[] }>(`${API}/donors/nearby-alerts`),

  getAlert: async (id: string) => {
    const res = await req<{ data: unknown }>(`${API}/donors/alerts/${id}`)
    return normalizeDonorAlertDetail(res.data)
  },

  respond: (alert_id: string, accept: boolean) =>
    req<{ data: { message: string; response_id: string; confirmation_code: string; status: string } }>(`${API}/donors/respond`, {
      method: 'POST', body: JSON.stringify({ alert_id, accept }),
    }),

  history: () =>
    req<{ data: DonorHistoryItem[] }>(`${API}/donors/history`),

  stats: () =>
    req<{ data: DonorStats }>(`${API}/donors/stats`),
}

// ── Hospital ──────────────────────────────────────────────────────────────────
export type VerificationStatus = 'pending' | 'approved' | 'rejected' | 'revoked'
export type ReviewDecision = Exclude<VerificationStatus, 'pending'>
export interface HospitalVerification {
  id: string
  user_id: string
  hospital_name: string
  license_url: string
  created_at: string
  is_verified: boolean
  verification_status: VerificationStatus
  review_reason?: string | null
  verified_at?: string | null
  demo_mode?: boolean
  can_create_alert?: boolean
}

export interface AdminHospital extends HospitalVerification {
  email: string
  first_name: string
  last_name: string
  phone: string
}

export interface AdminStats {
  total_donors: number
  available_donors: number
  verified_hospitals: number
  total_alerts: number
  completed_alerts: number
  total_donations: number
  total_notified: number
  total_arrived: number
}
export interface AdminAlert {
  id: string
  blood_type: string
  quantity_units: number
  status: string
  created_at: string
  hospital_name: string
}

export const hospital = {
  verification: () => req<{ data: HospitalVerification }>(`${API}/hospitals/verification`),
  resubmitVerification: (license: File) => {const fd = new FormData(); fd.append('license',license); return req<{message:string}>(`${API}/hospitals/verification/resubmit`,{method:'POST',body:fd}) },

  cancelAlert: (id: string, reason: string) =>
    req<{ message: string }>(`${API}/hospitals/alerts/${encodeURIComponent(id)}/cancel`, { method: 'PATCH', body: JSON.stringify({ reason }) }),

  createAlert: (payload: { blood_type: string; quantity_units: number; expires_in_hours: number; message?: string; video?: File | null }) => {
    const fd = new FormData()
    fd.append('blood_type', payload.blood_type)
    fd.append('quantity_units', String(payload.quantity_units))
    fd.append('expires_in_hours', String(payload.expires_in_hours))
    if(payload.message) fd.append('message',payload.message)
    if (payload.video) fd.append('video', payload.video)
    return req<{ data: unknown }>(`${API}/hospitals/alerts`, {
      method: 'POST', body: fd,
    })
  },

  getAlerts: () =>
    req<{ data: unknown[] }>(`${API}/hospitals/alerts`),

  getAlertStatus: (id: string) =>
    req<{ data: unknown }>(`${API}/hospitals/alerts/${id}/status`),

  completeAlert: (id: string) =>
    req<{ message: string }>(`${API}/hospitals/alerts/${id}/complete`, {
      method: 'PATCH',
    }),

  verifyDonor: (payload: { alert_id: string; donor_id?: string; confirmation_code?: string }) =>
    req<{ message: string }>(`${API}/hospitals/verify-donor`, {
      method: 'POST', body: JSON.stringify(payload),
    }),

  stats: () =>
    req<{ data: unknown }>(`${API}/hospitals/stats`),
}

// ── Administration ─────────────────────────────────────────────────────────
// Resolve server-owned files strictly against the configured API. Never pass
// bearer tokens to arbitrary URLs, redirects, or content serving HTML.
async function downloadLicense(path: string): Promise<Blob> {
  const api = new URL(API, typeof window === 'undefined' ? 'http://localhost' : window.location.origin)
  const url = new URL(path, api.origin)
  const prefix = api.pathname.replace(/\/$/, '') + '/files/licenses/'
  const name = url.pathname.slice(prefix.length)
  if (url.origin !== api.origin || !['https:', 'http:'].includes(url.protocol) ||
      url.username || url.password || url.search || url.hash ||
      !url.pathname.startsWith(prefix) || !/^[A-Za-z0-9._-]+$/.test(name) ||
      name === '.' || name === '..') {
    throw new Error('URL de licence non autorisée')
  }
  const token = getSessionToken()
  if (!token) throw new ApiError(401, 'Session requise')
  const response = await fetch(url.toString(), {
    headers: { Authorization: `Bearer ${token}` },
    cache: 'no-store',
    redirect: 'error',
  })
  if (!response.ok) throw new ApiError(response.status, 'Impossible de télécharger la licence')
  const type = response.headers.get('content-type')?.split(';')[0]?.trim().toLowerCase()
  if (!type || !['application/pdf', 'image/jpeg', 'image/png'].includes(type)) {
    throw new Error('Format de document non autorisé')
  }
  return response.blob()
}

export const admin = {
  hospitals: () => req<{ data: AdminHospital[] }>(`${API}/admin/hospitals`),
  stats: () => req<{ data: AdminStats }>(`${API}/admin/stats`),
  alerts: () => req<{ data: AdminAlert[] }>(`${API}/admin/alerts`),
  reviewHospital: async (id: string, decision: ReviewDecision, reason: string) => {
    if (decision !== 'approved' && !reason.trim()) throw new Error('Motif obligatoire')
    return req<{ message: string }>(`${API}/admin/hospitals/${encodeURIComponent(id)}/review`, {
      method: 'PATCH', body: JSON.stringify({decision, reason: reason.trim()}),
    })
  },
  downloadLicense,
}

// ── AI Service ────────────────────────────────────────────────────────────────
export interface ChatMessage { role: 'user' | 'assistant'; content: string }

export const ai = {
  chat: async (message: string, history: ChatMessage[]) => {
    if (!message.trim() || message.length > 2000) throw new Error('Message vide ou trop long (2000 caractères maximum)')
    const result = await req<unknown>(`${AI}/chat`, {
      method: 'POST',
      body: JSON.stringify({ message, history: history.slice(-40).map(item => ({ role: item.role, content: item.content.slice(0, 2000) })) }),
    }, false)
    if (!result || typeof result !== 'object' || !('reply' in result) || typeof result.reply !== 'string' || !result.reply.trim()) {
      throw new Error('Réponse de l’assistant invalide')
    }
    return { reply: result.reply, eligible: null }
  },
}
