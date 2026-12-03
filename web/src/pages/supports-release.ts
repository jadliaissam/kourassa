// Pure helpers of the Supports screen (UX6-T02, redesigned in UX6-T05): the
// release errors, the state the students see for a node (its own setting, or
// the one it inherits from its parent), the saved after-item rule, the quick
// dates of the schedule popover and the prerequisite candidates.
import type { Formatters } from '../i18n/format'
import type { MessageKey } from '../i18n/messages'
import type { TranslateFn } from '../i18n/translate'
import { prerequisitesFor, type ItemCount, type ItemKind, type MaterialNode, type Prerequisite, type SupportsItem, type SupportsNode, type SupportsState } from '../workspace/materials-api'

export const RELEASE_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_opens_at: 'materials.error.date',
  class_read_only: 'class.error.readOnly',
  invalid_prerequisite: 'materials.error.invalidPrerequisite',
  prerequisite_not_earlier: 'materials.error.prerequisiteNotEarlier',
  prerequisite_hidden: 'materials.error.prerequisiteHidden',
  prerequisite_in_use: 'materials.error.prerequisiteInUse',
}

/** What the students see for a node: its state, the date it carries, and whether a parent imposes it. */
export interface Eff {
  state: SupportsState
  /** `scheduled`: the opening date; `after_item`: the optional "not before" date. */
  opensAt: string | null
  inherited: boolean
}

// How restrictive a state is: a parent that is more restrictive than its child wins.
const RANK: Record<SupportsState, number> = { visible: 0, scheduled: 1, after_item: 2, hidden: 3 }

/** The design's `eff()`: a node follows its parent when the parent is more restrictive, or opens later. */
export function effective(node: SupportsNode, parent: Eff | null): Eff {
  const own: Eff = { state: node.state, opensAt: node.release.opens_at, inherited: false }
  if (!parent) return own
  if (RANK[parent.state] > RANK[own.state]) return { ...parent, inherited: true }
  if (parent.state === 'scheduled' && own.state === 'scheduled' && (parent.opensAt ?? '') > (own.opensAt ?? '')) return { ...parent, inherited: true }
  return own
}

/** An item has no setting of its own (owner decision, 2026-12-02): it shows what its section or chapter shows. */
export function itemEff(parent: Eff): Eff {
  return { ...parent, inherited: parent.state !== 'visible' }
}

export type PillTone = 'success' | 'warning' | 'neutral' | 'accent'

export interface Pill {
  tone: PillTone
  icon: 'eye' | 'eyeOff' | 'clock' | 'lock' | 'unlock'
  text: string
  tip: string
}

/** The status pill of a node or an item: text, tone, icon (a lock when inherited) and its tooltip. */
export function pillOf(e: Eff, t: TranslateFn, fmt: Formatters): Pill {
  const date = e.opensAt ? fmt.dateTime(e.opensAt) : ''
  if (e.state === 'visible') return { tone: 'success', icon: e.inherited ? 'lock' : 'eye', text: t('materials.status.visible'), tip: t('materials.tip.visible') }
  if (e.state === 'hidden') {
    return { tone: 'neutral', icon: e.inherited ? 'lock' : 'eyeOff', text: t('materials.status.hidden'), tip: t(e.inherited ? 'materials.tip.inheritedHidden' : 'materials.tip.hidden') }
  }
  if (e.state === 'after_item') {
    return { tone: 'warning', icon: e.inherited ? 'lock' : 'unlock', text: t('materials.status.afterItem'), tip: t(e.inherited ? 'materials.tip.inheritedAfterItem' : 'materials.tip.afterItem') }
  }
  return {
    tone: 'accent',
    icon: e.inherited ? 'lock' : 'clock',
    text: date ? t('materials.status.opens', { date }) : t('materials.status.scheduled'),
    tip: t(e.inherited ? 'materials.tip.inheritedScheduled' : 'materials.tip.scheduled', { date }),
  }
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

export interface QuickPick {
  key: 'tomorrow' | 'monday' | 'week'
  /** `YYYY-MM-DD`. */
  date: string
  /** `HH:MM`. */
  time: string
}

/**
 * The schedule popover's quick dates, from today's date in the org's zone
 * (`YYYY-MM-DD`): tomorrow, the next Monday and in a week, each at 8:00. The
 * Monday is left out when it is tomorrow or the same day as "in a week".
 */
export function quickPicks(today: string): QuickPick[] {
  const base = Date.parse(`${today}T00:00:00Z`)
  const at = (days: number) => new Date(base + days * 86_400_000).toISOString().slice(0, 10)
  const toMonday = (8 - new Date(base).getUTCDay()) % 7 || 7
  const picks: QuickPick[] = [{ key: 'tomorrow', date: at(1), time: '08:00' }]
  if (toMonday !== 1 && toMonday !== 7) picks.push({ key: 'monday', date: at(toMonday), time: '08:00' })
  picks.push({ key: 'week', date: at(7), time: '08:00' })
  return picks
}

/** The counts the filter tabs show: sections and chapters by the state their students see. */
export function tally(sections: SupportsNode[]): Record<SupportsState | 'all', number> {
  const counts = { all: 0, visible: 0, scheduled: 0, after_item: 0, hidden: 0 }
  for (const s of sections) {
    const se = effective(s, null)
    counts.all++
    counts[se.state]++
    for (const c of s.chapters ?? []) {
      counts.all++
      counts[effective(c, se).state]++
    }
  }
  return counts
}

/** Every item under a section: its own and its chapters'. */
export function sectionItems(s: SupportsNode): SupportsItem[] {
  return [...s.items, ...(s.chapters ?? []).flatMap((c) => c.items)]
}
