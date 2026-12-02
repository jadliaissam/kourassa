// A lab's progress grid (M4-T04; backend: internal/labs/grid.go,
// docs/specs/labs.md "Progress grid and channel"): the students × exercises
// read over REST (labSubmissionsQuery); the professor's socket attaches to
// the lab's staff channel (lab.grid_watch) and each change comes ids only:
// lab.submission_updated fills one cell, lab.exercise_released one column, lab.state_changed
// reads the lab again, lab.feedback_set (M4-T05) sets one cell's mark, lab.extension_set (M4-T06) one
// row's reopen. A reconnect attaches again and reads the grid again.
import type { QueryClient } from '@tanstack/react-query'
import { events, type SocketEvent } from '../realtime/registry'
import type { SocketClient } from '../realtime/socket'
import { gradebookKey } from './grading-api'
import { patchExtension, patchMark, type Lab, type LabDrafting, type LabExercise, type LabFeedbackStatus, type LabGrid, type LabSubmissionSummary } from './labs-api'

/** lab.submission_updated: a student's save made a new revision. */
export interface SubmissionPush {
  lab_id: string
  exercise_id: string
  member_id: string
  submission_id: string
  rev: number
}

/** Attaches the connection to the lab's channel, then reads the grid and the lab (nothing pushed meanwhile is missed). */
export async function watchGrid(socket: SocketClient, qc: QueryClient, labId: string) {
  cancelLeave()
  await socket.send('lab.grid_watch', { lab_id: labId }, { timeoutMs: 10_000 })
  await Promise.all([qc.invalidateQueries({ predicate: (q) => isGrid(q.queryKey, labId) }), qc.invalidateQueries({ predicate: (q) => isLab(q.queryKey, labId) })])
}

// The leave waits a tick and a remount cancels it (StrictMode's mount,
// cleanup, mount would otherwise detach the channel just attached).
let leaveTimer: ReturnType<typeof setTimeout> | undefined

function cancelLeave() {
  clearTimeout(leaveTimer)
  leaveTimer = undefined
}

export function leaveGrid(socket: SocketClient) {
  cancelLeave()
  leaveTimer = setTimeout(() => {
    leaveTimer = undefined
    socket.send('lab.grid_leave', {}, { timeoutMs: 5_000 }).catch(() => undefined)
  }, 0)
}

/**
 * Fills one cell from a pushed revision (at: when it was pushed). The other
 * cells keep their objects, so only the changed row re-renders. An older or
 * the same revision changes nothing. A student the grid does not list
 * returns null: the caller reads the grid again.
 */
export function patchCell(grid: LabGrid, e: SubmissionPush, at: string): LabGrid | null {
  const i = grid.submissions.findIndex((s) => s.id === e.submission_id)
  if (i >= 0) {
    const cur = grid.submissions[i]!
    if (cur.rev >= e.rev) return grid
    const submissions = grid.submissions.slice()
    submissions[i] = { ...cur, rev: e.rev, updated_at: at }
    return { ...grid, submissions, drafting: withoutDrafting(grid, e.member_id, e.exercise_id) }
  }
  const student = grid.students.find((s) => s.member_id === e.member_id) ?? grid.submissions.find((s) => s.member_id === e.member_id)
  if (!student) return null
  const cell: LabSubmissionSummary = { id: e.submission_id, exercise_id: e.exercise_id, member_id: e.member_id, name: student.name, rev: e.rev, files: 0, updated_at: at }
  return { ...grid, submissions: [...grid.submissions, cell], drafting: withoutDrafting(grid, e.member_id, e.exercise_id) }
}

/** The grid's drafting signals but the one of this student's exercise (a save ends it); the same list when none matches. */
function withoutDrafting(grid: LabGrid, memberId: string, exerciseId: string): LabDrafting[] | undefined {
  const list = grid.drafting
  if (!list || !list.some((d) => d.member_id === memberId && d.exercise_id === exerciseId)) return list
  return list.filter((d) => !(d.member_id === memberId && d.exercise_id === exerciseId))
}

/** Sets (or renews) one student's drafting signal on an exercise (the `lab.drafting` push); an older or equal instant changes nothing. */
export function patchDrafting(grid: LabGrid, e: LabDrafting): LabGrid {
  const list = grid.drafting ?? []
  const i = list.findIndex((d) => d.member_id === e.member_id && d.exercise_id === e.exercise_id)
  if (i >= 0 && Date.parse(list[i]!.until) >= Date.parse(e.until)) return grid
  const next = i >= 0 ? list.map((d, k) => (k === i ? e : d)) : [...list, e]
  return { ...grid, drafting: next }
}

/** A row of the grid: a student and their latest answer to each exercise (undefined: none). */
export interface GridRowData {
  member_id: string
  name: string
  /** Answered but no longer among the students expected (left the class or the group). */
  former: boolean
  /** The lab reopened for this student until then (M4-T06), past or not; null: none. */
  extension: string | null
  cells: (LabSubmissionSummary | undefined)[]
  /** Per exercise, the instant until which the student is typing an answer (UX10-T01s); null: not. */
  drafting: (string | null)[]
}

/**
 * The grid's rows: the students in the server's order, then anyone who
 * answered, or holds a reopen (M4-T06), and is no longer listed (by name). A cell is the submission's
 * own object, so rows rebuilt after a push compare equal (sameGridRow)
 * except the one whose cell changed.
 */
export function gridRows(grid: LabGrid, exercises: LabExercise[]): GridRowData[] {
  const byCell = new Map(grid.submissions.map((s) => [`${s.member_id}|${s.exercise_id}`, s]))
  const cells = (member: string) => exercises.map((e) => byCell.get(`${member}|${e.id}`))
  const typing = new Map((grid.drafting ?? []).map((d) => [`${d.member_id}|${d.exercise_id}`, d.until]))
  const drafting = (member: string) => exercises.map((e) => typing.get(`${member}|${e.id}`) ?? null)
  const listed = new Set(grid.students.map((s) => s.member_id))
  const rows: GridRowData[] = grid.students.map((s) => ({ member_id: s.member_id, name: s.name, former: false, extension: s.extension_until ?? null, cells: cells(s.member_id), drafting: drafting(s.member_id) }))
  const former = new Map<string, string>()
  for (const s of grid.submissions) if (!listed.has(s.member_id)) former.set(s.member_id, s.name)
  // A reopen of a student no longer listed (M4-T06) shows too: the professor removes it.
  const reopens = new Map((grid.extensions ?? []).map((x) => [x.member_id, x.until]))
  for (const x of grid.extensions ?? []) if (!listed.has(x.member_id)) former.set(x.member_id, x.name)
  for (const [member, name] of [...former].sort((a, b) => a[1].localeCompare(b[1])))
    rows.push({ member_id: member, name, former: true, extension: reopens.get(member) ?? null, cells: cells(member), drafting: drafting(member) })
  return rows
}

export const sameGridRow = (a: GridRowData, b: GridRowData) =>
  a.member_id === b.member_id &&
  a.name === b.name &&
  a.former === b.former &&
  a.extension === b.extension &&
  a.cells.length === b.cells.length &&
  a.cells.every((c, i) => c === b.cells[i]) &&
  a.drafting.every((d, i) => d === b.drafting[i])

/** The exercises students can answer: every one of a normal lab, the released ones of a live lab (UX10-T01s). */
export const openExercises = (lab: Lab): boolean[] => lab.exercises_list.map((e) => lab.kind === 'normal' || e.released_at !== null)

/** A row's answers to the open exercises: how many of how many. */
export function rowProgress(row: GridRowData, open: boolean[]): { answered: number; total: number } {
  let answered = 0
  let total = 0
  open.forEach((o, i) => {
    if (!o) return
    total++
    if (row.cells[i]) answered++
  })
  return { answered, total }
}

/** The lab's figures over the students expected (UX10-T01s's definitions, kept current by the pushes: the grid patches its cells). */
export interface GridStats {
  students: number
  started: number
  finished: number
  notStarted: number
  perExercise: { id: string; open: boolean; answers: number; revised: number }[]
  /** The open exercise with the fewest answers (the first on a tie); null: nobody started, fewer than two open ones, or all equal. */
  hardest: string | null
}

export function gridStats(rows: GridRowData[], lab: Lab): GridStats {
  const open = openExercises(lab)
  const listed = rows.filter((r) => !r.former)
  let started = 0
  let finished = 0
  for (const r of listed) {
    const { answered, total } = rowProgress(r, open)
    if (answered > 0) started++
    if (total > 0 && answered === total) finished++
  }
  const perExercise = lab.exercises_list.map((e, i) => {
    let answers = 0
    let revised = 0
    for (const r of listed) {
      const c = r.cells[i]
      if (!c) continue
      answers++
      if (c.rev > 1) revised++
    }
    return { id: e.id, open: open[i]!, answers, revised }
  })
  const opened = perExercise.filter((x) => x.open)
  let hardest: string | null = null
  if (started > 0 && opened.length >= 2 && opened.some((x) => x.answers !== opened[0]!.answers)) {
    hardest = opened.reduce((min, x) => (x.answers < min.answers ? x : min)).id
  }
  return { students: listed.length, started, finished, notStarted: listed.length - started, perExercise, hardest }
}

/** Marks an exercise released (a live lab's column), once. */
export function releaseColumn(lab: Lab, exerciseId: string, at: string): Lab {
  if (!lab.exercises_list.some((x) => x.id === exerciseId && x.released_at === null)) return lab
  return { ...lab, exercises_list: lab.exercises_list.map((x) => (x.id === exerciseId ? { ...x, released_at: at } : x)) }
}

// Keys: labs-api's labGridKey ['classes', 'lab-submissions', classId, labId]
// and labKey ['classes', 'lab', classId, labId]; the channel names the lab only.
const isGrid = (k: readonly unknown[], labId: string) => k[0] === 'classes' && k[1] === 'lab-submissions' && k[3] === labId
const isLab = (k: readonly unknown[], labId: string) => k[0] === 'classes' && k[1] === 'lab' && k[3] === labId

/** The lab of a staff channel (`lab:{id}`). */
function labOf(topic: string): string | null {
  const m = /^lab:([^:]+)$/.exec(topic)
  return m ? m[1]! : null
}

/**
 * Reads a query again although a read is in flight: the in-flight read is
 * cancelled first (an invalidation alone joins a first read that has no
 * data yet instead of starting a new one, and its answer would stand).
 */
function readAgain(qc: QueryClient, queryKey: readonly unknown[]) {
  void qc
    .cancelQueries({ queryKey, exact: true })
    .then(() => qc.invalidateQueries({ queryKey, exact: true }))
}

/** A live lab's room read and projection (UX10-T04) are read again: a push moved a count they hold. */
function touchLive(qc: QueryClient, labId: string) {
  void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] === 'classes' && (q.queryKey[1] === 'lab-room' || q.queryKey[1] === 'lab-projection') && q.queryKey[3] === labId })
}

function onSubmission(event: SocketEvent, qc: QueryClient) {
  const labId = labOf(event.topic)
  const e = event.data as SubmissionPush | undefined
  if (!labId || !e || e.lab_id !== labId) return
  touchLive(qc, labId)
  for (const q of qc.getQueryCache().findAll({ predicate: (q) => isGrid(q.queryKey, labId) })) {
    const grid = q.state.data as LabGrid | undefined
    // A read still in flight (the first one too, before any data) may have
    // started before this save and would overwrite or miss it: read again.
    const inFlight = q.state.fetchStatus === 'fetching'
    if (inFlight) readAgain(qc, q.queryKey)
    if (!grid) continue
    const next = patchCell(grid, e, event.ts)
    // An unknown student: read again.
    if (next === null && !inFlight) void qc.invalidateQueries({ queryKey: q.queryKey, exact: true })
    if (next !== null && next !== grid) qc.setQueryData(q.queryKey, next)
  }
  // An answer open on screen shows the new revision.
  void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] === 'classes' && q.queryKey[1] === 'lab-submission' && q.queryKey[4] === e.submission_id })
}

function onReleased(event: SocketEvent, qc: QueryClient) {
  const labId = labOf(event.topic)
  const e = event.data as { lab_id?: string; exercise_id?: string } | undefined
  if (!labId || !e?.exercise_id || e.lab_id !== labId) return
  const exercise = e.exercise_id
  // A release (the professor's, or the threshold's) moves the room read's next exercise.
  touchLive(qc, labId)
  for (const q of qc.getQueryCache().findAll({ predicate: (q) => isLab(q.queryKey, labId) })) {
    const lab = q.state.data as Lab | undefined
    // A read in flight may answer from before the release: read again.
    if (q.state.fetchStatus === 'fetching') readAgain(qc, q.queryKey)
    if (lab) qc.setQueryData(q.queryKey, releaseColumn(lab, exercise, event.ts))
  }
}

function onState(event: SocketEvent, qc: QueryClient) {
  const labId = labOf(event.topic)
  if (!labId) return
  touchLive(qc, labId)
  // Opened or closed elsewhere (another screen, the due date): read the lab
  // and the class's list again.
  void qc.invalidateQueries({ predicate: (q) => isLab(q.queryKey, labId) || (q.queryKey[0] === 'classes' && q.queryKey[1] === 'labs') })
  // A graded lab's close turns its column's empty cells missing (M4-T07):
  // the class's gradebook is read again.
  for (const q of qc.getQueryCache().findAll({ predicate: (q) => isLab(q.queryKey, labId) })) {
    const lab = q.state.data as Lab | undefined
    if (lab?.grade) void qc.invalidateQueries({ queryKey: gradebookKey(String(q.queryKey[2])) })
  }
}

/** lab.feedback_set (M4-T05): the owner marked an answer (status none: the mark was removed), on revision rev. */
export interface FeedbackPush {
  lab_id: string
  exercise_id: string
  member_id: string
  submission_id: string
  status: LabFeedbackStatus | 'none'
  rev: number
}

function onFeedback(event: SocketEvent, qc: QueryClient) {
  const labId = labOf(event.topic)
  const e = event.data as FeedbackPush | undefined
  if (!labId || !e || e.lab_id !== labId) return
  const mark = e.status === 'none' ? null : { status: e.status, rev: e.rev }
  for (const q of qc.getQueryCache().findAll({ predicate: (q) => isGrid(q.queryKey, labId) })) {
    const grid = q.state.data as LabGrid | undefined
    if (q.state.fetchStatus === 'fetching') readAgain(qc, q.queryKey)
    if (grid) qc.setQueryData(q.queryKey, patchMark(grid, e.submission_id, mark))
  }
  // An answer open on screen (another tab of the owner's) shows the mark.
  void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] === 'classes' && q.queryKey[1] === 'lab-submission' && q.queryKey[4] === e.submission_id })
}

/** lab.extension_set (M4-T06): the owner reopened the lab for a student until then (null: removed). */
export interface ExtensionPush {
  lab_id: string
  member_id: string
  until: string | null
}

function onExtension(event: SocketEvent, qc: QueryClient) {
  const labId = labOf(event.topic)
  const e = event.data as ExtensionPush | undefined
  if (!labId || !e || e.lab_id !== labId) return
  for (const q of qc.getQueryCache().findAll({ predicate: (q) => isGrid(q.queryKey, labId) })) {
    const grid = q.state.data as LabGrid | undefined
    if (q.state.fetchStatus === 'fetching') readAgain(qc, q.queryKey)
    if (grid) qc.setQueryData(q.queryKey, patchExtension(grid, e.member_id, e.until))
  }
}

/** lab.drafting (UX10-T01s): a student is typing an answer, until the instant (never stored: a signal each 15 s). */
function onDrafting(event: SocketEvent, qc: QueryClient) {
  const labId = labOf(event.topic)
  const e = event.data as LabDrafting | undefined
  if (!labId || !e || e.lab_id !== labId || !e.exercise_id || !e.member_id || !e.until) return
  for (const q of qc.getQueryCache().findAll({ predicate: (q) => isGrid(q.queryKey, labId) })) {
    const grid = q.state.data as LabGrid | undefined
    if (!grid) continue
    const next = patchDrafting(grid, e)
    if (next !== grid) qc.setQueryData(q.queryKey, next)
  }
}

const offs = [
  events.on('lab.submission_updated', onSubmission),
  events.on('lab.exercise_released', onReleased),
  events.on('lab.state_changed', onState),
  events.on('lab.feedback_set', onFeedback),
  events.on('lab.extension_set', onExtension),
  events.on('lab.drafting', onDrafting),
]
import.meta.hot?.dispose(() => offs.forEach((off) => off()))
