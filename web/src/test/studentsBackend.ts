import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from './fakeApi'
import type { ClassGroup, StudentList, StudentRow } from '../workspace/class-members-api'
import type { MemberRisk } from '../workspace/risk-api'
import type { SchoolClass } from '../workspace/classes-api'

// The students server of UX4-T01s in memory, for the Students screens' tests (desktop and phone).

export const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}

// The rows have the shape GET /app/classes/{id}/students answers (docs/specs/class-members.md, UX4-T01s).
export const student = (id: string, name: string, over: Partial<StudentRow> = {}): StudentRow => ({
  id, display_name: name, email: `${id}@uh2.ma`, status: 'active', joined_at: '2026-10-30T10:00:00Z', groups: [], muted: false, muted_at: null, muted_until: null,
  matched: null, attendance: { rate: null, attended: 0, counted: 0 }, average: null, participation: { plus: 0, minus: 0, net: 0 }, flags: [], account_active: true, ...over,
})

type Bulk = { member_ids: string[]; [k: string]: unknown }

/** The students server of T01s in memory: filters, sorts, an opaque keyset cursor, counts, and the bulk actions. */
export function backend({ risk = [] as MemberRisk[], archived = false, many = 0, points = false, dm = true, roster = false, empty = false } = {}) {
  const groups: ClassGroup[] = [
    { id: 'td1', kind: 'td', name: 'TD1', members: 0 },
    { id: 'tp1', kind: 'tp', name: 'TP1', members: 0 },
  ]
  let rows: StudentRow[] = empty ? [] : [
    student('m1', 'Amine', { attendance: { rate: 44.4, attended: 4, counted: 9 }, average: 6.8, matched: roster ? false : null }),
    student('m2', 'Salma', { attendance: { rate: 94, attended: 16, counted: 17 }, average: 14.1, participation: { plus: 3, minus: 1, net: 2 }, matched: roster ? true : null }),
    student('m3', 'Youssef', { flags: ['absences'], participation: { plus: 0, minus: 1, net: -1 }, matched: roster ? true : null }),
    ...Array.from({ length: many }, (_, i) => student(`x${String(i).padStart(2, '0')}`, `Étudiant ${String(i).padStart(2, '0')}`)),
  ]
  const pendingRows = [{ id: 'p1', account_id: 'a-p1', display_name: 'Zineb', email: 'p1@uh2.ma', status: 'pending', joined_at: '2026-10-30T10:00:00Z', groups: [] }]
  const reads: URLSearchParams[] = []
  const fail: Record<string, Response> = {}
  const only = (b: Bulk) => rows.filter((r) => b.member_ids.includes(r.id))
  const counts = (): StudentList['counts'] => ({
    all: rows.length,
    pending: pendingRows.length,
    no_group: { cours: rows.length, td: rows.filter((r) => !r.groups.some((g) => g.kind === 'td')).length, tp: rows.filter((r) => !r.groups.some((g) => g.kind === 'tp')).length },
    low_attendance: rows.filter((r) => r.attendance.rate !== null && r.attendance.rate < 70).length,
    low_average: rows.filter((r) => r.average !== null && r.average < 10).length,
    muted: rows.filter((r) => r.muted).length,
    unmatched: rows.filter((r) => r.matched === false).length,
    flagged: rows.filter((r) => r.flags.length > 0).length,
  })
  const sync = () => groups.forEach((g) => (g.members = rows.filter((r) => r.groups.some((x) => x.id === g.id)).length))
  const body = (init: RequestInit | undefined) => JSON.parse(String(init!.body)) as Bulk
  const refuse = (action: string) => fail[action]
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T00:00:00Z' : null } }),
      'GET /app/classes/k/chat': () => json(200, { chat: { class_enabled: true, dm_enabled: dm, read_only: archived ? 'class_archived' : '', channels: [] } }),
      'POST /app/classes/k/groups': (init) => {
        const b = JSON.parse(String(init!.body)) as { kind: ClassGroup['kind']; name: string }
        if (groups.some((g) => g.kind === b.kind && g.name === b.name)) return apiError(409, 'group_exists')
        const g = { id: `g${groups.length + 1}`, kind: b.kind, name: b.name, members: 0 }
        groups.push(g)
        return json(201, { group: g })
      },
      'DELETE /app/classes/k/groups/td1': () => apiError(409, 'group_has_slots'),
      'GET /app/classes/k/groups': () => {
        sync()
        return json(200, { groups })
      },
      'GET /app/classes/k/engagement': () => json(200, { engagement: { enabled: points, leaderboard: false, rules: {}, updated_at: null }, preset: {} }),
      'GET /app/classes/k/engagement/points': () => json(200, { enabled: points, members: rows.map((m, i) => ({ member_id: m.id, total: i + 10, breakdown: [] })) }),
      'GET /app/classes/k/members': () => json(200, { members: pendingRows, next: '' }),
      'GET /app/classes/k/students': (_init, url) => {
        reads.push(url.searchParams)
        const q = url.searchParams
        const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
        let list = rows.filter(
          (r) =>
            (!q.get('group') || r.groups.some((g) => g.id === q.get('group'))) &&
            (!q.get('no_group') || !r.groups.some((g) => g.kind === q.get('no_group'))) &&
            (!q.get('low_attendance') || (r.attendance.rate !== null && r.attendance.rate < 70)) &&
            (!q.get('low_average') || (r.average !== null && r.average < 10)) &&
            (!q.get('muted') || r.muted) &&
            (!q.get('unmatched') || r.matched === false) &&
            (!q.get('flagged') || r.flags.length > 0) &&
            (!q.get('q') || fold(r.display_name + r.email).includes(fold(q.get('q')!))),
        )
        const dir = q.get('dir') === 'desc' ? -1 : 1
        const key = (r: StudentRow) => (q.get('sort') === 'attendance' ? r.attendance.rate : q.get('sort') === 'average' ? r.average : q.get('sort') === 'participation' ? r.participation.net : null)
        list = [...list].sort((a, b) => {
          const x = key(a)
          const y = key(b)
          if (x !== null && y !== null && x !== y) return (x - y) * dir
          if ((x === null) !== (y === null)) return x === null ? 1 : -1
          return a.display_name.localeCompare(b.display_name) * (q.get('sort') === 'name' || !q.get('sort') ? dir : 1)
        })
        const limit = Number(q.get('limit') ?? 10)
        const start = q.get('cursor') ? Number(atob(q.get('cursor')!)) : 0
        const page = list.slice(start, start + limit)
        const end = start + limit
        const out: StudentList = {
          students: page, next: end < list.length ? btoa(String(end)) : '', total: list.length, from: page.length ? start + 1 : 0, counts: counts(), groups: [...groups],
          has_roster: roster, risk_enabled: true, capped: false, low_attendance_threshold: 70, low_average_threshold: 10, server_time: '2026-11-21T10:00:00Z',
        }
        return json(200, out)
      },
      'POST /app/classes/k/students/bulk/group': (init) => {
        const b = body(init) as Bulk & { group_id: string }
        const g = groups.find((x) => x.id === b.group_id)!
        for (const r of only(b)) r.groups = [...r.groups.filter((x) => x.kind !== g.kind), { id: g.id, kind: g.kind, name: g.name }]
        return json(200, { moved: b.member_ids.length })
      },
      'POST /app/classes/k/students/bulk/points': (init) => refuse('points') ?? json(201, { awarded: body(init).member_ids.length, already: 0 }),
      'POST /app/classes/k/students/bulk/mute': (init) => {
        const b = body(init) as Bulk & { muted: boolean }
        for (const r of only(b)) r.muted = b.muted
        return json(200, { changed: b.member_ids.length, unchanged: 0 })
      },
      'POST /app/classes/k/students/bulk/remove': (init) => {
        const b = body(init)
        rows = rows.filter((r) => !b.member_ids.includes(r.id))
        return json(200, { removed: b.member_ids.length, unchanged: 0 })
      },
      'POST /app/classes/k/students/bulk/message': (init) => {
        const b = body(init)
        return refuse('message') ?? json(201, { sent: b.member_ids.length - 1, already: 0, skipped: [{ member_id: b.member_ids[0], reason: 'not_active' }] })
      },
      'GET /app/classes/k/roster': () => json(200, { entries: roster ? [{ id: 'e1' }] : [], next: '', total: roster ? 1 : 0, claimed: 0 }),
      // With roster: Amine (m1) is suggested for the list's entry e1 (TD1); confirming claims it and puts him in TD1.
      'GET /app/classes/k/matches': () => {
        const m1 = rows.find((r) => r.id === 'm1' && r.matched === false)
        const matches = m1
          ? [{ member: { id: 'm1', account_id: 'a-m1', display_name: m1.display_name, alt_name: null, email: m1.email, institutional_id: 'R130045', institutional_email: null },
              entry: { id: 'e1', name: m1.display_name, alt_name: null, institutional_id: 'R13-0045', email: null, groups: [{ id: 'td1', kind: 'td', name: 'TD1' }] }, by: 'id' }]
          : []
        return json(200, { matches, unmatched: [], truncated: false })
      },
      'POST /app/classes/k/matches/confirm': () => {
        rows = rows.map((r) => (r.id === 'm1' ? { ...r, matched: true, groups: [{ id: 'td1', kind: 'td', name: 'TD1' }] } : r))
        return json(200, { matched: { member_id: 'm1', entry_id: 'e1', confirmed_id_kept: false } })
      },
      'GET /app/classes/k/identity-reviews': () => json(200, { reviews: [] }),
      'GET /app/classes/k/risk': () => json(200, { enabled: true, rules: {}, server_time: '', members: risk }),
      'PUT /app/classes/k/members/*/risk/*/snooze': (init) => json(200, { snooze: JSON.parse(String(init!.body)) }),
      'DELETE /app/classes/k/members/*/risk/*/snooze': () => new Response(null, { status: 204 }),
    },
  })
  return { ...api, groups, reads, fail, rows: () => rows }
}

