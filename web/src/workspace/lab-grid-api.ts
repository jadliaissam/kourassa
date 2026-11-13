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
import { patchExtension, patchMark, type Lab, type LabExercise, type LabFeedbackStatus, type LabGrid, type LabSubmissionSummary } from './labs-api'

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
    return { ...grid, submissions }
  }
  const student = grid.students.find((s) => s.member_id === e.member_id) ?? grid.submissions.find((s) => s.member_id === e.member_id)
  if (!student) return null
  const cell: LabSubmissionSummary = { id: e.submission_id, exercise_id: e.exercise_id, member_id: e.member_id, name: student.name, rev: e.rev, files: 0, updated_at: at }
  return { ...grid, submissions: [...grid.submissions, cell] }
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
  const listed = new Set(grid.students.map((s) => s.member_id))
  const rows: GridRowData[] = grid.students.map((s) => ({ member_id: s.member_id, name: s.name, former: false, extension: s.extension_until ?? null, cells: cells(s.member_id) }))
  const former = new Map<string, string>()
  for (const s of grid.submissions) if (!listed.has(s.member_id)) former.set(s.member_id, s.name)
  // A reopen of a student no longer listed (M4-T06) shows too: the professor removes it.
  const reopens = new Map((grid.extensions ?? []).map((x) => [x.member_id, x.until]))
  for (const x of grid.extensions ?? []) if (!listed.has(x.member_id)) former.set(x.member_id, x.name)
  for (const [member, name] of [...former].sort((a, b) => a[1].localeCompare(b[1])))
    rows.push({ member_id: member, name, former: true, extension: reopens.get(member) ?? null, cells: cells(member) })
  return rows
}

export const sameGridRow = (a: GridRowData, b: GridRowData) =>
  a.member_id === b.member_id &&
  a.name === b.name &&
  a.former === b.former &&
  a.extension === b.extension &&
  a.cells.length === b.cells.length && a.cells.every((c, i) => c === b.cells[i])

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

function onSubmission(event: SocketEvent, qc: QueryClient) {
  const labId = labOf(event.topic)
  const e = event.data as SubmissionPush | undefined
  if (!labId || !e || e.lab_id !== labId) return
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

const offs = [
  events.on('lab.submission_updated', onSubmission),
  events.on('lab.exercise_released', onReleased),
  events.on('lab.state_changed', onState),
  events.on('lab.feedback_set', onFeedback),
  events.on('lab.extension_set', onExtension),
]
import.meta.hot?.dispose(() => offs.forEach((off) => off()))
