import type { Account } from '../auth/session'

/** Up to two letters from the display name (first and last word), else the address's first letter. */
const segmenter = typeof Intl.Segmenter === 'function' ? new Intl.Segmenter(undefined, { granularity: 'grapheme' }) : null

/** The first user-perceived character (an emoji with modifiers, a letter with its accent). */
function firstGrapheme(word: string): string {
  if (segmenter) return segmenter.segment(word)[Symbol.iterator]().next().value?.segment ?? ''
  return Array.from(word)[0] ?? ''
}

/** A word's initial; the Arabic article ال is skipped (الجدلي → ج). */
function initialOf(word: string): string {
  const w = word.length > 2 && word.startsWith('ال') ? word.slice(2) : word
  return firstGrapheme(w).toLocaleUpperCase()
}

export function initials(account: Pick<Account, 'display_name' | 'email'>): string {
  const words = account.display_name.normalize('NFC').trim().split(/\s+/).filter(Boolean)
  const letters = words.length > 1 ? [words[0]!, words[words.length - 1]!] : words.slice(0, 1)
  const out = letters.map(initialOf).join('')
  return out || initialOf(account.email.normalize('NFC')) || '?'
}
