// A live lab's tools (UX10-T02s's routes, screens in UX10-T04; docs/specs/labs.md
// "Live lab tools"): the professor's room read (help queue, inactivity, auto-release
// threshold, last message), the queue's take and close, the threshold, the message
// to the room and the projector's read; the student's help request and its typing
// signal. The two pushes of the tools (`lab.help_updated`, `lab.room_message`) come
// on the lab's staff channel (`lab:{id}`, ids only: the room is read again) and on
// the student's `user:` topic (their lab is read again); one handler serves both.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { events, type SocketEvent } from '../realtime/registry'
import type { SocketClient } from '../realtime/socket'
import { rowProgress, type GridRowData } from './lab-grid-api'
import { labKey, type Lab } from './labs-api'

/** A pending help request (the queue, oldest first). */
export interface HelpRequest {
  id: string
  member_id: string
  name: string
  exercise_id: string | null
  note: string
  state: 'open' | 'taken'
  taken_by: string | null
  taken_at: string | null
  created_at: string
}

/** The threshold read: the next exercise releases when `answered` of `room` reach `percent`; the ids are null once none is left. */
export interface AutoRelease {
  percent: number
  next_exercise_id: string | null
  previous_exercise_id: string | null
  answered: number
  room: number
}

export interface RoomMessage {
  text: string
  at: string
  until: string
}

export interface Room {
  /** Students of the room: present or late in the lab's session. */
  room: number
  help: HelpRequest[]
  inactive: { member_id: string; since: string }[]
  inactive_after_seconds: number
  auto_release: AutoRelease | null
  message: RoomMessage | null
  server_time: string
}

/** The projector's read: counts only, no name and no note. */
export interface Projection {
  lab_id: string
  title: string
  state: 'draft' | 'open' | 'closed'
  started_at: string | null
  room: number
  /** `title` is null for an exercise the students do not see yet. */
  exercises: {
    id: string
    position: number
    released_at: string | null
    title: string | null
    answered: number
  }[]
  help_waiting: number
  message: RoomMessage | null
  server_time: string
}

export const MESSAGE_MAX = 500

/** The filters of a live room, on top of the lab's own (all, nothing handed in, all handed in). */
export type LiveFilter = 'all' | 'help' | 'idle' | 'behind' | 'none' | 'done'
export const LIVE_FILTERS: LiveFilter[] = ['all', 'help', 'idle', 'behind', 'none', 'done']


/** The exercises students see now, with their number in the lab's order. */
export function releasedExercises(lab: Lab) {
  return lab.exercises_list.map((e, i) => ({ e, n: i + 1 })).filter((x) => x.e.released_at !== null)
}

/** The next exercise to release (the first unreleased one) and the one before it. */
export function nextRelease(lab: Lab) {
  const i = lab.exercises_list.findIndex((e) => e.released_at === null)
  return i < 0 ? null : { next: lab.exercises_list[i]!, n: i + 1, prevN: i }
}

/** The exercise the "behind" filter is about: the one before the latest released (null: fewer than two released). */
export function behindExercise(lab: Lab): number | null {
  const released = lab.exercises_list.map((e, i) => (e.released_at !== null ? i : -1)).filter((i) => i >= 0)
  return released.length >= 2 ? released[released.length - 2]! : null
}

/** The rows a filter keeps. */
export function liveFilterRows(
  rows: GridRowData[],
  filter: LiveFilter,
  ctx: {
    help: Set<string>
    idle: Set<string>
    openEx: boolean[]
    behind: number | null
  },
): GridRowData[] {
  if (filter === 'all') return rows
  return rows.filter((r) => {
    if (filter === 'help') return ctx.help.has(r.member_id)
    if (filter === 'idle') return ctx.idle.has(r.member_id)
    if (filter === 'behind') return ctx.behind !== null && !r.cells[ctx.behind]
    const { answered, total } = rowProgress(r, ctx.openEx)
    return filter === 'none' ? answered === 0 : total > 0 && answered === total
  })
}


const base = (classId: string, labId: string) => `/app/classes/${encodeURIComponent(classId)}/labs/${encodeURIComponent(labId)}`

export const roomKey = (classId: string, labId: string) => ['classes', 'lab-room', classId, labId] as const
export const projectionKey = (classId: string, labId: string) => ['classes', 'lab-projection', classId, labId] as const

/** The room read, again every 30 s (inactivity is computed on read, nothing pushes it). */
export const roomQuery = (classId: string, labId: string, enabled = true) =>
  queryOptions({
    queryKey: roomKey(classId, labId),
    queryFn: ({ signal }) => api.get<Room>(`${base(classId, labId)}/room`, { signal }),
    enabled,
    refetchInterval: 30_000,
  })

export const projectionQuery = (classId: string, labId: string) =>
  queryOptions({
    queryKey: projectionKey(classId, labId),
    queryFn: ({ signal }) => api.get<Projection>(`${base(classId, labId)}/projection`, { signal }),
    refetchInterval: 30_000,
  })

async function again(qc: QueryClient, classId: string, labId: string) {
  await qc.invalidateQueries({ queryKey: roomKey(classId, labId) })
}

/** "Je viens": takes a request (taken by the caller already: unchanged). */
export async function takeHelp(qc: QueryClient, classId: string, labId: string, helpId: string) {
  await api.post(`${base(classId, labId)}/help/${encodeURIComponent(helpId)}/take`, {})
  await again(qc, classId, labId)
}

/** Closes a request as resolved. */
export async function closeHelp(qc: QueryClient, classId: string, labId: string, helpId: string) {
  await api.post(`${base(classId, labId)}/help/${encodeURIComponent(helpId)}/close`, {})
  await again(qc, classId, labId)
}

/** Sets the auto-release threshold (a percentage 1 to 100; null: off); the lab and the room are read again. */
export async function setAutoRelease(qc: QueryClient, classId: string, labId: string, percent: number | null) {
  const { lab } = await api.put<{ lab: Lab }>(`${base(classId, labId)}/auto-release`, { percent })
  qc.setQueryData(labKey(classId, labId), lab)
  await again(qc, classId, labId)
}

/** Sends a message to the room (ephemeral: never stored, shown to the lab's students for 30 min). */
export async function sendRoomMessage(qc: QueryClient, classId: string, labId: string, text: string) {
  await api.post(`${base(classId, labId)}/message`, { text })
  await again(qc, classId, labId)
}

// The student's side (a live lab they are in the room of).
const mine = (classId: string, labId: string) => `/app/me/classes/${encodeURIComponent(classId)}/labs/${encodeURIComponent(labId)}`

/** The student's pending request (`help` of their lab view). */
export interface MyHelp {
  id: string
  exercise_id: string | null
  note: string
  state: 'open' | 'taken'
  taken_at: string | null
  created_at: string
}

export const HELP_NOTE_MAX = 280

/** Asks for help (one pending request per student and lab), about an exercise and with a short note, both optional. */
export async function askHelp(qc: QueryClient, classId: string, labId: string, input: { exercise_id: string | null; note: string }) {
  const body: { exercise_id?: string; note?: string } = {}
  if (input.exercise_id) body.exercise_id = input.exercise_id
  if (input.note.trim() !== '') body.note = input.note.trim()
  await api.post(`${mine(classId, labId)}/help`, body)
  await qc.invalidateQueries({ queryKey: ['me', 'lab', classId, labId] })
}

/** Withdraws the pending request. */
export async function withdrawHelp(qc: QueryClient, classId: string, labId: string) {
  await api.delete(`${mine(classId, labId)}/help`)
  await qc.invalidateQueries({ queryKey: ['me', 'lab', classId, labId] })
}

/**
 * The typing signal (`lab.drafting`, ephemeral): at most one per 15 s per
 * exercise (the server throttles too), only while the socket is online (a
 * frame is never queued for a reconnect), its answer ignored.
 */
const DRAFTING_EVERY = 15_000
const sent = new WeakMap<SocketClient, Map<string, number>>()
export function sendDrafting(socket: SocketClient, classId: string, labId: string, exerciseId: string, now = Date.now()) {
  if (socket.getState().status !== 'online') return
  let m = sent.get(socket)
  if (!m) {
    m = new Map()
    sent.set(socket, m)
  }
  const last = m.get(exerciseId)
  if (last !== undefined && now - last < DRAFTING_EVERY) return
  m.set(exerciseId, now)
  socket.send('lab.drafting', { class_id: classId, lab_id: labId, exercise_id: exerciseId }, { timeoutMs: 5_000 }).catch(() => undefined)
}

// Pushes. On the staff channel the room is read again (a queue change, a threshold release, a message);
// on the student's topic their lab is, for the "Votre professeur arrive" line and the message.
function onTool(event: SocketEvent, qc: QueryClient) {
  if (event.topic.startsWith('lab:')) {
    void qc.invalidateQueries({
      predicate: (q) => q.queryKey[0] === 'classes' && (q.queryKey[1] === 'lab-room' || q.queryKey[1] === 'lab-projection'),
    })
    return
  }
  const e = event.data as { class_id?: string; lab_id?: string } | undefined
  void qc.invalidateQueries({
    queryKey: e?.class_id && e.lab_id ? ['me', 'lab', e.class_id, e.lab_id] : ['me', 'lab'],
  })
}

const offs = [events.on('lab.help_updated', onTool), events.on('lab.room_message', onTool)]
import.meta.hot?.dispose(() => offs.forEach((off) => off()))
