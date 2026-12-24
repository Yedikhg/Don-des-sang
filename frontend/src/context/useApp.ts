import { createContext, useContext } from 'react'
import type { Alert } from '../types'
import type { AuthResponse } from '../services/api'

export type BackendUser = AuthResponse['user']

interface AppContextType {
  currentUser: BackendUser | null
  userType: 'donor' | 'hospital' | 'admin' | null
  activeAlert: Alert | null
  isAvailable: boolean
  token: string | null
  login: (token: string, user: BackendUser) => void
  logout: () => void
  setActiveAlert: (alert: Alert | null) => void
  setIsAvailable: (val: boolean) => void
}

export const AppContext = createContext<AppContextType | null>(null)

export function useApp() {
  const ctx = useContext(AppContext)
  if (!ctx) throw new Error('useApp must be used within AppProvider')
  return ctx
}
