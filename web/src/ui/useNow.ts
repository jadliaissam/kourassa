// The time a view compares its deadlines with (M4-T06: a lab reopened for a
// student until a date). It is set at mount and again at the earliest of
// the given instants still ahead, so a label or a form that depends on one
// changes on time without any other re-render. A far instant is waited for
// in steps (setTimeout overflows past 2^31 - 1 ms).
import { useEffect, useState } from 'react'

/** The longest single wait (about 24.8 days); a later instant re-arms after it. */
export const MAX_WAIT_MS = 2 ** 31 - 1

/** The next instant after now among untils, or null. */
export function nextExpiry(untils: readonly (string | null | undefined)[], now: number): number | null {
  let next: number | null = null
  for (const u of untils) {
    if (!u) continue
    const at = Date.parse(u)
    if (at > now && (next === null || at < next)) next = at
  }
  return next
}

/** Now (ms), updated at the earliest of untils still ahead; the timer is cleared on unmount. */
export function useNow(untils: readonly (string | null | undefined)[]): number {
  const [now, setNow] = useState(() => Date.now())
  const key = untils.filter(Boolean).join('|')
  useEffect(() => {
    const next = nextExpiry(key.split('|'), now)
    if (next === null) return
    // A little past the instant: the comparison is strict.
    const id = setTimeout(() => setNow(Date.now()), Math.min(Math.max(next - Date.now() + 1, 0), MAX_WAIT_MS))
    return () => clearTimeout(id)
  }, [key, now])
  return now
}
