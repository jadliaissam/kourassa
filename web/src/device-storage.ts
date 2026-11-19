// Storage that belongs to the device, not to the account (M8-T09). Logout's
// answer carries `Clear-Site-Data: "cache", "storage"` (privacy/privacy):
// the browser drops the origin's HTTP cache, localStorage and
// sessionStorage, so nothing of the account (quiz answers kept for an
// outage, check-in tickets, a quiz's position) stays behind. These keys are
// put back afterwards: the theme and the sidebar are the device's choice,
// and the device ids must outlive a sign-out, or one phone signing several
// students in and out would never raise the "same device" flag (M1-T17).
import { THEME_STORAGE_KEY } from './theme'

/** The sidebar's collapsed state (layouts/AppShell). */
export const SIDEBAR_KEY = 'kourassa.sidebar'
/** The check-in device id (auth/student-attendance-api). */
export const CHECKIN_DEVICE_KEY = 'kourassa-device'
/** The quiz device id (auth/student-quizzes-api). */
export const QUIZ_DEVICE_KEY = 'kourassa.device'

export const DEVICE_KEYS = [THEME_STORAGE_KEY, SIDEBAR_KEY, CHECKIN_DEVICE_KEY, QUIZ_DEVICE_KEY]

/** Runs `clear` (the logout request) and puts the device's own keys back if it cleared them. */
export async function keepingDeviceStorage<T>(clear: () => Promise<T>): Promise<T> {
  const saved = new Map<string, string>()
  try {
    for (const key of DEVICE_KEYS) {
      const v = localStorage.getItem(key)
      if (v !== null) saved.set(key, v)
    }
  } catch {
    // storage blocked: nothing to keep
  }
  try {
    return await clear()
  } finally {
    try {
      for (const [key, v] of saved) if (localStorage.getItem(key) === null) localStorage.setItem(key, v)
    } catch {
      // storage blocked
    }
  }
}
