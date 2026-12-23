import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { motion, AnimatePresence } from 'framer-motion'
import { toast } from 'sonner'
import {
  User,
  MapPin,
  CheckCircle,
  ChevronRight,
  Loader2,
  MessageCircle,
  X,
  Navigation,
  Heart,
  Send,
} from 'lucide-react'
import type { BloodType } from '../types'
import { auth as authApi, ai as aiApi, isValidRegistrationEmail, isValidRegistrationPassword, isValidCoordinates } from '../services/api'
import type { ChatMessage } from '../services/api'
import { useApp } from '../context/useApp'
import type { BackendUser } from '../context/useApp'
import { useTranslation } from 'react-i18next'

const bloodTypes: BloodType[] = ['A+', 'A-', 'B+', 'B-', 'AB+', 'AB-', 'O+', 'O-']

const bloodTypeInfo: Record<BloodType, { compatible: string[]; rarity: string }> = {
  'O-': { compatible: ['Tous les groupes'], rarity: 'Universel — Très rare (7%)' },
  'O+': { compatible: ['O+', 'A+', 'B+', 'AB+'], rarity: 'Commun (38%)' },
  'A+': { compatible: ['A+', 'AB+'], rarity: 'Commun (34%)' },
  'A-': { compatible: ['A+', 'A-', 'AB+', 'AB-'], rarity: 'Rare (6%)' },
  'B+': { compatible: ['B+', 'AB+'], rarity: 'Peu commun (9%)' },
  'B-': { compatible: ['B+', 'B-', 'AB+', 'AB-'], rarity: 'Très rare (2%)' },
  'AB+': { compatible: ['AB+'], rarity: 'Receveur universel (3%)' },
  'AB-': { compatible: ['AB+', 'AB-'], rarity: 'Très rare (1%)' },
}

interface UIMessage {
  role: 'bot' | 'user'
  text: string
}

export default function DonorRegistration() {
  const navigate = useNavigate()
  const { login } = useApp()
  const { t } = useTranslation()
  const [currentStep, setCurrentStep] = useState(1)
  const [selectedBloodType, setSelectedBloodType] = useState<BloodType | null>(null)
  const [location, setLocation] = useState<{ lat: number; lng: number; address?: string } | null>(null)
  const [locating, setLocating] = useState(false)
  const [chatOpen, setChatOpen] = useState(false)
  const [chatMessages, setChatMessages] = useState<UIMessage[]>([])
  const [chatHistory, setChatHistory] = useState<ChatMessage[]>([])
  const [chatInput, setChatInput] = useState('')
  const [chatTyping, setChatTyping] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [done, setDone] = useState(false)

  const steps = [
    { id: 1, label: t('donor_registration.steps.profile'), icon: User },
    { id: 2, label: t('donor_registration.steps.blood_type'), icon: Heart },
    { id: 3, label: t('donor_registration.steps.location'), icon: MapPin },
  ]

  const [form, setForm] = useState({
    firstName: '',
    lastName: '',
    phone: '',
    age: '',
    email: '',
    password: '',
  })

  const handleFormChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    setForm({ ...form, [e.target.name]: e.target.value })
  }

  const handleGeolocate = () => {
    if (!navigator.geolocation) { toast.error(t('donor_registration.location_error')); return }
    setLocating(true)
    navigator.geolocation.getCurrentPosition(
      (pos) => {
        setLocation({ lat: pos.coords.latitude, lng: pos.coords.longitude, address: 'Position GPS détectée' })
        setLocating(false)
        toast.success(t('donor_registration.location_saved'))
      },
      () => {
        setLocating(false)
        toast.error(t('donor_registration.location_error'))
      }
    )
  }

  const openChat = () => {
    setChatOpen(true)
    if (chatMessages.length === 0) {
      const greeting = t('donor_registration.chat.greeting')
      setChatMessages([{ role: 'bot', text: greeting }])
      setChatHistory([])
    }
  }

  const sendChatMessage = async () => {
    if (!chatInput.trim() || chatTyping) return
    const text = chatInput.trim()
    setChatInput('')
    setChatMessages((prev) => [...prev, { role: 'user', text }])
    setChatTyping(true)

    const newHistory: ChatMessage[] = [...chatHistory, { role: 'user', content: text }]
    try {
      const res = await aiApi.chat(text, chatHistory)
      const botMsg = res.reply ?? t('donor_registration.chat.unavailable')
      setChatMessages((prev) => [...prev, { role: 'bot', text: botMsg }])
      setChatHistory([...newHistory, { role: 'assistant', content: botMsg }])
    } catch {
      setChatMessages((prev) => [...prev, { role: 'bot', text: t('donor_registration.chat.service_unavailable') }])
    } finally {
      setChatTyping(false)
    }
  }

  const canProceed = () => {
    if (currentStep === 1) return form.firstName && form.lastName && form.phone && form.age && isValidRegistrationEmail(form.email) && isValidRegistrationPassword(form.password)
    if (currentStep === 2) return selectedBloodType !== null
    if (currentStep === 3) return location !== null && isValidCoordinates(location.lat, location.lng)
    return true
  }

  const handleSubmit = async () => {
    if (!location || !selectedBloodType) return
    setSubmitting(true)
    try {
      const res = await authApi.registerDonor({
        email: form.email,
        password: form.password,
        first_name: form.firstName,
        last_name: form.lastName,
        phone: form.phone,
        blood_type: selectedBloodType,
        latitude: location.lat,
        longitude: location.lng,
      })
      login(res.data.token, res.data.user as BackendUser)
      setDone(true)
      toast.success(t('donor_registration.registration_success'))
    } catch (err: unknown) {
      toast.error((err as Error).message ?? t('donor_registration.registration_error'))
    } finally {
      setSubmitting(false)
    }
  }

  if (done) {
    return (
      <div className="min-h-screen bg-slate-50 flex items-center justify-center px-4">
        <motion.div
          initial={{ opacity: 0, scale: 0.9 }}
          animate={{ opacity: 1, scale: 1 }}
          className="bg-white rounded-3xl shadow-sm border border-slate-100 p-10 text-center max-w-md w-full"
        >
          <motion.div
            initial={{ scale: 0 }}
            animate={{ scale: 1 }}
            transition={{ type: 'spring', stiffness: 200 }}
            className="w-24 h-24 bg-rose-100 rounded-full flex items-center justify-center mx-auto mb-6"
          >
            <Heart className="w-12 h-12 text-rose-600 fill-rose-100" />
          </motion.div>
          <h1 className="text-2xl font-black text-slate-900 mb-2">{t('donor_registration.success_title')} {form.firstName} !</h1>
          <p className="text-slate-500 mb-2">
            {t('donor_registration.success_subtitle')} <strong className="text-rose-600">{t('donor_registration.success_hero')}</strong>.
          </p>
          <div className="inline-flex items-center gap-2 px-4 py-2 bg-rose-50 rounded-xl text-rose-700 font-bold text-lg mb-6">
            <Heart className="w-5 h-5" />
            {selectedBloodType}
          </div>
          <p className="text-slate-400 text-sm mb-8">
            {t('donor_registration.success_note')}
          </p>
          <button
            onClick={() => navigate('/donor/dashboard')}
            className="w-full py-3.5 bg-rose-600 text-white font-bold rounded-2xl hover:bg-rose-700 transition-colors text-lg"
          >
            {t('donor_registration.go_to_dashboard')}
          </button>
        </motion.div>
      </div>
    )
  }

  return (
    <div className="min-h-screen bg-slate-50 py-8 px-4 pb-20">
      <div className="max-w-lg mx-auto">
        {/* Header */}
        <div className="text-center mb-8">
          <div className="inline-flex items-center justify-center w-14 h-14 bg-rose-600 rounded-2xl mb-4 shadow-lg shadow-rose-200">
            <Heart className="w-7 h-7 text-white" />
          </div>
          <h1 className="text-2xl font-black text-slate-900">{t('donor_registration.title')}</h1>
          <p className="text-slate-500 mt-1">{t('donor_registration.subtitle')}</p>
        </div>

        {/* Steps indicator */}
        <div className="flex items-center justify-between mb-8">
          {steps.map((step, i) => {
            const Icon = step.icon
            const done = currentStep > step.id
            const active = currentStep === step.id
            return (
              <div key={step.id} className="flex items-center flex-1">
                <div className="flex flex-col items-center">
                  <div
                    className={`w-10 h-10 rounded-full flex items-center justify-center transition-all ${
                      done
                        ? 'bg-emerald-500 text-white'
                        : active
                        ? 'bg-rose-600 text-white ring-4 ring-rose-100'
                        : 'bg-slate-100 text-slate-400'
                    }`}
                  >
                    {done ? <CheckCircle className="w-5 h-5" /> : <Icon className="w-5 h-5" />}
                  </div>
                  <span className={`text-xs mt-1 font-medium ${active ? 'text-rose-600' : done ? 'text-emerald-600' : 'text-slate-400'}`}>
                    {step.label}
                  </span>
                </div>
                {i < steps.length - 1 && (
                  <div className={`flex-1 h-0.5 mx-2 ${currentStep > step.id ? 'bg-emerald-500' : 'bg-slate-200'}`} />
                )}
              </div>
            )
          })}
        </div>

        {/* Content */}
        <AnimatePresence mode="wait">
          <motion.div
            key={currentStep}
            initial={{ opacity: 0, x: 20 }}
            animate={{ opacity: 1, x: 0 }}
            exit={{ opacity: 0, x: -20 }}
            transition={{ duration: 0.25 }}
            className="bg-white rounded-2xl shadow-sm border border-slate-100 p-6 sm:p-8"
          >
            {/* Step 1: Profile */}
            {currentStep === 1 && (
              <div>
                <h2 className="text-xl font-bold text-slate-900 mb-1">{t('donor_registration.step1.title')}</h2>
                <p className="text-slate-500 text-sm mb-6">{t('donor_registration.step1.subtitle')}</p>

                <div className="space-y-4">
                  <div className="grid grid-cols-2 gap-4">
                    <div>
                      <label className="block text-sm font-semibold text-slate-700 mb-1.5">{t('donor_registration.step1.first_name')} *</label>
                      <input
                        name="firstName"
                        value={form.firstName}
                        onChange={handleFormChange}
                        placeholder={t('donor_registration.step1.first_name_placeholder')}
                        className="w-full px-4 py-3 rounded-xl border border-slate-200 text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-rose-500 focus:border-transparent transition-all"
                      />
                    </div>
                    <div>
                      <label className="block text-sm font-semibold text-slate-700 mb-1.5">{t('donor_registration.step1.last_name')} *</label>
                      <input
                        name="lastName"
                        value={form.lastName}
                        onChange={handleFormChange}
                        placeholder={t('donor_registration.step1.last_name_placeholder')}
                        className="w-full px-4 py-3 rounded-xl border border-slate-200 text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-rose-500 focus:border-transparent transition-all"
                      />
                    </div>
                  </div>

                  <div>
                    <label className="block text-sm font-semibold text-slate-700 mb-1.5">{t('donor_registration.step1.email')} *</label>
                    <input
                      name="email"
                      type="email"
                      value={form.email}
                      onChange={handleFormChange}
                      placeholder={t('donor_registration.step1.email_placeholder')}
                      aria-invalid={form.email !== '' && !isValidRegistrationEmail(form.email)}
                      className="w-full px-4 py-3 rounded-xl border border-slate-200 text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-rose-500 focus:border-transparent transition-all"
                    />
                  </div>

                  <div>
                    <label className="block text-sm font-semibold text-slate-700 mb-1.5">{t('donor_registration.step1.password')} *</label>
                    <input
                      name="password"
                      type="password"
                      value={form.password}
                      onChange={handleFormChange}
                      placeholder={t('donor_registration.step1.password_placeholder')}
                      aria-invalid={form.password !== '' && !isValidRegistrationPassword(form.password)}
                      minLength={8}
                      maxLength={72}
                      className="w-full px-4 py-3 rounded-xl border border-slate-200 text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-rose-500 focus:border-transparent transition-all"
                    />
                  </div>

                  <div>
                    <label className="block text-sm font-semibold text-slate-700 mb-1.5">{t('donor_registration.step1.phone')} *</label>
                    <input
                      name="phone"
                      value={form.phone}
                      onChange={handleFormChange}
                      placeholder={t('donor_registration.step1.phone_placeholder')}
                      className="w-full px-4 py-3 rounded-xl border border-slate-200 text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-rose-500 focus:border-transparent transition-all"
                    />
                  </div>

                  <div>
                    <label className="block text-sm font-semibold text-slate-700 mb-1.5">{t('donor_registration.step1.age')} *</label>
                    <input
                      name="age"
                      type="number"
                      value={form.age}
                      onChange={handleFormChange}
                      placeholder={t('donor_registration.step1.age_placeholder')}
                      min="18"
                      max="70"
                      className="w-full px-4 py-3 rounded-xl border border-slate-200 text-slate-900 placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-rose-500 focus:border-transparent transition-all"
                    />
                    <p className="text-xs text-slate-400 mt-1">{t('donor_registration.step1.age_note')}</p>
                  </div>
                </div>
              </div>
            )}

            {/* Step 2: Blood Type */}
            {currentStep === 2 && (
              <div>
                <h2 className="text-xl font-bold text-slate-900 mb-1">{t('donor_registration.step2.title')}</h2>
                <p className="text-slate-500 text-sm mb-6">
                  {t('donor_registration.step2.subtitle')}
                </p>

                <div className="grid grid-cols-4 gap-3 mb-6">
                  {bloodTypes.map((type) => (
                    <button
                      key={type}
                      onClick={() => setSelectedBloodType(type)}
                      className={`py-4 rounded-2xl font-bold text-lg transition-all ${
                        selectedBloodType === type
                          ? 'bg-rose-600 text-white shadow-lg shadow-rose-200 scale-105'
                          : 'bg-slate-50 text-slate-700 border border-slate-200 hover:border-rose-300 hover:bg-rose-50'
                      }`}
                    >
                      {type}
                    </button>
                  ))}
                </div>

                {selectedBloodType && (
                  <motion.div
                    initial={{ opacity: 0, y: 10 }}
                    animate={{ opacity: 1, y: 0 }}
                    className="p-4 bg-rose-50 border border-rose-100 rounded-xl"
                  >
                    <p className="text-sm font-bold text-rose-800 mb-1">{selectedBloodType} — {bloodTypeInfo[selectedBloodType].rarity}</p>
                    <p className="text-sm text-rose-700">
                      {t('donor_registration.step2.compatibility')} <strong>{bloodTypeInfo[selectedBloodType].compatible.join(', ')}</strong>
                    </p>
                  </motion.div>
                )}

                <button
                  onClick={openChat}
                  className="mt-4 w-full flex items-center justify-center gap-2 py-3 bg-slate-100 text-slate-700 rounded-xl font-medium hover:bg-slate-200 transition-colors text-sm"
                >
                  <MessageCircle className="w-4 h-4" />
                  {t('donor_registration.step2.dont_know_blood_type')}
                </button>
              </div>
            )}

            {/* Step 3: Location */}
            {currentStep === 3 && (
              <div>
                <h2 className="text-xl font-bold text-slate-900 mb-1">{t('donor_registration.step3.title')}</h2>
                <p className="text-slate-500 text-sm mb-6">
                  {t('donor_registration.step3.subtitle')}
                </p>

                <button
                  onClick={handleGeolocate}
                  disabled={locating}
                  className="w-full flex items-center justify-center gap-3 py-5 bg-rose-600 hover:bg-rose-700 disabled:opacity-60 text-white font-bold rounded-2xl transition-all text-lg shadow-lg shadow-rose-200 hover:shadow-rose-300 hover:-translate-y-0.5"
                >
                  {locating ? (
                    <><Loader2 className="w-5 h-5 animate-spin" /> {t('donor_registration.step3.locating')}</>
                  ) : (
                    <><Navigation className="w-5 h-5" /> {t('donor_registration.step3.locate_me')}</>
                  )}
                </button>

                {location && (
                  <motion.div
                    initial={{ opacity: 0, y: 10 }}
                    animate={{ opacity: 1, y: 0 }}
                    className="mt-4 flex items-center gap-3 p-4 bg-emerald-50 border border-emerald-100 rounded-xl"
                  >
                    <div className="w-10 h-10 bg-emerald-100 rounded-full flex items-center justify-center shrink-0">
                      <MapPin className="w-5 h-5 text-emerald-600" />
                    </div>
                    <div>
                      <p className="font-semibold text-emerald-800 text-sm">{t('donor_registration.location_saved')}</p>
                      <p className="text-emerald-600 text-xs mt-0.5">
                        {location.lat.toFixed(4)}, {location.lng.toFixed(4)}
                      </p>
                    </div>
                  </motion.div>
                )}

                <div className="mt-4 p-4 bg-slate-50 border border-slate-100 rounded-xl">
                  <p className="text-xs text-slate-500 leading-relaxed">
                    {t('donor_registration.step3.privacy_note')}
                  </p>
                </div>

                <div className="mt-4 flex items-center gap-2">
                  <div className="flex-1 h-px bg-slate-200" />
                  <span className="text-xs text-slate-400">{t('donor_registration.step3.or')}</span>
                  <div className="flex-1 h-px bg-slate-200" />
                </div>

                <button
                  onClick={() => {
                    setLocation({ lat: 33.5731, lng: -7.5898, address: 'Casablanca (saisie manuelle)' })
                    toast.info(t('donor_registration.step3.manual_location_set'))
                  }}
                  className="mt-4 w-full py-3 text-slate-600 bg-slate-100 rounded-xl font-medium hover:bg-slate-200 transition-colors text-sm"
                >
                  {t('donor_registration.step3.manual_location')}
                </button>
              </div>
            )}
          </motion.div>
        </AnimatePresence>

        {/* Navigation */}
        <div className="flex items-center justify-between mt-6">
          <button
            onClick={() => currentStep > 1 ? setCurrentStep((s) => s - 1) : navigate('/')}
            className="px-5 py-2.5 text-slate-600 font-medium rounded-xl hover:bg-slate-100 transition-colors"
          >
            ← {t('donor_registration.back')}
          </button>

          {currentStep < 3 ? (
            <button
              onClick={() => setCurrentStep((s) => s + 1)}
              disabled={!canProceed()}
              className="flex items-center gap-2 px-6 py-2.5 bg-rose-600 text-white font-semibold rounded-xl hover:bg-rose-700 disabled:opacity-40 disabled:cursor-not-allowed transition-all"
            >
              {t('donor_registration.continue')} <ChevronRight className="w-4 h-4" />
            </button>
          ) : (
            <button
              onClick={handleSubmit}
              disabled={submitting || !canProceed()}
              className="flex items-center gap-2 px-6 py-2.5 bg-rose-600 text-white font-semibold rounded-xl hover:bg-rose-700 disabled:opacity-40 disabled:cursor-not-allowed transition-all"
            >
              {submitting ? (
                <><Loader2 className="w-4 h-4 animate-spin" /> {t('donor_registration.submitting')}</>
              ) : (
                <><Heart className="w-4 h-4" /> {t('donor_registration.finalize')}</>
              )}
            </button>
          )}
        </div>
      </div>

      {/* AI Chatbot Modal */}
      <AnimatePresence>
        {chatOpen && (
          <motion.div
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            className="fixed inset-0 bg-black/50 backdrop-blur-sm z-50 flex items-end sm:items-center justify-center p-4"
            onClick={(e) => e.target === e.currentTarget && setChatOpen(false)}
          >
            <motion.div
              initial={{ opacity: 0, y: 50, scale: 0.95 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 50, scale: 0.95 }}
              className="bg-white rounded-3xl shadow-2xl w-full max-w-md overflow-hidden"
            >
              {/* Chat header */}
              <div className="flex items-center justify-between p-4 border-b border-slate-100 bg-rose-600">
                <div className="flex items-center gap-3">
                  <div className="w-9 h-9 bg-white/20 rounded-xl flex items-center justify-center">
                    <MessageCircle className="w-5 h-5 text-white" />
                  </div>
                  <div>
                    <p className="font-bold text-white text-sm">{t('donor_registration.chat.title')}</p>
                    <p className="text-rose-200 text-xs">{t('donor_registration.chat.subtitle')}</p>
                  </div>
                </div>
                <button
                  onClick={() => setChatOpen(false)}
                  className="p-1.5 hover:bg-white/20 rounded-lg transition-colors text-white"
                >
                  <X className="w-5 h-5" />
                </button>
              </div>

              {/* Messages */}
              <div className="h-72 overflow-y-auto p-4 space-y-3">
                {chatMessages.map((msg, i) => (
                  <motion.div
                    key={i}
                    initial={{ opacity: 0, y: 10 }}
                    animate={{ opacity: 1, y: 0 }}
                    className={`flex ${msg.role === 'user' ? 'justify-end' : 'justify-start'}`}
                  >
                    <div
                      className={`max-w-xs px-4 py-2.5 rounded-2xl text-sm leading-relaxed ${
                        msg.role === 'user'
                          ? 'bg-rose-600 text-white rounded-br-sm'
                          : 'bg-slate-100 text-slate-800 rounded-bl-sm'
                      }`}
                    >
                      {msg.text}
                    </div>
                  </motion.div>
                ))}
                {chatTyping && (
                  <div className="flex justify-start">
                    <div className="px-4 py-2.5 bg-slate-100 rounded-2xl rounded-bl-sm text-slate-400 text-sm">...</div>
                  </div>
                )}
              </div>

              {/* Input */}
              <div className="p-4 border-t border-slate-100">
                <div className="flex gap-2">
                  <input
                    value={chatInput}
                    onChange={(e) => setChatInput(e.target.value)}
                    onKeyDown={(e) => e.key === 'Enter' && sendChatMessage()}
                    maxLength={2000}
                    placeholder={t('donor_registration.chat.placeholder')}
                    className="flex-1 px-4 py-2.5 rounded-xl border border-slate-200 text-slate-900 text-sm placeholder-slate-400 focus:outline-none focus:ring-2 focus:ring-rose-500"
                  />
                  <button
                    onClick={sendChatMessage}
                    disabled={chatTyping}
                    className="w-10 h-10 bg-rose-600 text-white rounded-xl flex items-center justify-center hover:bg-rose-700 disabled:opacity-50 transition-colors"
                  >
                    <Send className="w-4 h-4" />
                  </button>
                </div>
              </div>
            </motion.div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
