import { useEffect, useRef, type MouseEvent } from 'react'

/**
 * Drives a native <dialog> from React state: `open` opens it modally. The user
 * closing it (Esc, a backdrop click) calls `onClose` exactly once; closing it
 * because `open` became false does not call `onClose` again. A click only
 * closes when it both started and ended on the backdrop (the <dialog> element
 * itself, outside its panel), so dragging a text selection out of the panel
 * does not dismiss it.
 *
 * While `keepOpen` is true (a busy Modal), a close the parent did not ask for
 * reopens the dialog instead of reporting it: Chrome closes a modal on a second
 * Esc without user activation even when `cancel` is prevented.
 */
export function useDialog(open: boolean, onClose: () => void, keepOpen = false) {
  const ref = useRef<HTMLDialogElement>(null)
  const onCloseRef = useRef(onClose)
  const keepOpenRef = useRef(keepOpen)
  const openRef = useRef(open)
  // Close events still owed by programmatic el.close() calls: browsers fire
  // `close` in a later task, so the listener must know to skip them.
  const programmatic = useRef(0)
  const pressedOnBackdrop = useRef(false)
  useEffect(() => {
    onCloseRef.current = onClose
    keepOpenRef.current = keepOpen
    openRef.current = open
  })

  useEffect(() => {
    const el = ref.current
    if (!el) return
    if (open && !el.open) el.showModal()
    if (!open && el.open) {
      programmatic.current++
      el.close()
    }
  }, [open])

  useEffect(() => {
    const el = ref.current
    if (!el) return
    const onNativeClose = () => {
      if (programmatic.current > 0) {
        programmatic.current--
        return
      }
      // The parent already closed it (open is false): nothing to reopen or report.
      if (!openRef.current) return
      if (keepOpenRef.current) {
        if (el.isConnected && !el.open) el.showModal()
        return
      }
      onCloseRef.current()
    }
    el.addEventListener('close', onNativeClose)
    return () => el.removeEventListener('close', onNativeClose)
  }, [])

  const onBackdropMouseDown = (e: MouseEvent<HTMLDialogElement>) => {
    pressedOnBackdrop.current = e.target === e.currentTarget
  }
  const onBackdropClick = (e: MouseEvent<HTMLDialogElement>) => {
    const started = pressedOnBackdrop.current
    pressedOnBackdrop.current = false
    if (started && e.target === e.currentTarget && !keepOpenRef.current) onCloseRef.current()
  }
  return { ref, onBackdropClick, onBackdropMouseDown }
}
