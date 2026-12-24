import { useCallback, useEffect, useState } from 'react'
import { Droplets, LayoutDashboard, ShieldCheck, Hospital, Users, Bell, RefreshCw, LogOut, FileDown, AlertTriangle } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { useApp } from '../context/useApp'
import { admin, ApiError, type AdminHospital, type AdminStats, type AdminAlert, type ReviewDecision, type VerificationStatus } from '../services/api'

const labels: Record<VerificationStatus, string> = {
  pending: 'En attente',
  approved: 'Approuvé',
  rejected: 'Rejeté',
  revoked: 'Révoqué',
}
const alertLabels: Record<string, string> = {
  active: 'Active', open: 'Active', completed: 'Terminée', cancelled: 'Annulée', expired: 'Expirée',
}
const stateClasses: Record<VerificationStatus, string> = {
  pending: 'bg-amber-50 text-amber-700 border-amber-200',
  approved: 'bg-emerald-50 text-emerald-700 border-emerald-200',
  rejected: 'bg-red-50 text-red-700 border-red-200',
  revoked: 'bg-gray-100 text-gray-700 border-gray-200',
}
function dateLabel(raw?: string | null) {
  const time = Date.parse(raw ?? '')
  return Number.isFinite(time) ? new Date(time).toLocaleString('fr-FR') : '—'
}
const actionLabels: Record<ReviewDecision, string> = { approved: 'Approuver', rejected: 'Rejeter', revoked: 'Révoquer' }

export default function AdminDashboard() {
  const { logout } = useApp()
  const navigate = useNavigate()
  const [hospitals, setHospitals] = useState<AdminHospital[] | null>(null)
  const [stats, setStats] = useState<AdminStats | null>(null)
  const [alerts, setAlerts] = useState<AdminAlert[] | null>(null)
  const [view, setView] = useState<'hospitals' | 'alerts'>('hospitals')
  const [filter, setFilter] = useState<VerificationStatus | 'all'>('pending')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [documentBusy, setDocumentBusy] = useState<string | null>(null)
  const [review, setReview] = useState<{ account: AdminHospital; decision: ReviewDecision } | null>(null)
  const [reason, setReason] = useState('')
  const handleError = useCallback((err: unknown) => {
    if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
      logout()
      navigate('/login')
      return
    }
    setError(err instanceof Error ? err.message : 'Service indisponible')
  }, [logout, navigate])
  const reload = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const [h, s, a] = await Promise.all([admin.hospitals(), admin.stats(), admin.alerts()])
      if (!Array.isArray(h.data) || !Array.isArray(a.data) || !s.data) {
        throw new Error('Réponse administrative invalide')
      }
      setHospitals(h.data)
      setStats(s.data)
      setAlerts(a.data)
    } catch (err) {
      setHospitals(null)
      setStats(null)
      setAlerts(null)
      handleError(err)
    } finally { setLoading(false) }
  }, [handleError])
  useEffect(() => { void reload() }, [reload])
  async function confirmReview() {
    if (!review || busy || (review.decision !== 'approved' && !reason.trim())) return
    setBusy(true)
    setError('')
    try {
      await admin.reviewHospital(review.account.id, review.decision, reason)
      toast.success('Décision enregistrée')
      setReview(null)
      setReason('')
      await reload()
    } catch (err) { handleError(err) } finally { setBusy(false) }
  }
  async function download(account: AdminHospital) {
    setDocumentBusy(account.id)
    setError('')
    try {
      const blob = await admin.downloadLicense(account.license_url)
      const ext = blob.type === 'application/pdf' ? 'pdf' : blob.type === 'image/png' ? 'png' : 'jpg'
      const url = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = url
      link.download = 'licence-etablissement.' + ext
      document.body.appendChild(link)
      link.click()
      link.remove()
      window.setTimeout(() => URL.revokeObjectURL(url), 30000)
    } catch (err) { handleError(err) } finally { setDocumentBusy(null) }
  }
  const visibleHospitals = hospitals?.filter(h => filter === 'all' || h.verification_status === filter) ?? []
  return (
    <div className="min-h-screen bg-gray-50">
      <header className="bg-white border-b border-gray-200 px-4 sm:px-6 py-4">
        <div className="max-w-7xl mx-auto flex flex-wrap items-center justify-between gap-3">
          <Link to="/" className="flex items-center gap-3 text-gray-900">
            <div className="w-9 h-9 bg-red-600 rounded-lg flex items-center justify-center"><Droplets className="w-5 h-5 text-white" /></div>
            <div><p className="font-bold text-sm">Urgence-Sang</p><p className="text-xs text-gray-500">Espace administration</p></div>
          </Link>
          <button type="button" onClick={() => {logout(); navigate('/login')}} className="flex items-center gap-2 px-4 py-2 text-sm text-gray-700 hover:bg-gray-100 rounded-lg"><LogOut className="w-4 h-4" /> Déconnexion</button>
        </div>
      </header>
      <main className="max-w-7xl mx-auto p-4 sm:p-6">
        <div className="flex flex-wrap gap-3 justify-between items-center mb-6">
          <div><h1 className="text-xl font-bold text-gray-900">Administration</h1><p className="text-sm text-gray-500">Gestion des établissements et des alertes de démonstration.</p></div>
          <button type="button" disabled={loading || busy} onClick={() => void reload()} className="flex items-center gap-2 px-4 py-2 border border-gray-200 rounded-lg bg-white text-sm font-semibold disabled:opacity-50"><RefreshCw className="w-4 h-4" /> Actualiser</button>
        </div>
        {error && <div role="alert" className="mb-6 rounded-lg border border-red-200 bg-red-50 p-4 text-sm text-red-700 flex gap-2"><AlertTriangle className="w-5 h-5 shrink-0" />{error}</div>}
        {loading && <p role="status" className="text-sm text-gray-500 mb-4">Chargement des données…</p>}
        {stats && <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4 mb-6">
          {[
            {label:'Donneurs inscrits', value:stats.total_donors, Icon:Users},
            {label:'Établissements approuvés', value:stats.verified_hospitals, Icon:Hospital},
            {label:'Alertes enregistrées', value:stats.total_alerts, Icon:Bell},
            {label:'Dons de démonstration confirmés', value:stats.total_donations, Icon:Droplets},
          ].map(({label,value,Icon}) => <article key={label} className="bg-white border border-gray-200 rounded-xl p-5"><div className="flex items-center gap-3"><Icon className="w-5 h-5 text-red-600" /><span className="text-sm text-gray-500">{label}</span></div><p className="text-2xl font-bold text-gray-900 mt-3">{Number.isFinite(value) ? value : '—'}</p></article>)}
        </div>}
        <div className="flex gap-2 flex-wrap mb-4">
          <button type="button" onClick={() => setView('hospitals')} aria-pressed={view === 'hospitals'} className={`flex items-center gap-2 rounded-lg px-4 py-2 text-sm font-semibold ${view === 'hospitals' ? 'bg-red-600 text-white' : 'bg-white border border-gray-200 text-gray-700'}`}><ShieldCheck className="w-4 h-4" /> Établissements</button>
          <button type="button" onClick={() => setView('alerts')} aria-pressed={view === 'alerts'} className={`flex items-center gap-2 rounded-lg px-4 py-2 text-sm font-semibold ${view === 'alerts' ? 'bg-red-600 text-white' : 'bg-white border border-gray-200 text-gray-700'}`}><LayoutDashboard className="w-4 h-4" /> Alertes</button>
        </div>
        {view === 'hospitals' && hospitals && <section className="bg-white border border-gray-200 rounded-xl p-4 sm:p-6">
          <div className="flex flex-wrap gap-4 items-center justify-between mb-5">
            <h2 className="font-bold text-gray-900">Demandes de vérification</h2>
            <label className="text-sm text-gray-700 flex items-center gap-2">Statut
              <select value={filter} onChange={e => setFilter(e.target.value as VerificationStatus | 'all')} className="border border-gray-200 rounded-lg px-3 py-2 bg-white">
                <option value="all">Tous</option>{Object.entries(labels).map(([key,label]) => <option key={key} value={key}>{label}</option>)}
              </select>
            </label>
          </div>
          {visibleHospitals.length === 0 && <p className="text-sm text-gray-500 py-6">Aucun établissement dans cette catégorie.</p>}
          <div className="space-y-3">
            {visibleHospitals.map(account => <article key={account.id} className="border border-gray-200 rounded-lg p-4">
              <div className="flex flex-wrap justify-between items-start gap-3">
                <div className="min-w-0"><h3 className="font-semibold text-gray-900 break-words">{account.hospital_name}</h3><p className="text-sm text-gray-600 break-all">{account.first_name} {account.last_name} · {account.email}</p><p className="text-xs text-gray-500 mt-1">{account.phone || '—'} · {dateLabel(account.created_at)}</p></div>
                <span className={`rounded-md border px-3 py-1 text-xs font-semibold ${stateClasses[account.verification_status] ?? stateClasses.revoked}`}>{labels[account.verification_status] ?? 'Indéterminé'}</span>
              </div>
              {account.review_reason && <p className="text-sm text-gray-600 mt-3">Motif : {account.review_reason}</p>}
              {account.verified_at && <p className="text-xs text-gray-500 mt-2">Dernière décision : {dateLabel(account.verified_at)}</p>}
              <div className="flex flex-wrap gap-2 mt-4">
                <button type="button" disabled={!account.license_url || documentBusy !== null} onClick={() => void download(account)} className="flex items-center gap-2 px-3 py-2 border border-gray-200 rounded-lg text-sm font-semibold disabled:opacity-50"><FileDown className="w-4 h-4" />{documentBusy === account.id ? 'Téléchargement…' : 'Télécharger la licence'}</button>
                {(account.verification_status === 'pending' || account.verification_status === 'rejected' || account.verification_status === 'revoked') && <button type="button" disabled={busy} onClick={() => {setReason('');setReview({account,decision:'approved'})}} className="px-3 py-2 bg-red-600 hover:bg-red-700 text-white text-sm font-semibold rounded-lg disabled:opacity-50">Approuver</button>}
                {account.verification_status === 'pending' && <button type="button" disabled={busy} onClick={() => {setReason('');setReview({account,decision:'rejected'})}} className="px-3 py-2 border border-gray-200 text-gray-700 rounded-lg text-sm font-semibold disabled:opacity-50">Rejeter</button>}
                {account.verification_status === 'approved' && <button type="button" disabled={busy} onClick={() => {setReason('');setReview({account,decision:'revoked'})}} className="px-3 py-2 border border-gray-200 text-gray-700 rounded-lg text-sm font-semibold disabled:opacity-50">Révoquer</button>}
              </div>
            </article>)}
          </div>
        </section>}
        {view === 'alerts' && alerts && <section className="bg-white border border-gray-200 rounded-xl p-4 sm:p-6">
          <h2 className="font-bold text-gray-900 mb-4">Alertes récentes</h2>
          {!alerts.length ? <p className="text-sm text-gray-500 py-6">Aucune alerte enregistrée.</p> : <div className="overflow-x-auto"><table className="w-full text-sm text-left"><thead className="bg-gray-50 text-gray-600"><tr><th className="p-3">Établissement</th><th className="p-3">Groupe</th><th className="p-3">Unités</th><th className="p-3">Statut</th><th className="p-3">Date</th></tr></thead><tbody>{alerts.map(a => <tr key={a.id} className="border-b border-gray-100"><td className="p-3">{a.hospital_name}</td><td className="p-3">{a.blood_type}</td><td className="p-3">{a.quantity_units}</td><td className="p-3">{alertLabels[a.status] ?? a.status}</td><td className="p-3">{dateLabel(a.created_at)}</td></tr>)}</tbody></table></div>}
        </section>}
      </main>
      {review && <div className="fixed inset-0 z-[110] bg-black/50 p-4 flex items-center justify-center">
        <section role="dialog" aria-modal="true" aria-labelledby="review-title" className="w-full max-w-md rounded-xl bg-white border border-gray-200 p-6 shadow-lg">
          <h2 id="review-title" className="font-bold text-gray-900">{actionLabels[review.decision]} : {review.account.hospital_name}</h2>
          <p className="text-sm text-gray-500 mt-2">{review.decision === 'revoked' ? 'Les alertes actives seront annulées.' : 'Cette décision sera enregistrée par le serveur.'}</p>
          {review.decision === 'approved' && <p className="mt-2 text-sm text-gray-500">Vérifiez le document fictif avant de confirmer.</p>}
          <label className="block mt-4 text-sm font-semibold text-gray-700">Motif {review.decision === 'approved' ? '(facultatif)' : '(obligatoire)'}
            <textarea value={reason} onChange={e => setReason(e.target.value)} maxLength={500} rows={3} className="block w-full border border-gray-200 rounded-lg p-3 mt-2" />
          </label>
          {error && <p role="alert" className="mt-2 text-sm text-red-700">{error}</p>}
          <div className="flex justify-end gap-2 mt-5">
            <button type="button" disabled={busy} onClick={() => {setReview(null);setError('')}} className="px-4 py-2 border rounded-lg border-gray-200 text-gray-700 text-sm font-semibold">Annuler</button>
            <button type="button" disabled={busy || (review.decision !== 'approved' && !reason.trim())} onClick={() => void confirmReview()} className="px-4 py-2 rounded-lg bg-red-600 text-white text-sm font-semibold disabled:opacity-50">{busy ? 'Enregistrement…' : 'Confirmer'}</button>
          </div>
        </section>
      </div>}
    </div>
  )
}
