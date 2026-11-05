import { expect } from 'vitest'

/**
 * Asserts that every rendered element carries a data-testid (Roadmap 2.7).
 * The nodes inside a `[data-user-content]` container (rendered Markdown, M2)
 * come from a person's text: the container carries the testid, they are
 * exempt (ROADMAP issue 19).
 */
export function expectEveryElementHasTestId(container: ParentNode) {
  const missing = [...container.querySelectorAll('*')]
    .filter((el) => !el.hasAttribute('data-testid') && !el.parentElement?.closest('[data-user-content]'))
    .map((el) => `<${el.tagName.toLowerCase()}>`)
  expect(missing, 'elements without data-testid').toEqual([])
}

/** Asserts that no data-testid value appears twice in a rendered screen. */
export function expectNoDuplicateTestIds(container: ParentNode) {
  const counts = new Map<string, number>()
  for (const el of container.querySelectorAll('[data-testid]')) {
    const id = el.getAttribute('data-testid')!
    counts.set(id, (counts.get(id) ?? 0) + 1)
  }
  const dupes = [...counts].filter(([, n]) => n > 1).map(([id, n]) => `${id} (x${n})`)
  expect(dupes, 'duplicate data-testid values').toEqual([])
}
