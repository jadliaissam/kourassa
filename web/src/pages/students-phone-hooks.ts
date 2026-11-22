import { useRef, type MouseEvent, type PointerEvent } from 'react'
import type { BadgeTone } from '../ui/Badge'
import type { GroupKind } from '../workspace/class-members-api'

export const KIND_BADGE: Record<GroupKind, BadgeTone> = { cours: 'accent', td: 'blue', tp: 'pink' }
const LONG_PRESS_MS = 500
const MOVE_SLOP = 10
/** The click that follows a long press's release arrives at once: it is swallowed for this long, then the guard is off. */
const CLICK_GUARD_MS = 400

/**
 * A long press on touch (or a held mouse button): `onLong` fires once and the
 * click that follows the release is swallowed. Put the handlers on the row's
 * container (it outlives the row's change into selection mode); an element
 * with `data-press-ignore` inside it (the row's own buttons) starts no press.
 */
export function useLongPress(onLong: () => void) {
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const guard = useRef<ReturnType<typeof setTimeout> | null>(null)
  const start = useRef<{ x: number; y: number } | null>(null)
  const fired = useRef(false)
  const pointer = useRef('mouse')
  const clear = () => {
    if (timer.current) clearTimeout(timer.current)
    timer.current = null
    start.current = null
  }
  return {
    onPointerDown: (e: PointerEvent) => {
      if (e.button !== 0 || (e.target instanceof Element && e.target.closest('[data-press-ignore]'))) return
      pointer.current = e.pointerType || 'mouse'
      fired.current = false
      if (guard.current) clearTimeout(guard.current)
      start.current = { x: e.clientX, y: e.clientY }
      timer.current = setTimeout(() => {
        fired.current = true
        timer.current = null
        onLong()
      }, LONG_PRESS_MS)
    },
    onPointerMove: (e: PointerEvent) => {
      const s = start.current
      if (s && Math.hypot(e.clientX - s.x, e.clientY - s.y) > MOVE_SLOP) clear()
    },
    onPointerUp: () => {
      clear()
      // A release that makes no click (the finger left the row) must not swallow the next one.
      if (fired.current) guard.current = setTimeout(() => (fired.current = false), CLICK_GUARD_MS)
    },
    onPointerCancel: clear,
    onPointerLeave: clear,
    // The browser's own long-press menu (a link preview) is not wanted on touch; a mouse keeps its menu.
    onContextMenu: (e: MouseEvent) => {
      if (pointer.current !== 'mouse') e.preventDefault()
    },
    onClickCapture: (e: MouseEvent) => {
      if (fired.current) {
        fired.current = false
        e.preventDefault()
        e.stopPropagation()
      }
    },
  }
}
