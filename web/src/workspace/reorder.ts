// Reordering a list of ids by the keyboard (one step) or by a drop (UX6-T03).

/** ids with `id` moved one place up (-1) or down (1); null at an edge or when id is not in the list. */
export function moveId(ids: string[], id: string, by: -1 | 1): string[] | null {
  const i = ids.indexOf(id)
  const j = i + by
  if (i < 0 || j < 0 || j >= ids.length) return null
  const next = [...ids]
  ;[next[i], next[j]] = [next[j]!, next[i]!]
  return next
}

/** ids with `from` dropped before (or, with `after`, behind) `target`; null when nothing changes. */
export function dropId(ids: string[], from: string, target: string, after: boolean): string[] | null {
  if (from === target || !ids.includes(from) || !ids.includes(target)) return null
  const rest = ids.filter((id) => id !== from)
  const at = rest.indexOf(target) + (after ? 1 : 0)
  const next = [...rest.slice(0, at), from, ...rest.slice(at)]
  return next.join() === ids.join() ? null : next
}
