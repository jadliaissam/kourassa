// Autosave of a draft (UX6-T03): a pause after the last edit, one save at a
// time (a change made while one is in flight is saved after it), a flush on
// demand (blur, closing the editor) and when the editor goes away. A failed
// save keeps the draft and the error; the next edit, or a flush, tries again.
import { useEffect, useRef, useState } from 'react'

export type AutosaveStatus = 'saved' | 'dirty' | 'saving' | 'error'

export interface Autosave {
  status: AutosaveStatus
  /** When the last save finished (ms), or null while nothing was saved here. */
  savedAt: number | null
  error: unknown
  /** Saves now, without waiting for the pause. */
  flush: () => void
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

export function useAutosave<T>(draft: T, saved: T, persist: (value: T) => Promise<void>, delay = 1200): Autosave {
  const [status, setStatus] = useState<AutosaveStatus>('saved')
  const [savedAt, setSavedAt] = useState<number | null>(null)
  const [error, setError] = useState<unknown>(null)
  // The draft is compared by value: a new object with the same content is no edit.
  const key = JSON.stringify(draft)
  const latest = useRef(draft)
  const done = useRef(saved)
  const persistRef = useRef(persist)
  const busy = useRef(false)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const alive = useRef(true)
  const runRef = useRef<() => Promise<void>>(() => Promise.resolve())

  useEffect(() => {
    latest.current = draft
    persistRef.current = persist
    runRef.current = async () => {
      if (timer.current) clearTimeout(timer.current)
      timer.current = null
      if (busy.current || same(latest.current, done.current)) return
      const value = latest.current
      busy.current = true
      if (alive.current) setStatus('saving')
      try {
        await persistRef.current(value)
        done.current = value
        if (alive.current) {
          setSavedAt(Date.now())
          setError(null)
          setStatus(same(latest.current, done.current) ? 'saved' : 'dirty')
        }
      } catch (err) {
        busy.current = false
        if (alive.current) {
          setError(err)
          setStatus('error')
        }
        return
      }
      busy.current = false
      // Edited while it was saving: the next save follows after the pause.
      if (!same(latest.current, done.current) && alive.current) timer.current = setTimeout(() => void runRef.current(), delay)
    }
  })

  useEffect(() => {
    if (same(latest.current, done.current)) {
      if (!busy.current) setStatus('saved')
      return
    }
    if (!busy.current) setStatus('dirty')
    if (timer.current) clearTimeout(timer.current)
    timer.current = setTimeout(() => void runRef.current(), delay)
    // `key` is the draft's value: the effect runs on an edit, not on a new object.
  }, [key, delay])

  // Going away with an unsaved draft: one last save (nobody is left to show an error to).
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
      if (timer.current) clearTimeout(timer.current)
      if (!busy.current && !same(latest.current, done.current)) void persistRef.current(latest.current).catch(() => undefined)
    }
  }, [])

  // Closing the tab with an unsaved draft: the browser asks first.
  useEffect(() => {
    if (status === 'saved') return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [status])

  return { status, savedAt, error, flush: () => void runRef.current() }
}
