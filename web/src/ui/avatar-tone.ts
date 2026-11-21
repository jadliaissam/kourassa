// Initials and the stable avatar tone (UX0-T04; UX0-T08 groups the
// formatting helpers and may move these next to them).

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

/**
 * Up to two initials, from the first and the last word: "Salma Bennani" SB,
 * "Youssef El Idrissi" YI, "N. B." NB, "Amina" A. Letters only (an Arabic
 * name keeps its first letters); empty for an empty name.
 */
export function initials(name: string): string {
  const words = name
    .split(/\s+/)
    .map((w) => w.replace(/[^\p{L}\p{N}]/gu, ''))
    .filter(Boolean)
  if (words.length === 0) return ''
  const first = [...words[0]!][0]!
  const last = words.length > 1 ? [...words[words.length - 1]!][0]! : ''
  return (first + last).toLocaleUpperCase()
}
