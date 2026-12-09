// Account and security (M1-T07b; backend: internal/auth/account.go): the
// password change and the language and theme saved on the account.
import { api } from '../api/client'
import { namePartsBody, type NameParts } from './name-parts'
import type { Account } from './session'

/** Changes the password; the account's other sessions end. */
export const changePassword = (current: string, next: string) =>
  api.post<{ sessions_ended: number }>('/app/me/password', { current_password: current, new_password: next })

/**
 * Saves the language and/or theme on the account. The caller updates the
 * cached account (PreferencesSync does it once its last save is answered: an
 * earlier answer would bring back older values).
 */
export async function savePreferences(prefs: Partial<Pick<Account, 'locale' | 'theme'>>): Promise<Account> {
  return (await api.put<{ account: Account }>('/app/me/preferences', prefs)).account
}


/** Saves the four class sections pinned on the phone (UX2-T04); the answer is the account. */
export async function savePinnedSections(sections: readonly string[]): Promise<Account> {
  return (await api.put<{ account: Account }>('/app/me/pinned-sections', { sections })).account
}

/**
 * Saves a professor's own names (UX12-T07s, NM-T01; PUT /app/me/name): the
 * four parts (an empty Arabic pair clears the Arabic name). The answer is the
 * account.
 */
export async function saveProfessorNames(names: NameParts): Promise<Account> {
  return (await api.put<{ account: Account }>('/app/me/name', namePartsBody(names))).account
}
