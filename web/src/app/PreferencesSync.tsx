import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { savePreferences } from '../auth/account-api'
import { meQuery, type Account } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useThemePref } from '../theme'

type Prefs = Pick<Account, 'locale' | 'theme'>

/**
 * The language and theme follow the account (M1-T07b).
 * - At sign-in (an account new to this page): the account's saved values
 *   apply; an account that never saved any takes this device's and saves
 *   them.
 * - Afterwards a change on this device saves the changed field, and a newer
 *   value from the server (another device or tab, seen on a refetch of the
 *   account) applies here instead of being overwritten.
 * Every comparison is against the values last in sync with the server, never
 * against a render from before an apply took effect (StrictMode runs the
 * effect twice). Signed out, the cookie and localStorage stay the source; an
 * impersonation neither applies nor saves. Renders nothing.
 */
export function PreferencesSync() {
  // From the cache only (as the banner): a public page asks nothing.
  const me = useQuery({ ...meQuery, enabled: false }).data
  const qc = useQueryClient()
  const { locale, setLocale } = useI18n()
  const [theme, setTheme] = useThemePref()
  const synced = useRef<(Prefs & { id: string }) | null>(null)
  // Values this component asked for and that are not in effect yet.
  const awaiting = useRef<Prefs | null>(null)
  // Saves not answered yet. While one is pending, the cached account is
  // older than this device's choice: it is not taken for another device's.
  const pending = useRef(0)
  const account = me && !me.impersonator_id ? me : null

  useEffect(() => {
    if (!account) {
      if (!me) synced.current = null // signed out: the next sign-in starts over
      return
    }
    const apply = (p: Prefs) => {
      if (locale === p.locale && theme === p.theme) return
      awaiting.current = p
      if (locale !== p.locale) setLocale(p.locale)
      if (theme !== p.theme) setTheme(p.theme)
    }
    const save = (prefs: Partial<Prefs>) => {
      pending.current++
      savePreferences(prefs).then(
        (acc) => {
          pending.current--
          // Only the last answer: it has every change (earlier ones are older).
          if (pending.current === 0) qc.setQueryData(meQuery.queryKey, acc)
        },
        () => {
          pending.current-- // best effort: the device keeps its choice
        },
      )
    }
    const s = synced.current
    if (!s || s.id !== account.id) {
      if (account.prefs_saved) {
        synced.current = { id: account.id, locale: account.locale, theme: account.theme }
        apply(account)
      } else {
        synced.current = { id: account.id, locale, theme }
        save({ locale, theme })
      }
      return
    }
    if (awaiting.current) {
      if (locale !== awaiting.current.locale || theme !== awaiting.current.theme) return
      awaiting.current = null
    }
    // A newer value from the server while this device kept the synced one
    // (never while a save of this device is pending).
    const fromServer: Prefs = pending.current > 0 ? { locale, theme } : {
      locale: account.locale !== s.locale && locale === s.locale ? account.locale : locale,
      theme: account.theme !== s.theme && theme === s.theme ? account.theme : theme,
    }
    if (fromServer.locale !== locale || fromServer.theme !== theme) {
      synced.current = { id: account.id, ...fromServer }
      apply(fromServer)
      return
    }
    // A change on this device: save the changed fields.
    const changed: Partial<Prefs> = {}
    if (locale !== s.locale) changed.locale = locale
    if (theme !== s.theme) changed.theme = theme
    if (changed.locale === undefined && changed.theme === undefined) return
    synced.current = { id: account.id, locale, theme }
    save(changed)
  }, [me, account, locale, theme, qc, setLocale, setTheme])

  return null
}
