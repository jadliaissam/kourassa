// A quiz's live progress (M3-T11; backend: internal/attempts/progress.go,
// docs/specs/attempts.md "Live progress"): the class's students with their
// latest attempt, read over REST; the professor's socket attaches to the
// quiz's staff channel (quiz.progress_watch) and each change comes as the
// student's row (attempt.progress), merged into the list.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { events } from '../realtime/registry'
import type { SocketClient } from '../realtime/socket'

/** grading (M5-T01b): submitted, essay or code answers to grade. */
export type ProgressState = 'not_started' | 'in_progress' | 'submitted' | 'grading' | 'scored'

export interface ProgressRow {
  member_id: string
  name: string
  extension_minutes: number
  attempts_used: number
  attempt_id: string | null
  attempt_no?: number
  state: ProgressState
  started_at?: string
  deadline_at?: string
  submitted_at?: string
  answered?: number
  questions?: number
}

export interface ProgressList {
  students: ProgressRow[]
  /** The server's clock when it answered (the time left follows it). */
  server_time: string
  /**
   * This device's clock when that answer arrived (set here, never sent by the
   * server). Kept with server_time through the pushed rows merged in, so the
   * time left goes on counting down between full reads.
   */
  received_at?: number
}

export const progressKey = (quizId: string) => ['quiz-progress', quizId] as const

export const progressQuery = (classId: string, quizId: string) =>
  queryOptions({
    queryKey: progressKey(quizId),
    queryFn: async ({ signal }) => ({
      ...(await api.get<ProgressList>(`/app/classes/${encodeURIComponent(classId)}/quizzes/${encodeURIComponent(quizId)}/progress`, { signal })),
      received_at: Date.now(),
    }),
    staleTime: Infinity,
  })

/** Attaches the connection to the quiz's staff channel, then reads the list (nothing pushed meanwhile is missed). */
export async function watchProgress(socket: SocketClient, qc: QueryClient, quizId: string) {
  cancelLeave()
  await socket.send('quiz.progress_watch', { quiz_id: quizId }, { timeoutMs: 10_000 })
  await qc.invalidateQueries({ queryKey: progressKey(quizId) })
}

// The leave waits a tick and a remount cancels it (StrictMode's mount,
// cleanup, mount would otherwise detach the channel just attached).
let leaveTimer: ReturnType<typeof setTimeout> | undefined

function cancelLeave() {
  clearTimeout(leaveTimer)
  leaveTimer = undefined
}

export function leaveProgress(socket: SocketClient) {
  cancelLeave()
  leaveTimer = setTimeout(() => {
    leaveTimer = undefined
    socket.send('quiz.progress_leave', {}, { timeoutMs: 5_000 }).catch(() => undefined)
  }, 0)
}

/**
 * Merges a pushed row (only the fields it carries) into the list. A row of
 * another attempt than the one shown is taken only when it starts a new one
 * or is a later one: the sweeper may score an older attempt after the next
 * one started.
 */
export function mergeRow(list: ProgressList, row: Partial<ProgressRow> & { member_id: string }): ProgressList {
  return {
    ...list,
    students: list.students.map((s) => {
      if (s.member_id !== row.member_id) return s
      const other = row.attempt_id !== undefined && row.attempt_id !== s.attempt_id
      const later = row.state === 'in_progress' || (row.attempt_no !== undefined && (s.attempt_no === undefined || row.attempt_no > s.attempt_no))
      if (other && !later) return s
      // A new attempt: one more used.
      const fresh = other && row.state === 'in_progress'
      return { ...s, ...row, name: s.name, extension_minutes: row.extension_minutes ?? s.extension_minutes, attempts_used: s.attempts_used + (fresh ? 1 : 0) }
    }),
  }
}

/** The quiz of a staff channel (`assessment:{id}:staff`). */
function quizOf(topic: string): string | null {
  const m = /^assessment:(.+):staff$/.exec(topic)
  return m ? m[1]! : null
}

const off = events.on('attempt.progress', (event, queryClient) => {
  const quizId = quizOf(event.topic)
  if (!quizId) return
  const row = event.data as Partial<ProgressRow> & { member_id: string }
  queryClient.setQueryData<ProgressList>(progressKey(quizId), (prev) => prev && mergeRow(prev, row))
  // A read still in flight may have started before this change and would
  // overwrite it: read again (the in-flight read is cancelled).
  if (queryClient.isFetching({ queryKey: progressKey(quizId) }) > 0) void queryClient.invalidateQueries({ queryKey: progressKey(quizId) })
})
import.meta.hot?.dispose(off)
