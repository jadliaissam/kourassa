// Pure helpers of the Supports screen (UX6-T02): the release errors, what the
// students see now, the saved after-item rule and the prerequisite candidates.
import type { Formatters } from '../i18n/format'
import type { MessageKey } from '../i18n/messages'
import type { TranslateFn } from '../i18n/translate'
import { prerequisitesFor, type ItemCount, type ItemKind, type MaterialNode, type Prerequisite, type SupportsNode } from '../workspace/materials-api'

export const RELEASE_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_opens_at: 'materials.error.date',
  class_read_only: 'class.error.readOnly',
  invalid_prerequisite: 'materials.error.invalidPrerequisite',
  prerequisite_not_earlier: 'materials.error.prerequisiteNotEarlier',
  prerequisite_hidden: 'materials.error.prerequisiteHidden',
  prerequisite_in_use: 'materials.error.prerequisiteInUse',
}

/** What the students see now, as a badge: its tone and sentence. */
export function nodeStatus(
  node: SupportsNode,
  parent: SupportsNode | null,
  t: TranslateFn,
  fmt: Formatters,
): { tone: 'success' | 'warning' | 'neutral' | 'accent'; text: string } {
  const parentVisible = parent ? parent.visible : true
  const parentHidden = parent ? parent.release.mode === 'hidden' : false
  const mode = node.release.mode
  if (node.visible) return { tone: 'success', text: t('materials.status.visible') }
  if (mode !== 'hidden' && parentHidden) return { tone: 'neutral', text: t('materials.status.parentHidden') }
  if (mode === 'after_item') return { tone: 'warning', text: t('materials.status.afterItem') }
  if (mode === 'scheduled' && node.release.opens_at && parentVisible) return { tone: 'accent', text: t('materials.status.opens', { date: fmt.dateTime(node.release.opens_at) }) }
  if (mode !== 'hidden' && !parentVisible) return { tone: 'neutral', text: t('materials.status.parentHidden') }
  return { tone: 'neutral', text: t('materials.status.hidden') }
}

/** The saved after-item rule, as a sentence ("S'ouvre après « title »"), or null. */
export function nodeRule(node: SupportsNode, t: TranslateFn, fmt: Formatters): string | null {
  if (node.release.mode !== 'after_item') return null
  const title = node.release.prerequisite_title ?? ''
  return node.release.opens_at ? t('materials.rule.afterItemDate', { title, date: fmt.dateTime(node.release.opens_at) }) : t('materials.rule.afterItem', { title })
}

/** The items an after-item release can wait for, from the overview alone. */
export function prerequisitesOf(sections: SupportsNode[]): (nodeId: string) => Prerequisite[] {
  const asNode = (n: SupportsNode): MaterialNode => ({ id: n.id, title: n.title, items: n.items.length, release: n.release, visible: n.visible, chapters: n.chapters?.map(asNode) })
  const nodes = sections.map(asNode)
  const items = new Map<string, ItemCount[]>()
  for (const s of sections) {
    for (const n of [s, ...(s.chapters ?? [])]) {
      items.set(
        n.id,
        n.items.map((it) => ({ id: it.id, section_id: n.id, kind: it.kind as ItemKind, title: it.title, done: it.done })),
      )
    }
  }
  return (nodeId) => prerequisitesFor(nodes, items, nodeId)
}

// A control group starts over from the server's state whenever it changes (a
// save, a refetch, another tab): the select never shows a setting the server lacks.
export const releaseKey = (n: SupportsNode) => `${n.id}:${n.release.mode}:${n.release.opens_at ?? ''}:${n.release.prerequisite_item_id ?? ''}`
