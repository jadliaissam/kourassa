import { initials as initialsOf } from '../ui/avatar-tone'
import type { Account } from '../auth/session'

/** Up to two letters from the display name (first and last word), else the address's first letter. */
export function initials(account: Pick<Account, 'display_name' | 'email'>): string {
  return initialsOf(account.display_name) || initialsOf(account.email).slice(0, 1) || '?'
}
