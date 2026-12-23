// Per-tab storage avoids persisting authentication and sensitive donation state
// across browser sessions. Clear the old persistent keys during migration.
export function getSessionToken(): string | null {
  return sessionStorage.getItem('token')
}

export function clearPrivateSession(): void {
  for (const storage of [sessionStorage, localStorage]) {
    storage.removeItem('token')
    storage.removeItem('active_donation_context')
    storage.removeItem('last_seen_alert_id')
    for (const key of Object.keys(storage)) {
      if (key.startsWith('confirmation_code_')) storage.removeItem(key)
    }
  }
}

export function clearLegacySession(): void {
  localStorage.removeItem('token')
  localStorage.removeItem('active_donation_context')
  for (const key of Object.keys(localStorage)) {
    if (key.startsWith('confirmation_code_')) localStorage.removeItem(key)
  }
}
