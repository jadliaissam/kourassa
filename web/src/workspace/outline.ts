// The course outline as the content editor reads it (UX6-T03).
import type { MessageKey } from '../i18n/messages'
import type { Section } from './sections-api'

export const OUTLINE_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'outline.error.title',
  invalid_parent: 'outline.error.parent',
  too_many: 'outline.error.tooMany',
  invalid_order: 'outline.error.order',
}

/** The sections and chapters in reading order, with the section's number and the chapter's parent. */
export interface OutlineNode {
  section: Section
  parent: Section | null
  /** The number of the section (a chapter: its section's). */
  number: number
}

export function flattenOutline(tree: Section[]): OutlineNode[] {
  return tree.flatMap((s, i) => [{ section: s, parent: null, number: i + 1 }, ...(s.chapters ?? []).map((c) => ({ section: c, parent: s, number: i + 1 }))])
}


/** What a section holds: its own items and its chapters'. */
export const contentCount = (s: Section) => s.items + (s.chapters ?? []).reduce((n, c) => n + c.items, 0)
