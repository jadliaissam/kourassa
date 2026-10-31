import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { savePreferences } from '../auth/account-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useThemePref } from '../theme'

/**
 * The language and theme follow the account (M1-T07b): at sign-in (a new
 * account in this page) the account's saved values apply; afterwards a
 * change on this device is saved on the account, so the next sign-in
 * elsewhere gets it. Signed out, the cookie and localStorage stay the
 * source. An impersonation neither applies nor saves (it is the admin's
 * browser and a read-only session). Renders nothing.
 */
export function PreferencesSync() {
  // From the cache only (as the banner): a public page asks nothing.
  const me = useQuery({ ...meQuery, enabled: false }).data
  const qc = useQueryClient()
  const { locale, setLocale } = useI18n()
  const [theme, setTheme] = useThemePref()
  // The account whose values were applied in this page.
  const applied = useRef<string | null>(null)
  const account = me && !me.impersonator_id ? me : null

  // One effect, so a save never runs in the same pass as the apply (with
  // the values from before it).
  useEffect(() => {
    if (!me) applied.current = null // signed out: the next sign-in applies again
    if (!account) return
    if (applied.current !== account.id) {
      applied.current = account.id
      if (locale !== account.locale) setLocale(account.locale)
      if (theme !== account.theme) setTheme(account.theme)
      return
    }
    if (locale === account.locale && theme === account.theme) return
    // Best effort: on failure the device keeps the choice and the next
    // change saves both.
    savePreferences(qc, { locale, theme }).catch(() => undefined)
  }, [me, account, locale, theme, qc, setLocale, setTheme])

  return null
}
