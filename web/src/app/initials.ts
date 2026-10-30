import type { Account } from '../auth/session'

/** Up to two letters from the display name (first and last word), else the address's first letter. */
export function initials(account: Pick<Account, 'display_name' | 'email'>): string {
  const words = account.display_name.trim().split(/\s+/).filter(Boolean)
  const letters = words.length > 1 ? [words[0]!, words[words.length - 1]!] : words.slice(0, 1)
  const out = letters.map((w) => Array.from(w)[0]!.toLocaleUpperCase()).join('')
  return out || (Array.from(account.email)[0] ?? '?').toLocaleUpperCase()
}
