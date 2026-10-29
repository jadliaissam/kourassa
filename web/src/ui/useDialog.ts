import { useEffect, useRef, type MouseEvent } from 'react'

/**
 * Drives a native <dialog> from React state: `open` opens it modally, closing
 * (Esc, the form method, or `open=false`) calls `onClose`. A click on the
 * backdrop (the <dialog> element itself, outside its panel) also closes it.
 */
export function useDialog(open: boolean, onClose: () => void) {
  const ref = useRef<HTMLDialogElement>(null)
  const onCloseRef = useRef(onClose)
  useEffect(() => {
    onCloseRef.current = onClose
  })

  useEffect(() => {
    const el = ref.current
    if (!el) return
    if (open && !el.open) el.showModal()
    if (!open && el.open) el.close()
  }, [open])

  useEffect(() => {
    const el = ref.current
    if (!el) return
    const onNativeClose = () => onCloseRef.current()
    el.addEventListener('close', onNativeClose)
    return () => el.removeEventListener('close', onNativeClose)
  }, [])

  const onBackdropClick = (e: MouseEvent<HTMLDialogElement>) => {
    if (e.target === e.currentTarget) onCloseRef.current()
  }
  return { ref, onBackdropClick }
}
