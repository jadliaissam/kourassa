// A fake backend for the Supports screen (UX6-T02): the overview read, the
// release writes (PUT per node, POST bulk, PUT settings) and the not-finished
// list, over a small in-memory course.
import type { Account } from '../auth/session'
import type { ReleaseMode, SupportsItem, SupportsNode, SupportsOverview, SupportsState } from '../workspace/materials-api'
import { PROFESSOR, fakeApi, inZone, json, wallToInstant } from './fakeApi'

export const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
export const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '', notify_on_release: true,
}

export interface NodeSpec {
  id: string
  title: string
  mode: ReleaseMode
  opens_at?: string | null
  prerequisite?: { id: string; title: string }
  items?: { id: string; title: string; kind?: string; done?: number }[]
  chapters?: NodeSpec[]
}

export const STUDENTS = 30

function item(spec: NonNullable<NodeSpec['items']>[number], i: number): SupportsItem {
  const done = spec.done ?? 0
  return { id: spec.id, kind: spec.kind ?? 'page', title: spec.title, position: i, done, done_pct: Math.round((done / STUDENTS) * 100), last_done_at: done > 0 ? '2026-11-21T08:00:00Z' : null }
}

export function build(specs: NodeSpec[]): { sections: SupportsNode[]; counts: Record<SupportsState, number> } {
  const counts: Record<SupportsState, number> = { visible: 0, scheduled: 0, hidden: 0, after_item: 0 }
  const make = (s: NodeSpec, parent: SupportsNode | null, position: number): SupportsNode => {
    const state: SupportsState = s.mode === 'scheduled' && s.opens_at && Date.parse(s.opens_at) <= Date.parse('2026-11-22T00:00:00Z') ? 'visible' : s.mode
    const items = (s.items ?? []).map(item)
    const done = items.reduce((n, it) => n + it.done, 0)
    const node: SupportsNode = {
      id: s.id, title: s.title, position,
      release: { mode: s.mode, opens_at: s.opens_at ?? null, released_at: null, prerequisite_item_id: s.prerequisite?.id ?? null, prerequisite_title: s.prerequisite?.title ?? null },
      state,
      visible: state === 'visible' && (parent === null || parent.visible),
      held_by_section: parent !== null && state === 'visible' && !parent.visible,
      items,
      done_pct: items.length ? Math.round((done / (items.length * STUDENTS)) * 100) : null,
      completed_students: items.length ? Math.min(...items.map((i) => i.done)) : null,
    }
    counts[parent && !parent.visible && state === 'visible' ? 'hidden' : state]++
    if (!parent) {
      node.chapters = (s.chapters ?? []).map((c, i) => make(c, node, i))
      node.subtree_completed_students = node.completed_students
    }
    return node
  }
  return { sections: specs.map((s, i) => make(s, null, i)), counts }
}

export interface BackendOptions {
  specs: NodeSpec[]
  zone?: string
  archived?: boolean
  notify?: boolean
  notFinished?: { id: string; display_name: string; email: string }[]
  pageSize?: number
  bulkChanged?: number
  bulkError?: { status: number; code: string }
  overviewDelay?: () => Promise<void>
}

/** Mutable: `specs` change with each write, as the server's state would. */
export function supportsBackend(opts: BackendOptions) {
  const specs = opts.specs
  let notify = opts.notify ?? true
  const find = (id: string) => {
    for (const s of specs) {
      if (s.id === id) return s
      const c = s.chapters?.find((x) => x.id === id)
      if (c) return c
    }
    return undefined
  }
  const overview = (): SupportsOverview => {
    const { sections, counts } = build(specs)
    const visibleItems = sections.filter((s) => s.visible).flatMap((s) => [s, ...(s.chapters ?? [])].filter((n) => n.visible).flatMap((n) => n.items))
    const done = visibleItems.reduce((n, it) => n + it.done, 0)
    const possible = visibleItems.length * STUDENTS
    const nf = counts.visible > 0 ? (opts.notFinished?.length ?? 0) : 0
    return {
      course_id: 'c1', students: STUDENTS, notify_on_release: notify, counts,
      progress: { percent: possible ? Math.round((done / possible) * 100) : null, done, possible, visible_items: visibleItems.length, last_activity_at: done > 0 ? '2026-11-21T08:00:00Z' : null },
      not_finished: { count: nf }, sections,
    }
  }
  const zone = opts.zone ?? 'Africa/Casablanca'
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: zone }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: opts.archived ? '2026-11-01T00:00:00Z' : null } }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/materials/overview': async () => {
        await opts.overviewDelay?.()
        return json(200, overview())
      },
      'GET /app/classes/k/materials/not-finished': (_init, url) => {
        const all = opts.notFinished ?? []
        const size = opts.pageSize ?? 100
        const from = Number(url.searchParams.get('cursor') ?? 0)
        const page = all.slice(from, from + size)
        const next = from + size < all.length ? String(from + size) : ''
        return json(200, { count: all.length, students: page.map((s) => ({ ...s, account_id: `a-${s.id}` })), next })
      },
      'PUT /app/classes/k/materials/settings': (init) => {
        notify = (JSON.parse(String(init!.body)) as { notify_on_release: boolean }).notify_on_release
        return json(200, { notify_on_release: notify })
      },
      'POST /app/classes/k/materials/release': (init) => {
        if (opts.bulkError) return json(opts.bulkError.status, { error: { code: opts.bulkError.code, message: 'x' } })
        const b = JSON.parse(String(init!.body)) as { mode: 'visible' | 'hidden'; section_id?: string }
        const apply = (s: NodeSpec) => {
          s.mode = b.mode
          s.opens_at = null
          s.prerequisite = undefined
          s.chapters?.forEach(apply)
        }
        if (b.section_id) {
          const n = find(b.section_id)
          if (n) apply(n)
        } else specs.forEach(apply)
        const changed = opts.bulkChanged ?? 1
        return json(200, { changed, sections: [] })
      },
      'PUT /app/classes/k/materials/*': (init, url) => {
        const b = JSON.parse(String(init!.body)) as { mode: ReleaseMode; opens_at?: string; prerequisite_item_id?: string }
        const n = find(url.pathname.split('/').pop()!)
        if (n) {
          n.mode = b.mode
          n.opens_at = b.opens_at ? wallToInstant(b.opens_at, zone) : null
          n.prerequisite = b.prerequisite_item_id ? { id: b.prerequisite_item_id, title: 'T' } : undefined
        }
        return json(200, { release: { mode: b.mode, opens_at: null, released_at: null } })
      },
    },
  })
  return inZone(api, zone)
}
