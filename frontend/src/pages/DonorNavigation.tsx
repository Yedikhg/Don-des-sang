import { useEffect, useMemo, useState, useCallback, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { useParams, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { donor as donorApi, type DonorAlertDetail } from '../services/api'
import ConfirmationQr from '../components/ConfirmationQr'
import ProtectedAlertVideo from '../components/ProtectedAlertVideo'
import { activeMatches, visiblePolling } from '../lib/donorWorkflow'
import {
  ArrowLeft,
  MapPin,
  Navigation,
  Phone,
  Clock,
  Droplets,
  CheckCircle,
  LocateFixed,
} from 'lucide-react'
import { MapContainer, TileLayer, Marker, Popup, Polyline, CircleMarker, useMap } from 'react-leaflet'
import L from 'leaflet'
import { fetchOsrmDrivingRoute, straightLineRoute, type RouteLatLng } from '../lib/routing'
import { pushDonorGpsToServer } from '../lib/donorLocationSync'

const hospitalNavIcon = L.divIcon({
  className: 'donor-nav-hospital-icon',
  html: '<div style="background:#dc2626;width:16px;height:16px;border-radius:9999px;border:3px solid #fff;box-shadow:0 0 0 2px #dc2626;"></div>',
  iconSize: [22, 22],
  iconAnchor: [11, 11],
})

function NavigationMapFitBounds({ points }: { points: RouteLatLng[] }) {
  const map = useMap()

  useEffect(() => {
    const valid = points.filter(
      (p) => Number.isFinite(p[0]) && Number.isFinite(p[1]) && !(p[0] === 0 && p[1] === 0),
    )
    if (valid.length === 0) return

    const b = L.latLngBounds(valid)
    if (!b.isValid()) return

    if (valid.length === 1) {
      map.setView(valid[0], 14, { animate: false })
      return
    }
    map.fitBounds(b, { padding: [44, 44], maxZoom: 16, animate: false })
  }, [map, points])

  return null
}

type RouteMode = 'osrm' | 'straight' | 'none'

export default function DonorNavigation() {
  const { t } = useTranslation()
  const { alertId } = useParams<{ alertId: string }>()
  const navigate = useNavigate()
  const [alert, setAlert] = useState<DonorAlertDetail | null>(null)
  const [loading, setLoading] = useState(true)
  const [userLocation, setUserLocation] = useState<{ lat: number; lng: number } | null>(null)
  const [geoDenied, setGeoDenied] = useState(false)
  const [confirmationCode, setConfirmationCode] = useState<string | null>(null)
  const [routeLine, setRouteLine] = useState<RouteLatLng[]>([])
  const [routeMode, setRouteMode] = useState<RouteMode>('none')
  const [routeLoading, setRouteLoading] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const mutation = useRef(false)

  const loadAlert = useCallback(async (signal: AbortSignal) => {
    if (!alertId || mutation.current) return
    try {
      const participation = await donorApi.activeResponse()
      if (signal.aborted || mutation.current) return
      if (!activeMatches(participation.data, alertId)) {
        setAlert(null)
        setConfirmationCode(null)
        toast.info(t('donor_dashboard.participation_ended', { defaultValue: 'Cette participation est terminée ou inactive' }))
        navigate('/donor/dashboard', { replace: true })
        return
      }
      const data = await donorApi.getAlert(alertId)
      if (signal.aborted || mutation.current) return
      setAlert(old => old && JSON.stringify(old) === JSON.stringify(data) ? old : data)
      setConfirmationCode(participation.data?.confirmation_code ?? null)
    } catch (err: unknown) {
      if (signal.aborted || mutation.current) return
      // On network or API failure, never present a possibly expired/revoked confirmation.
      setAlert(null)
      setConfirmationCode(null)
      toast.error(err instanceof Error ? err.message : 'Erreur de chargement')
    } finally {
      if (!signal.aborted) setLoading(false)
    }
  }, [alertId, t, navigate])

  useEffect(() => {
    setLoading(true)
    return visiblePolling(loadAlert)
  }, [loadAlert])

  async function abandonParticipation() {
    if (!alertId || mutation.current) return
    mutation.current = true
    setSubmitting(true)
    try {
      await donorApi.respond(alertId, false)
      setAlert(null)
      setConfirmationCode(null)
      toast.success(t('donor_dashboard.participation_ended', { defaultValue: 'Participation terminée' }))
      navigate('/donor/dashboard', { replace: true })
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Impossible d’abandonner cette participation')
    } finally {
      mutation.current = false
      setSubmitting(false)
    }
  }

  // First fix: send GPS once when opening navigation so the hospital map updates immediately.
  useEffect(() => {
    if (!alert || Date.parse(alert.expires_at) <= Date.now() || !navigator.geolocation) return
    let cancelled = false
    navigator.geolocation.getCurrentPosition(
      (pos) => {
        if (!cancelled) void pushDonorGpsToServer(pos.coords.latitude, pos.coords.longitude, { force: true })
      },
      () => {},
      { enableHighAccuracy: true, maximumAge: 5000, timeout: 20000 },
    )
    return () => { cancelled = true }
  }, [alert])

  useEffect(() => {
    if (!alert || Date.parse(alert.expires_at) <= Date.now()) return
    if (!navigator.geolocation) {
      setGeoDenied(true)
      return
    }
    const watchId = navigator.geolocation.watchPosition(
      (position) => {
        const lat = position.coords.latitude
        const lng = position.coords.longitude
        setUserLocation({ lat, lng })
        setGeoDenied(false)
        void pushDonorGpsToServer(lat, lng)
      },
      () => {
        setGeoDenied(true)
      },
      { enableHighAccuracy: true, maximumAge: 8000, timeout: 20000 },
    )
    return () => navigator.geolocation.clearWatch(watchId)
  }, [alert])

  useEffect(() => {
    if (
      !alert ||
      !userLocation ||
      !Number.isFinite(alert.latitude) ||
      !Number.isFinite(alert.longitude)
    ) {
      setRouteLine([])
      setRouteMode('none')
      return
    }

    let cancelled = false
    setRouteLoading(true)

    const run = async () => {
      const dest = { lat: alert.latitude, lng: alert.longitude }
      try {
        const pts = await fetchOsrmDrivingRoute(userLocation, dest)
        if (!cancelled && pts.length >= 2) {
          setRouteLine(pts)
          setRouteMode('osrm')
        }
      } catch {
        if (!cancelled) {
          setRouteLine(straightLineRoute(userLocation, dest))
          setRouteMode('straight')
        }
      } finally {
        if (!cancelled) setRouteLoading(false)
      }
    }

    void run()
    return () => {
      cancelled = true
    }
  }, [alert, userLocation])

  const fitPoints = useMemo((): RouteLatLng[] => {
    if (routeLine.length >= 2) return routeLine
    if (!alert || !Number.isFinite(alert.latitude) || !Number.isFinite(alert.longitude)) return []
    const pts: RouteLatLng[] = [[alert.latitude, alert.longitude]]
    if (
      userLocation &&
      Number.isFinite(userLocation.lat) &&
      Number.isFinite(userLocation.lng)
    ) {
      pts.unshift([userLocation.lat, userLocation.lng])
    }
    return pts
  }, [routeLine, alert, userLocation])

  const mapCenter = useMemo((): RouteLatLng => {
    if (alert && Number.isFinite(alert.latitude) && Number.isFinite(alert.longitude)) {
      return [alert.latitude, alert.longitude]
    }
    return [33.589886, -7.603869]
  }, [alert])

  const refreshLocation = () => {
    if (!navigator.geolocation) return
    navigator.geolocation.getCurrentPosition(
      (position) => {
        setUserLocation({
          lat: position.coords.latitude,
          lng: position.coords.longitude,
        })
        toast.success(t('donor_navigation.location_updated'))
      },
      () => toast.error(t('donor_navigation.location_unavailable')),
      { enableHighAccuracy: true, timeout: 15000 },
    )
  }

  const openGoogleMaps = () => {
    if (!alert) return
    if (userLocation) {
      const url = `https://www.google.com/maps/dir/${userLocation.lat},${userLocation.lng}/${alert.latitude},${alert.longitude}`
      window.open(url, '_blank')
      return
    }
    const url = `https://www.google.com/maps/dir/?api=1&destination=${alert.latitude},${alert.longitude}&travelmode=driving`
    window.open(url, '_blank')
  }

  const openWaze = () => {
    if (!alert) return
    const url = `https://waze.com/ul?ll=${alert.latitude},${alert.longitude}&navigate=yes`
    window.open(url, '_blank')
  }

  if (loading) {
    return (
      <div className="flex h-screen items-center justify-center bg-gray-50">
        <div className="text-center">
          <div className="w-16 h-16 border-4 border-red-600 border-t-transparent rounded-full animate-spin mx-auto mb-4" />
          <p className="text-gray-600">{t('donor_navigation.loading_details')}</p>
        </div>
      </div>
    )
  }

  if (!alert) {
    return (
      <div className="flex h-screen items-center justify-center bg-gray-50">
        <div className="text-center">
          <p className="text-gray-600">{t('donor_navigation.alert_not_found')}</p>
          <button
            onClick={() => navigate('/donor/nearby-alerts')}
            className="mt-4 px-4 py-2 bg-red-600 text-white rounded-lg"
          >
            {t('donor_navigation.back_to_alerts')}
          </button>
        </div>
      </div>
    )
  }

  return (
    <div className="min-h-screen bg-gray-50">
      <div className="bg-white border-b border-gray-200 px-6 py-4">
        <div className="flex items-center justify-between">
          <button
            onClick={() => navigate('/donor/nearby-alerts')}
            className="flex items-center gap-2 text-gray-600 hover:text-gray-900 transition-colors"
          >
            <ArrowLeft className="w-5 h-5" />
            Retour
          </button>
          <h1 className="text-lg font-bold text-gray-900">Navigation vers l'hôpital</h1>
          <div className="w-20" />
        </div>
      </div>

      <div className="max-w-4xl mx-auto p-6">
        <div className="bg-white rounded-lg border border-gray-200 p-6 mb-6">
          <div className="flex items-start justify-between mb-4">
            <div>
              <h2 className="text-xl font-bold text-gray-900">{alert.hospital_name}</h2>
              <div className="flex items-center gap-3 mt-2">
                <span className="inline-flex items-center gap-1 px-3 py-1 bg-red-50 text-red-700 text-sm font-semibold rounded-full">
                  <Droplets className="w-4 h-4" />
                  {alert.blood_type}
                </span>
                <span className="text-sm text-gray-600">{alert.units_needed} {t('donor_navigation.pouches_needed')}</span>
              </div>
            </div>
            <div className="text-right">
              <div className="flex items-center gap-1 text-blue-600 font-semibold">
                <MapPin className="w-4 h-4" />
                {alert.distance_km.toFixed(1)} km
              </div>
              <div className="flex items-center gap-1 text-gray-500 text-sm mt-1">
                <Clock className="w-3 h-3" />
                {new Date(alert.created_at).toLocaleTimeString('fr-FR', {
                  hour: '2-digit',
                  minute: '2-digit',
                })}
              </div>
            </div>
          </div>

          <div className="bg-emerald-50 border border-emerald-200 rounded-lg p-4">
            <div className="flex items-center gap-2 text-emerald-700 font-semibold mb-2">
              <CheckCircle className="w-5 h-5" />
              {t('donor_navigation.response_accepted')}
            </div>
            <p className="text-emerald-600 text-sm">
              {t('donor_navigation.accepted_desc')}
            </p>
            {confirmationCode ? (
              <div className="mt-3 pt-3 border-t border-emerald-200">
                <p className="text-xs text-emerald-700 uppercase tracking-wider">{t('donor_navigation.confirmation_code')}</p>
                <p className="text-xl font-black tracking-wider text-emerald-700">{confirmationCode}</p>
                <p className="text-xs text-emerald-600">{t('donor_navigation.present_code')}</p>
                <ConfirmationQr code={confirmationCode} />
              </div>
            ) : null}
            <button type="button" onClick={() => void abandonParticipation()} disabled={submitting}
              className="mt-3 inline-flex items-center gap-1.5 rounded-lg border border-gray-200 bg-white px-3 py-1.5 text-xs font-semibold text-gray-800 hover:bg-gray-50">
                {t('donor_dashboard.abandon_participation', { defaultValue: 'Abandonner la participation' })}
            </button>
          </div>

          {alert.video_url ? (
            <div className="mt-4">
              <ProtectedAlertVideo src={alert.video_url} className="w-full rounded-lg max-h-[300px]" />
            </div>
          ) : null}
        </div>

        <div className="bg-white rounded-lg border border-gray-200 p-6 mb-6">
          <h3 className="text-lg font-bold text-gray-900 mb-4">{t('donor_navigation.map_route')}</h3>
          <p className="text-sm text-gray-600 mb-3">
            {t('donor_navigation.map_desc')}
          </p>
          {!Number.isFinite(alert.latitude) || !Number.isFinite(alert.longitude) ? (
            <div className="rounded-xl border border-amber-200 bg-amber-50 p-4 text-sm text-amber-900">
              {t('donor_navigation.no_coords')}
            </div>
          ) : (
          <div className="overflow-hidden rounded-xl border border-gray-200 h-[min(420px,70vh)] min-h-[280px] relative z-0">
            <MapContainer center={mapCenter} zoom={13} zoomAnimation={false} scrollWheelZoom className="h-full w-full">
              <TileLayer
                attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a>'
                url="https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png"
              />
              <NavigationMapFitBounds points={fitPoints} />

              <Marker position={[alert.latitude, alert.longitude]} icon={hospitalNavIcon}>
                <Popup>
                  <span className="font-semibold">{alert.hospital_name}</span>
                  <br />
                  {t('donor_navigation.destination')}
                </Popup>
              </Marker>

              {userLocation &&
                Number.isFinite(userLocation.lat) &&
                Number.isFinite(userLocation.lng) && (
                <CircleMarker
                  center={[userLocation.lat, userLocation.lng]}
                  radius={9}
                  pathOptions={{
                    color: '#1d4ed8',
                    fillColor: '#3b82f6',
                    fillOpacity: 0.85,
                    weight: 2,
                  }}
                >
                  <Popup>{t('donor_navigation.you_are_here')}</Popup>
                </CircleMarker>
              )}

              {routeLine.length >= 2 && (
                <Polyline
                  positions={routeLine}
                  pathOptions={{
                    color: routeMode === 'osrm' ? '#2563eb' : '#64748b',
                    weight: routeMode === 'osrm' ? 5 : 3,
                    opacity: 0.88,
                    dashArray: routeMode === 'straight' ? '10 8' : undefined,
                  }}
                />
              )}
            </MapContainer>
          </div>
          )}

          <div className="mt-3 flex flex-wrap items-center justify-between gap-2 text-xs text-gray-600">
            <div>
              {routeLoading && userLocation ? (
                <span>{t('donor_navigation.calculating_route')}</span>
              ) : routeMode === 'osrm' ? (
                <span className="text-blue-700 font-medium">{t('donor_navigation.driving_route')}</span>
              ) : routeMode === 'straight' && userLocation ? (
                <span className="text-slate-600">
                  {t('donor_navigation.direct_line')}
                </span>
              ) : !userLocation ? (
                <span className={geoDenied ? 'text-amber-700' : ''}>
                  {geoDenied
                    ? t('donor_navigation.geo_denied')
                    : t('donor_navigation.finding_location')}
                </span>
              ) : (
                <span>{t('donor_navigation.ready')}</span>
              )}
            </div>
            <button
              type="button"
              onClick={refreshLocation}
              className="inline-flex items-center gap-1.5 rounded-lg border border-gray-200 bg-white px-3 py-1.5 text-xs font-semibold text-gray-800 hover:bg-gray-50"
            >
              <LocateFixed className="h-3.5 w-3.5" />
              {t('donor_navigation.refresh_location')}
            </button>
          </div>
        </div>

        <div className="bg-white rounded-lg border border-gray-200 p-6 mb-6">
          <h3 className="text-lg font-bold text-gray-900 mb-4">{t('donor_navigation.gps_apps')}</h3>
          <p className="text-sm text-gray-500 mb-4">
            {t('donor_navigation.gps_apps_desc')}
          </p>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <button
              onClick={openGoogleMaps}
              className="flex items-center gap-3 p-4 border border-gray-200 rounded-lg hover:bg-gray-50 transition-colors"
            >
              <div className="w-12 h-12 bg-blue-100 rounded-lg flex items-center justify-center">
                <Navigation className="w-6 h-6 text-blue-600" />
              </div>
              <div className="text-left">
                <p className="font-semibold text-gray-900">{t('donor_navigation.google_maps')}</p>
                <p className="text-sm text-gray-500">{t('donor_navigation.full_gps')}</p>
              </div>
            </button>

            <button
              onClick={openWaze}
              className="flex items-center gap-3 p-4 border border-gray-200 rounded-lg hover:bg-gray-50 transition-colors"
            >
              <div className="w-12 h-12 bg-purple-100 rounded-lg flex items-center justify-center">
                <Navigation className="w-6 h-6 text-purple-600" />
              </div>
              <div className="text-left">
                <p className="font-semibold text-gray-900">{t('donor_navigation.waze')}</p>
                <p className="text-sm text-gray-500">{t('donor_navigation.realtime_traffic')}</p>
              </div>
            </button>
          </div>
        </div>

        {alert.contact_phone && (
          <div className="bg-white rounded-lg border border-gray-200 p-6">
            <h3 className="text-lg font-bold text-gray-900 mb-4">{t('donor_navigation.hospital_contact')}</h3>
            <a
              href={`tel:${alert.contact_phone}`}
              className="flex items-center gap-3 p-4 bg-green-50 border border-green-200 rounded-lg hover:bg-green-100 transition-colors"
            >
              <div className="w-12 h-12 bg-green-100 rounded-lg flex items-center justify-center">
                <Phone className="w-6 h-6 text-green-600" />
              </div>
              <div>
                <p className="font-semibold text-gray-900">{t('donor_navigation.call_hospital')}</p>
                <p className="text-sm text-gray-500">{alert.contact_phone}</p>
              </div>
            </a>
          </div>
        )}
      </div>
    </div>
  )
}
