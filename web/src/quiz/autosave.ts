// Autosave of a quiz attempt's answers (M3-T08): each change gets the next
// revision of its question; the latest revision goes out over the socket
// (attempt.answer_save), one save per question in flight at a time, so a
// burst of keystrokes (or an outage) costs one save, not one per change.
// The server keeps a save only above its stored revision and acks the
// stored one:
// - the ack of the revision sent, with nothing newer here: saved;
// - a higher stored revision (another device wrote since): this tab's
//   answer is the student's latest act, so it goes again above it;
// - a refusal for good (sequential_locked, invalid_answer, too_many_words): the server's
//   answer is put back;
// - attempt_closed: the attempt is over; other failures are tried again.
// The answers live in sessionStorage too, so a reload during an outage loses
// nothing. Spec: docs/specs/attempts.md (Saving answers and submitting).
import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { isApiError } from '../api/client'
import { attemptQuery, type Answer, type Attempt } from '../auth/student-quizzes-api'
import { SocketError } from '../realtime/socket'
import { useSocket, useSocketState } from '../realtime/socket-context'

export const ANSWER_SAVE = 'attempt.answer_save'

/** How long a failed save waits before it is tried again. */
export const RETRY_MS = 2_000

export interface Entry {
  answer: Answer | null
  rev: number
  saved: boolean
}

export type Entries = Record<string, Entry>

const key = (attemptId: string) => `kourassa.attempt.${attemptId}`

function load(attemptId: string): Entries {
  try {
    const raw = sessionStorage.getItem(key(attemptId))
    const v: unknown = raw ? JSON.parse(raw) : {}
    if (!v || typeof v !== 'object' || Array.isArray(v)) return {}
    const out: Entries = {}
    for (const [q, e] of Object.entries(v as Record<string, unknown>)) {
      const x = e as Partial<Entry> | null
      if (x && typeof x.rev === 'number' && x.rev > 0) out[q] = { answer: x.answer ?? null, rev: x.rev, saved: x.saved === true }
    }
    return out
  } catch {
    return {}
  }
}

function store(attemptId: string, entries: Entries) {
  try {
    sessionStorage.setItem(key(attemptId), JSON.stringify(entries))
  } catch {
    // No storage (a private window): the answers stay in memory and on the server.
  }
}

/** The server's answers, then this tab's where it holds a later revision (not saved yet). */
export function merge(attempt: Attempt, local: Entries): Entries {
  const out: Entries = {}
  for (const s of attempt.answers) out[s.question_id] = { answer: s.answer, rev: s.rev, saved: true }
  for (const [q, l] of Object.entries(local)) {
    if (!attempt.questions.some((x) => x.question_id === q)) continue
    if (l.rev > (out[q]?.rev ?? 0)) out[q] = { ...l, saved: false }
  }
  return out
}

export interface Autosave {
  entries: Entries
  /** Records an answer and saves it. */
  set: (questionId: string, answer: Answer | null) => void
  /** Answers not acked yet. */
  unsaved: number
  /** The last save the server refused for good (its answer was put back): the code. */
  refused: string | null
  /** The attempt is closed on the server (submitted, past its deadline). */
  closed: boolean
  /** Resolves once every answer is saved (or the attempt closed), or rejects after `ms`. */
  flush: (ms: number) => Promise<void>
  /** The revisions to send with the submit. */
  revs: () => Record<string, number>
  /** After the submit: the tab's copy is forgotten and nothing more is kept. */
  forget: () => void
}

export function useAutosave(attempt: Attempt): Autosave {
  const socket = useSocket()
  const qc = useQueryClient()
  const { status } = useSocketState()
  const [entries, setEntries] = useState<Entries>(() => merge(attempt, load(attempt.id)))
  const [refused, setRefused] = useState<string | null>(null)
  const [closed, setClosed] = useState(false)

  // A newer read of the attempt (focus, reconnect) brings answers saved on
  // another device: taken where this tab has nothing newer to send.
  const [seen, setSeen] = useState(attempt.answers)
  if (seen !== attempt.answers) {
    setSeen(attempt.answers)
    setEntries((all) => {
      let next = all
      for (const s of attempt.answers) {
        const cur = all[s.question_id]
        if (!cur || (cur.saved && s.rev > cur.rev)) next = { ...next, [s.question_id]: { answer: s.answer, rev: s.rev, saved: true } }
      }
      return next
    })
  }

  const latest = useRef(entries)
  const inFlight = useRef(new Map<string, number>())
  const waiters = useRef<(() => void)[]>([])
  const disposed = useRef(false)
  const closedRef = useRef(false)
  // pump, for its own retries (a callback cannot name itself).
  const again = useRef<(questionId: string) => void>(() => {})

  const commit = useCallback((next: Entries) => {
    latest.current = next
    setEntries(next)
  }, [])

  useEffect(() => {
    latest.current = entries
    if (!disposed.current) store(attempt.id, entries)
    if (Object.values(entries).every((e) => e.saved)) for (const w of waiters.current.splice(0)) w()
  }, [attempt.id, entries])

  useEffect(() => {
    closedRef.current = closed
    if (closed) for (const w of waiters.current.splice(0)) w()
  }, [closed])

  // Sends the question's latest revision, unless one is already in flight.
  const pump = useCallback(
    (questionId: string) => {
      const e = latest.current[questionId]
      if (!e || e.saved || inFlight.current.has(questionId) || closedRef.current || disposed.current) return
      const sent = e.rev
      inFlight.current.set(questionId, sent)
      socket
        .send<{ question_id: string; rev: number }>(
          ANSWER_SAVE,
          { attempt_id: attempt.id, question_id: questionId, rev: sent, answer: e.answer },
          { timeoutMs: Infinity },
        )
        .then((ack) => {
          inFlight.current.delete(questionId)
          const cur = latest.current[questionId]
          if (!cur) return
          if (ack.rev > sent && ack.rev >= cur.rev) {
            // Another device stored a later revision: this tab's answer goes again, above it.
            commit({ ...latest.current, [questionId]: { ...cur, rev: ack.rev + 1, saved: false } })
          } else if (cur.rev <= ack.rev) {
            commit({ ...latest.current, [questionId]: { ...cur, saved: true } })
            return
          }
          again.current(questionId)
        })
        .catch((err: unknown) => {
          inFlight.current.delete(questionId)
          const code = err instanceof SocketError ? err.code : 'internal'
          if (code === 'attempt_closed' || code === 'not_found') {
            setClosed(true)
          } else if (code === 'sequential_locked' || code === 'invalid_answer' || code === 'too_many_words') {
            // For good: the server's answer comes back (none: the question is empty again).
            setRefused(code)
            void qc.fetchQuery({ ...attemptQuery(attempt.id), staleTime: 0 }).then(
              (fresh) => {
                const s = fresh.answers.find((x) => x.question_id === questionId)
                const rest = Object.fromEntries(Object.entries(latest.current).filter(([q]) => q !== questionId))
                commit(s ? { ...rest, [questionId]: { answer: s.answer, rev: s.rev, saved: true } } : rest)
              },
              () => setTimeout(() => again.current(questionId), RETRY_MS),
            )
          } else if (code !== 'stopped' && code !== 'not_started' && code !== 'session_ended') {
            // A server or network failure: again in a moment. (Stopped: when the socket is back.)
            setTimeout(() => again.current(questionId), RETRY_MS)
          }
        })
    },
    [socket, attempt.id, commit, qc],
  )

  useEffect(() => {
    again.current = pump
  }, [pump])

  // On load and whenever the socket comes back: send what is not saved.
  useEffect(() => {
    if (status === 'idle' || status === 'ended') return
    for (const q of Object.keys(latest.current)) pump(q)
  }, [status, pump])

  const set = useCallback(
    (questionId: string, answer: Answer | null) => {
      const prev = latest.current[questionId]
      commit({ ...latest.current, [questionId]: { answer, rev: (prev?.rev ?? 0) + 1, saved: false } })
      setRefused(null)
      pump(questionId)
    },
    [commit, pump],
  )

  const flush = useCallback(
    (ms: number) =>
      new Promise<void>((resolve, reject) => {
        if (closedRef.current || Object.values(latest.current).every((e) => e.saved)) return resolve()
        const done = () => {
          clearTimeout(timer)
          resolve()
        }
        const timer = setTimeout(() => {
          waiters.current = waiters.current.filter((w) => w !== done)
          reject(new Error('unsaved'))
        }, ms)
        waiters.current.push(done)
      }),
    [],
  )

  const revs = useCallback(() => Object.fromEntries(Object.entries(latest.current).map(([q, e]) => [q, e.rev])), [])

  const forget = useCallback(() => {
    disposed.current = true
    try {
      sessionStorage.removeItem(key(attempt.id))
      sessionStorage.removeItem(`${key(attempt.id)}.at`)
    } catch {
      // Nothing kept.
    }
  }, [attempt.id])

  return { entries, set, unsaved: Object.values(entries).filter((e) => !e.saved).length, refused, closed, flush, revs, forget }
}

/** Whether a submit failed because answers were not saved yet. */
export const isUnsaved = (err: unknown) => isApiError(err) && err.code === 'unsaved_answers'
