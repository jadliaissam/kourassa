// Formatting for the AI usage screens (M9-T06b).
import { useI18n } from '../i18n/i18n-context'
import { INTL_EXTENSION, INTL_TAG } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'

/** "novembre 2026" from "2026-11", in the page's language. */
export function useMonthLabel(): (m: string) => string {
  const { locale } = useI18n()
  const f = new Intl.DateTimeFormat(INTL_TAG[locale] + INTL_EXTENSION, { month: 'long', year: 'numeric', timeZone: 'UTC' })
  return (m) => {
    const [y, mo] = m.split('-').map(Number)
    return y && mo ? f.format(Date.UTC(y, mo - 1, 1)) : m
  }
}

/** USD with 2 to 4 decimals (estimates of small costs stay visible). */
export function useUsd(): (n: number) => string {
  const fmt = useFormat()
  return (n) => fmt.number(n, { style: 'currency', currency: 'USD', minimumFractionDigits: 2, maximumFractionDigits: 4 })
}
