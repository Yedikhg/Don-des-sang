import { useState, useEffect, useCallback, type ReactNode } from 'react'
import type { Alert } from '../types'
import { auth as authApi } from '../services/api'
import { clearPrivateSession, clearLegacySession, getSessionToken } from '../services/session'
import { AppContext, type BackendUser } from './useApp'

export function AppProvider({ children }: { children: ReactNode }) {
  const [currentUser, setCurrentUser] = useState<BackendUser | null>(null)
  const [activeAlert, setActiveAlert] = useState<Alert | null>(null)
  const [isAvailable, setIsAvailable] = useState(false)
  const [token, setToken] = useState<string | null>(() => {
    clearLegacySession()
    return getSessionToken()
  })

  const logout = useCallback(() => {
    clearPrivateSession()
    setToken(null)
    setCurrentUser(null)
    setActiveAlert(null)
    setIsAvailable(false)
  }, [])

  useEffect(() => {
    if (!token || currentUser) return
    let cancelled = false
    authApi.me().then(res => {
      if (cancelled || getSessionToken() !== token) return
      const user = res.data
      setCurrentUser(user)
      setIsAvailable(user.status === 'available')
    }).catch(() => {
      if (!cancelled && getSessionToken() === token) logout()
    })
    return () => { cancelled = true }
  }, [token, currentUser, logout])

  const login = useCallback((newToken: string, user: BackendUser) => {
    clearPrivateSession()
    sessionStorage.setItem('token', newToken)
    setToken(newToken)
    setCurrentUser(user)
    setActiveAlert(null)
    setIsAvailable(user.status === 'available')
  }, [])

  return (
    <AppContext.Provider value={{
      currentUser,
      userType: currentUser?.role ?? null,
      activeAlert,
      isAvailable,
      token,
      login,
      logout,
      setActiveAlert,
      setIsAvailable,
    }}>
      {children}
    </AppContext.Provider>
  )
}
