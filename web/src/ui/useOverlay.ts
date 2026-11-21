import { useEffect, useLayoutEffect, useRef, type KeyboardEvent, type RefObject } from 'react'

/**
 * The modal behaviour shared by Dialog (Modal) and BottomSheet, on top of
 * the native <dialog> that useDialog drives. `showModal()` already makes
 * the rest of the page inert and handles Escape in browsers; this hook makes
 * the rest explicit, so it holds in every engine and is testable:
 * - initial focus: `initialFocus`, else the first focusable element inside
 *   (what browsers pick), when the browser left the focus outside;
 * - focus trap: Tab and Shift+Tab wrap inside the dialog instead of leaving
 *   for the browser's toolbar;
 * - Escape closes (not while `busy`, and not when an inner control, such as
 *   an open Menu or a search field, already used the key);
 * - the page behind does not scroll (a counted lock, for stacked overlays);
 * - once the dialog is closed (not before: while it is still open the page
 *   behind is inert), the focus returns to the element that had it before.
 */
const TABBABLE = [
  'a[href]',
  'area[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  'iframe',
  'audio[controls]',
  'video[controls]',
  'summary',
  '[contenteditable]:not([contenteditable="false"])',
  '[tabindex]',
].join(',')

/** The elements Tab reaches inside `root`, in order. */
export function tabbables(root: HTMLElement): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>(TABBABLE)).filter(
    (el) => el.tabIndex >= 0 && !el.closest('[hidden], [inert]') && !(el instanceof HTMLInputElement && el.type === 'radio' && !el.checked && radioGroupHasChecked(root, el)),
  )
}

// Tab stops on the checked radio of a group only.
function radioGroupHasChecked(root: HTMLElement, radio: HTMLInputElement): boolean {
  if (!radio.name) return false
  return Array.from(root.querySelectorAll<HTMLInputElement>('input[type="radio"]')).some((r) => r.name === radio.name && r.checked)
}

let locks = 0
let saved: { overflow: string; paddingInlineEnd: string } | null = null

/** Stops the page from scrolling; the scrollbar's width is kept as padding so nothing shifts. */
export function lockScroll(): () => void {
  const html = document.documentElement
  if (locks === 0) {
    const gap = html.clientWidth > 0 ? window.innerWidth - html.clientWidth : 0
    saved = { overflow: html.style.overflow, paddingInlineEnd: html.style.paddingInlineEnd }
    html.style.overflow = 'hidden'
    if (gap > 0) html.style.paddingInlineEnd = `${gap}px`
  }
  locks++
  let released = false
  return () => {
    if (released) return
    released = true
    locks--
    if (locks === 0 && saved) {
      html.style.overflow = saved.overflow
      html.style.paddingInlineEnd = saved.paddingInlineEnd
      saved = null
    }
  }
}

interface OverlayOptions {
  open: boolean
  onClose: () => void
  busy?: boolean
  initialFocus?: RefObject<HTMLElement | null>
}

export function useOverlay(ref: RefObject<HTMLDialogElement | null>, { open, onClose, busy = false, initialFocus }: OverlayOptions) {
  const latest = useRef({ onClose, busy })
  useEffect(() => {
    latest.current = { onClose, busy }
  })

  // The opener is read before useDialog's showModal() (a passive effect)
  // moves the focus into the dialog.
  const opener = useRef<HTMLElement | null>(null)
  useLayoutEffect(() => {
    if (!open) return
    const active = document.activeElement
    opener.current = active instanceof HTMLElement && !ref.current?.contains(active) ? active : null
  }, [open, ref])

  // Runs after useDialog's showModal() (the caller calls useDialog first).
  useEffect(() => {
    if (!open) return
    const el = ref.current
    const unlock = lockScroll()
    if (initialFocus?.current) initialFocus.current.focus()
    else if (el && !el.contains(document.activeElement)) (tabbables(el)[0] ?? el).focus()
    return unlock
  }, [open, ref, initialFocus])

  // Back to the opener once the dialog is closed, unless the caller moved the
  // focus somewhere on purpose. A passive effect after useDialog's (which
  // calls el.close() when `open` turns false): the opener is no longer inert.
  const wasOpen = useRef(false)
  const restoreFocus = (el: HTMLDialogElement | null) => {
    const back = opener.current
    opener.current = null
    const now = document.activeElement
    const lost = !now || now === document.body || (el?.contains(now) ?? false)
    if (lost && back?.isConnected) back.focus()
  }
  useEffect(() => {
    if (open) {
      wasOpen.current = true
      return
    }
    if (!wasOpen.current) return
    wasOpen.current = false
    restoreFocus(ref.current)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])
  // Unmounted while open: the dialog goes with it.
  useEffect(
    () => () => {
      if (wasOpen.current) restoreFocus(null)
    },
    [],
  )

  return (e: KeyboardEvent<HTMLDialogElement>) => {
    const el = ref.current
    if (!el || e.defaultPrevented) return
    if (e.key === 'Escape' && !e.nativeEvent.isComposing) {
      // Handled here, not by the browser's cancel: the same in every engine.
      e.preventDefault()
      if (!latest.current.busy) latest.current.onClose()
      return
    }
    if (e.key !== 'Tab') return
    const list = tabbables(el)
    const first = list[0]
    const last = list[list.length - 1]
    if (!first || !last) {
      e.preventDefault()
      return
    }
    const active = document.activeElement
    if (e.shiftKey && (active === first || active === el || !el.contains(active))) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && (active === last || !el.contains(active))) {
      e.preventDefault()
      first.focus()
    }
  }
}
