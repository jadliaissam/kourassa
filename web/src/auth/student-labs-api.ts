// A student's labs (M4-T02a, M4-T03): a class's normal labs once open and
// its live labs once their session has opened, and one lab with its
// instructions, materials and exercises (a live lab's as released). Spec:
// docs/specs/labs.md.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError } from '../api/client'
import { uploadFile } from '../api/files'
import { events } from '../realtime/registry'
import type { MyHelp, RoomMessage } from '../workspace/lab-live-api'
import type { LabFeedback, LabFile } from '../workspace/labs-api'
// The live tools' pushes (a help request taken, a message to the room) are handled there.
import '../workspace/lab-live-api'

export interface MyLabSummary {
  id: string
  kind: 'live' | 'normal'
  title: string
  state: 'open' | 'closed'
  opens_at: string | null
  closes_at: string | null
  exercises: number
  /** The lab reopened for this student until then (M4-T06), while it runs; null or absent: none. */
  extension_until?: string | null
}

/** A student's latest answer to an exercise (M4-T02b). */
export interface LabAnswer {
  id: string
  rev: number
  text_md: string
  files: LabFile[]
  updated_at: string
  /** The professor's quick feedback (M4-T05); null or absent: none. Cleared once a newer revision was saved. */
  feedback?: LabFeedback | null
}

export interface MyLabExercise {
  id: string
  position: number
  title: string
  body_md: string
  file: LabFile | null
  answer: LabAnswer | null
}

export interface MyLab {
  id: string
  kind: 'live' | 'normal'
  title: string
  /** A live lab: whether the student is checked in, marked present or late in its session (only then they answer); null for a normal lab. */
  present: boolean | null
  body_md: string
  state: 'open' | 'closed'
  opens_at: string | null
  closes_at: string | null
  files: LabFile[]
  exercises: MyLabExercise[]
  /** Reopened for this student until then (M4-T06), while it runs: they answer, closed or not, present or not. Null or absent: none. */
  extension_until?: string | null
  server_time: string
  /** A live lab: the student's pending help request (UX10-T02s); null or absent: none. */
  help?: MyHelp | null
  /** A live lab: the professor's latest message to the room while it holds; null or absent: none. */
  room_message?: RoomMessage | null
}

const root = (classId: string) => `/app/me/classes/${encodeURIComponent(classId)}/labs`

export const myLabsKey = (classId: string) => ['me', 'labs', classId] as const

export const myLabsQuery = (classId: string) =>
  queryOptions({
    queryKey: myLabsKey(classId),
    queryFn: async ({ signal }) => (await api.get<{ labs: MyLabSummary[] }>(root(classId), { signal })).labs,
  })

export const myLabQuery = (classId: string, labId: string) =>
  queryOptions({
    queryKey: ['me', 'lab', classId, labId] as const,
    queryFn: async ({ signal }) => (await api.get<{ lab: MyLab }>(`${root(classId)}/${encodeURIComponent(labId)}`, { signal })).lab,
  })

/** The server's limits on an answer. */
export const ANSWER_MAX = 50_000
export const ANSWER_FILES_MAX = 5
export const ANSWER_FILE_BYTES = 10 * 1024 * 1024

/** Uploads a file sent with a lab answer (purpose lab_submission); resolves to its view. */
export async function uploadAnswerFile(file: File): Promise<LabFile> {
  const f = await uploadFile({ purpose: 'lab_submission', file })
  return { id: f.id, name: f.name, mime: f.mime, size: f.size, url: f.url }
}

/** The outcome of a save: the stored answer, or the one another device stored meanwhile. */
export type SaveResult = { ok: true; answer: LabAnswer } | { ok: false; answer: LabAnswer | null }

/**
 * Saves an answer from revision rev (0: the first); a 409 submission_changed
 * resolves to the stored answer instead of throwing.
 */
export async function saveAnswer(qc: QueryClient, classId: string, labId: string, exerciseId: string, input: { rev: number; text_md: string; file_ids: string[] }): Promise<SaveResult> {
  const path = `${root(classId)}/${encodeURIComponent(labId)}/exercises/${encodeURIComponent(exerciseId)}/submission`
  try {
    const { answer } = await api.put<{ answer: LabAnswer }>(path, input)
    await qc.invalidateQueries({ queryKey: ['me', 'lab', classId, labId] })
    return { ok: true, answer }
  } catch (err) {
    if (isApiError(err) && err.code === 'submission_changed') {
      await qc.invalidateQueries({ queryKey: ['me', 'lab', classId, labId] })
      const body = err.body as { answer?: LabAnswer | null } | undefined
      return { ok: false, answer: body?.answer ?? null }
    }
    throw err
  }
}

// Live (M4-T05): the professor marked one of the student's answers (or
// removed the mark): a stored event on their user: topic, ids and the
// status only ({class_id, lab_id, exercise_id, submission_id, status}); the
// lab is read again for the mark and its comment.
const offFeedback = events.on('lab.feedback', (event, queryClient) => {
  const e = event.data as { class_id?: string; lab_id?: string } | undefined
  void queryClient.invalidateQueries({ queryKey: e?.class_id && e.lab_id ? ['me', 'lab', e.class_id, e.lab_id] : ['me', 'lab'] })
})
import.meta.hot?.dispose(offFeedback)

// Live (M4-T06): the professor reopened a lab for the student (or removed
// it): its handler lives in student-classes-api.ts (loaded with the class
// list, whose "TP en cours" badge it changes, M4-T09b).
