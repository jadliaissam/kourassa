// Initials and the stable avatar tone (UX0-T04, one implementation since
// UX0-T08: the header's account button and the Avatar both use `initials`).

/** The six avatar tones of design-spec §1.2, in the order the hash picks them. */
export const AVATAR_TONES = ['peach', 'green', 'indigo', 'pink', 'blue', 'sand'] as const
export type AvatarTone = (typeof AVATAR_TONES)[number]

/** A stable tone for an id (a member id, else the name): FNV-1a over its UTF-16 units. */
export function avatarTone(key: string): AvatarTone {
  let h = 0x811c9dc5
  for (let i = 0; i < key.length; i++) {
    h ^= key.charCodeAt(i)
    h = Math.imul(h, 0x01000193)
  }
  return AVATAR_TONES[(h >>> 0) % AVATAR_TONES.length]!
}

const segmenter = typeof Intl.Segmenter === 'function' ? new Intl.Segmenter(undefined, { granularity: 'grapheme' }) : null

/** The first user-perceived character (an emoji with modifiers, a letter with its accent). */
function firstGrapheme(word: string): string {
  if (segmenter) return segmenter.segment(word)[Symbol.iterator]().next().value?.segment ?? ''
  return Array.from(word)[0] ?? ''
}

/** A word's initial: leading punctuation is skipped ("(Dr)" D), as is the Arabic article ال (الجدلي ج). */
function initialOf(word: string): string {
  const bare = word.replace(/^[^\p{L}\p{N}\p{Extended_Pictographic}]+/u, '')
  const w = bare.length > 2 && bare.startsWith('ال') ? bare.slice(2) : bare
  return firstGrapheme(w).toLocaleUpperCase()
}

/**
 * Up to two initials, from the first and the last word: "Salma Bennani" SB,
 * "Youssef El Idrissi" YI, "N. B." NB, "Amina" A, "عصام الجدلي" عج. A letter
 * keeps its accent, an emoji its modifiers. Empty for an empty name.
 */
export function initials(name: string): string {
  const words = name.normalize('NFC').trim().split(/\s+/).filter(Boolean)
  const letters = words.length > 1 ? [words[0]!, words[words.length - 1]!] : words.slice(0, 1)
  return letters.map(initialOf).join('')
}
