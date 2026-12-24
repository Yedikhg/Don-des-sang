import { BrowserRouter, Routes, Route } from 'react-router-dom'
import { lazy, Suspense } from 'react'
import { Toaster } from 'sonner'
import { AppProvider } from './context/AppContext'
import Navbar from './components/Navbar'
import ProtectedRoute from './components/ProtectedRoute'
const LandingPage = lazy(() => import('./pages/LandingPage'))
const HospitalRegistration = lazy(() => import('./pages/HospitalRegistration'))
const DonorRegistration = lazy(() => import('./pages/DonorRegistration'))
const CriticalAlertPage = lazy(() => import('./pages/CriticalAlertPage'))
const HospitalDashboard = lazy(() => import('./pages/HospitalDashboard'))
const DonorDashboard = lazy(() => import('./pages/DonorDashboard'))
const DonorNearbyAlerts = lazy(() => import('./pages/DonorNearbyAlerts'))
const DonorNavigation = lazy(() => import('./pages/DonorNavigation'))
const LoginPage = lazy(() => import('./pages/LoginPage'))
const AdminDashboard = lazy(() => import('./pages/AdminDashboard'))

function App() {
  return (
    <AppProvider>
      <BrowserRouter>
        <Toaster position="top-right" richColors closeButton />
        <aside role="note" className="fixed bottom-0 left-0 right-0 z-[100] bg-amber-100 px-4 py-2 text-center text-sm text-amber-950">
          Démonstration — données fictives uniquement. Ne pas utiliser pour une urgence médicale réelle.
        </aside>
        <div className="pb-16">
        <Suspense fallback={<div role="status" className="p-12 text-center">Chargement…</div>}>
        <Routes>
          <Route
            path="/"
            element={
              <>
                <Navbar />
                <LandingPage />
              </>
            }
          />
          <Route
            path="/register/donor"
            element={
              <>
                <Navbar />
                <div className="pt-16"><DonorRegistration /></div>
              </>
            }
          />
          <Route
            path="/register/hospital"
            element={
              <>
                <Navbar />
                <div className="pt-16"><HospitalRegistration /></div>
              </>
            }
          />
          <Route
            path="/hospital/register"
            element={
              <>
                <Navbar />
                <div className="pt-16"><HospitalRegistration /></div>
              </>
            }
          />
          <Route
            path="/donor/register"
            element={
              <>
                <Navbar />
                <div className="pt-16"><DonorRegistration /></div>
              </>
            }
          />
          <Route path="/login" element={<LoginPage />} />
          <Route path="/alert/:id" element={<CriticalAlertPage />} />
          <Route path="/admin/dashboard" element={<ProtectedRoute requireRole="admin"><AdminDashboard /></ProtectedRoute>} />
          <Route
            path="/hospital/dashboard"
            element={
              <ProtectedRoute requireRole="hospital">
                <HospitalDashboard />
              </ProtectedRoute>
            }
          />
          <Route
            path="/donor/dashboard"
            element={
              <ProtectedRoute requireRole="donor">
                <DonorDashboard />
              </ProtectedRoute>
            }
          />
          <Route
            path="/donor/nearby-alerts"
            element={
              <ProtectedRoute requireRole="donor">
                <DonorNearbyAlerts />
              </ProtectedRoute>
            }
          />
          <Route
            path="/donor/navigation/:alertId"
            element={
              <ProtectedRoute requireRole="donor">
                <DonorNavigation />
              </ProtectedRoute>
            }
          />
        </Routes>
        </Suspense>
        </div>
      </BrowserRouter>
    </AppProvider>
  )
}

export default App
