import { useFormat } from '../i18n/time-zone'

/** A rate as a percentage ("87 %"), or a dash without any session (M1-T19). */
export function useRate() {
  const fmt = useFormat()
  return (r: number | null) => (r === null ? '–' : fmt.percent(r, 0))
}
