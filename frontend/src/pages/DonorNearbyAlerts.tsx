import { useTranslation } from 'react-i18next'
import { useEffect, useState, useCallback, useRef } from 'react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { auth as authApi, donor as donorApi, type DonorAlert, type ActiveDonorResponse } from '../services/api'
import { activeMatches, visiblePolling } from '../lib/donorWorkflow'
import ProtectedAlertVideo from '../components/ProtectedAlertVideo'
import { pushDonorGpsToServer } from '../lib/donorLocationSync'
import {
  ArrowLeft,
  MapPin,
  Clock,
  Droplets,
  AlertTriangle,
  CheckCircle,
  X,
} from 'lucide-react'

export default function DonorNearbyAlerts() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [alerts, setAlerts] = useState<DonorAlert[]>([])
  const [loading, setLoading] = useState(true)
  const [responding, setResponding] = useState<string | null>(null)

  const [active, setActive] = useState<ActiveDonorResponse | null>(null)
  const [status, setStatus] = useState<string | null>(null)
  const [loadFailed, setLoadFailed] = useState(false)
  const inProgress = useRef(false)

  const loadAlerts = useCallback(async (signal?: AbortSignal) => {
    if (inProgress.current) return
    try {
      const [res, participation, account] = await Promise.all([
        donorApi.nearbyAlerts(), donorApi.activeResponse(), authApi.me(),
      ])
      if (signal?.aborted || inProgress.current) return
      setAlerts(Array.isArray(res.data) ? res.data : [])
      setActive(participation.data)
      setStatus(account.data.status)
      setLoadFailed(false)
    } catch (err: unknown) {
      if (signal?.aborted || inProgress.current) return
      setLoadFailed(true)
      setStatus(null)
      toast.error(err instanceof Error ? err.message : t('donor_nearby_alerts.error_loading'))
    } finally {
      if (!signal?.aborted) setLoading(false)
    }
  }, [t])

  async function handleRespond(alertId: string, accept: boolean) {
    if (inProgress.current) return
    if (accept && activeMatches(active, alertId)) {
      navigate(`/donor/navigation/${alertId}`)
      return
    }
    if (accept && (status !== 'available' || active)) return
    inProgress.current = true
    setResponding(alertId)
    try {
      await donorApi.respond(alertId, accept)
      if (accept) {
        if (navigator.geolocation) {
          navigator.geolocation.getCurrentPosition(
            (pos) => {
              void pushDonorGpsToServer(pos.coords.latitude, pos.coords.longitude, { force: true })
            },
            () => {},
            { enableHighAccuracy: true, maximumAge: 0, timeout: 15000 },
          )
        }
        toast.success(t('donor_nearby_alerts.accept_toast'))
        navigate(`/donor/navigation/${alertId}`)
      } else {
        toast.success(t('donor_nearby_alerts.decline_toast'))
      }
    } catch (err: unknown) {
      toast.error(err instanceof Error ? err.message : 'Erreur')
    } finally {
      inProgress.current = false
      setResponding(null)
      if (!accept) await loadAlerts()
    }
  }

  useEffect(() => visiblePolling(loadAlerts), [loadAlerts])

  if (loading) {
    return (
      <div className="flex h-screen items-center justify-center bg-gray-50">
        <div className="text-center">
          <div className="w-16 h-16 border-4 border-red-600 border-t-transparent rounded-full animate-spin mx-auto mb-4" />
          <p className="text-gray-600">Chargement des alertes...</p>
        </div>
      </div>
    )
  }

  return (
    <div className="min-h-screen bg-gray-50 p-6">
      <div className="max-w-4xl mx-auto">
        {/* Header */}
        <div className="mb-6">
          <button
            onClick={() => navigate('/donor/dashboard')}
            className="flex items-center gap-2 text-gray-600 hover:text-gray-900 mb-4 transition-colors"
          >
            <ArrowLeft className="w-5 h-5" />
            Retour au tableau de bord
          </button>
          <h1 className="text-3xl font-bold text-gray-900">Alertes à proximité</h1>
          <p className="text-gray-500 mt-1">Alertes de démonstration à proximité. Aucune urgence réelle.</p>
        </div>

        {/* Alerts list */}
        {loadFailed ? (
          <div className="bg-white rounded-lg border border-gray-200 p-12 text-center">
            <AlertTriangle className="w-16 h-16 text-gray-300 mx-auto mb-4" />
            <h2 className="text-xl font-bold text-gray-900 mb-2">{t('donor_nearby_alerts.error_loading')}</h2>
            <p className="text-gray-500">Les alertes seront actualisées dès que la connexion est rétablie.</p>
          </div>
        ) : alerts.length === 0 ? (
          <div className="bg-white rounded-lg border border-gray-200 p-12 text-center">
            <AlertTriangle className="w-16 h-16 text-gray-300 mx-auto mb-4" />
            <h2 className="text-xl font-bold text-gray-900 mb-2">Aucune alerte disponible</h2>
            <p className="text-gray-500">Il n'y a pas d'alertes urgentes dans votre zone pour le moment.</p>
          </div>
        ) : (
          <div className="space-y-4">
            {alerts.map((alert) => (
              <div
                key={alert.id}
                className="bg-white rounded-lg border border-gray-200 p-6 hover:shadow-md transition-shadow"
              >
                <div className="flex items-start justify-between mb-4">
                  <div>
                    <h3 className="text-xl font-bold text-gray-900">{alert.hospital_name}</h3>
                    <div className="flex items-center gap-3 mt-2">
                      <span className="inline-flex items-center gap-1 px-3 py-1 bg-red-50 text-red-700 text-sm font-semibold rounded-full">
                        <Droplets className="w-4 h-4" />
                        {alert.blood_type}
                      </span>
                      <span className="inline-flex items-center gap-1 px-3 py-1 bg-amber-50 text-amber-700 text-sm font-semibold rounded-full">
                        <AlertTriangle className="w-4 h-4" />
                        {alert.emergency_level}
                      </span>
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

                <div className="mb-4">
                  <p className="text-gray-600">
                    <span className="font-semibold">{alert.quantity_units}</span> {t('donor_nearby_alerts.pouches_needed')}
                  </p>
                </div>

                {alert.video_url && (
                  <div className="mb-4">
                    <ProtectedAlertVideo
                      src={alert.video_url}
                      className="w-full rounded-lg"
                      style={{ maxHeight: '300px' }}
                    />
                  </div>
                )}

                {alert.message && <p className="mb-4 text-sm text-gray-500 break-words">{alert.message}</p>}
                <div className="flex gap-3">
                  <button
                    onClick={() => handleRespond(alert.id, true)}
                    disabled={responding !== null || (!activeMatches(active, alert.id) && (status !== 'available' || Boolean(active)))}
                    className="flex-1 flex items-center justify-center gap-2 px-4 py-3 bg-emerald-600 hover:bg-emerald-700 active:bg-emerald-800 disabled:opacity-50 text-white font-semibold rounded-lg transition-all duration-200 hover:scale-105"
                  >
                    <CheckCircle className="w-5 h-5" />
                    {responding === alert.id ? t('donor_nearby_alerts.processing') : activeMatches(active, alert.id) ? t('donor_dashboard.active_donation') : t('donor_nearby_alerts.accept')}
                  </button>
                  <button
                    onClick={() => handleRespond(alert.id, false)}
                    disabled={responding !== null}
                    className="flex-1 flex items-center justify-center gap-2 px-4 py-3 bg-gray-200 hover:bg-gray-300 active:bg-gray-400 disabled:opacity-50 text-gray-700 font-semibold rounded-lg transition-all duration-200 hover:scale-105"
                  >
                    <X className="w-5 h-5" />
                    {activeMatches(active, alert.id) ? t('donor_dashboard.abandon_participation', { defaultValue: 'Abandonner la participation' }) : t('donor_nearby_alerts.decline')}
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
