import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { TOUCH_TARGET } from './button-styles'
import { cn } from './cn'

const GAP = 8
const MARGIN = 8
/** The pause before a hover-opened panel closes: time to move the pointer onto it (WCAG 1.4.13, hoverable). */
const CLOSE_DELAY = 120

/** The tooltip open now: opening another closes it, so only one shows. */
let closeOpen: (() => void) | null = null

interface TooltipProps {
  /** data-testid of the wrapper; parts are `-trigger` and `-panel`. */
  testId: string
  /** The trigger's accessible name: the same text as the panel, so a screen reader needs no hover. */
  label: string
  /** The panel's content (read-only: it closes when the pointer or the focus leaves). */
  content: ReactNode
  /** The trigger's look (size, shape, tone); the focus ring is added. */
  triggerClassName?: string
  className?: string
  /** The trigger's content: an icon. */
  children: ReactNode
}

/** Whether the button has the focus from the keyboard (a mouse click focuses it too; that is not meant to pin the panel). */
function keyboardFocus(el: HTMLElement | null): boolean {
  if (!el || document.activeElement !== el) return false
  try {
    return el.matches(':focus-visible')
  } catch {
    return false
  }
}

/** Where the panel goes: centred under the trigger (above when there is no room), kept inside the viewport, in logical insets. */
function place(trigger: HTMLElement, panel: HTMLElement): CSSProperties {
  const r = trigger.getBoundingClientRect()
  const vw = document.documentElement.clientWidth
  const vh = window.innerHeight
  // The panel is as wide as its text up to 22rem and never wider than the viewport (set before measuring).
  const maxInlineSize = Math.min(352, vw - 2 * MARGIN)
  panel.style.maxInlineSize = `${maxInlineSize}px`
  // Never taller than the viewport minus the margins: the panel scrolls inside.
  const maxBlockSize = vh - 2 * MARGIN
  panel.style.maxBlockSize = `${maxBlockSize}px`
  const w = panel.offsetWidth
  const h = panel.offsetHeight
  const rtl = getComputedStyle(trigger).direction === 'rtl'
  // `fixed` is relative to the viewport unless an ancestor (a transform, a contain) is its containing block: find the block's origin by placing the panel at 0 and reading where it landed.
  panel.style.insetInlineStart = '0px'
  panel.style.top = '0px'
  const at0 = panel.getBoundingClientRect()
  const originLeft = at0.width > 0 ? at0.left : 0
  const originRight = at0.width > 0 ? at0.right : vw
  const originTop = at0.width > 0 ? at0.top : 0
  // Physical left of the panel, clamped to the viewport, then expressed from the inline-start edge of the containing block.
  const left = Math.max(MARGIN, Math.min(r.left + r.width / 2 - w / 2, vw - w - MARGIN))
  const above = vh - r.bottom < h + GAP + MARGIN && r.top > vh - r.bottom
  const top = Math.max(MARGIN, Math.min(above ? r.top - GAP - h : r.bottom + GAP, vh - h - MARGIN))
  const inline = rtl ? originRight - left - w : left - originLeft
  // Written back now: React sees an unchanged style on a later update and would leave the 0 placed above.
  panel.style.insetInlineStart = `${inline}px`
  panel.style.top = `${top - originTop}px`
  return { maxInlineSize, maxBlockSize, insetInlineStart: inline, top: top - originTop }
}

/**
 * An icon button whose panel opens on hover, on keyboard focus and on tap, and
 * closes on Escape, blur or a tap outside. The trigger carries the text as its
 * `aria-label` (so it is not read twice, the panel is not its description).
 */
export function Tooltip({ testId, label, content, triggerClassName, className, children }: TooltipProps) {
  const [open, setOpen] = useState(false)
  const [style, setStyle] = useState<CSSProperties | null>(null)
  const id = useId()
  const rootRef = useRef<HTMLSpanElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  // The pointer that pressed the trigger and whether the panel was open before the press (a touch focuses, then clicks).
  const pressed = useRef<{ type: string; wasOpen: boolean } | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  // A stable handle for the "only one open" registry (setOpen never changes).
  const [self] = useState(() => () => setOpen(false))
  const cancelClose = () => clearTimeout(timer.current)
  const show = () => {
    cancelClose()
    if (closeOpen && closeOpen !== self) closeOpen()
    closeOpen = self
    setOpen(true)
  }
  const hide = useCallback(() => {
    clearTimeout(timer.current)
    if (closeOpen === self) closeOpen = null
    setOpen(false)
  }, [self])
  useEffect(
    () => () => {
      clearTimeout(timer.current)
      if (closeOpen === self) closeOpen = null
    },
    [self],
  )

  useLayoutEffect(() => {
    if (!open) return
    const update = () => {
      if (triggerRef.current && panelRef.current) setStyle(place(triggerRef.current, panelRef.current))
    }
    update()
    window.addEventListener('resize', update)
    window.addEventListener('scroll', update, true)
    return () => {
      window.removeEventListener('resize', update)
      window.removeEventListener('scroll', update, true)
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    const outside = (e: Event) => {
      if (!rootRef.current?.contains(e.target as Node)) hide()
    }
    // Escape closes it even when the focus is elsewhere (a panel opened by hover only).
    const escape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') hide()
    }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('keydown', escape)
    return () => {
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('keydown', escape)
    }
  }, [open, hide])

  return (
    <span
      ref={rootRef}
      data-testid={testId}
      className={cn('relative inline-flex', className)}
      onPointerEnter={(e) => {
        if (e.pointerType !== 'touch') show()
      }}
      onPointerLeave={(e) => {
        if (e.pointerType === 'touch') return
        // A mouse click focuses the button: that focus must not keep the panel open once the pointer leaves, only a keyboard focus does.
        cancelClose()
        timer.current = setTimeout(() => {
          if (!keyboardFocus(triggerRef.current)) hide()
        }, CLOSE_DELAY)
      }}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && open) {
          e.stopPropagation()
          hide()
        }
      }}
    >
      <button
        ref={triggerRef}
        type="button"
        data-testid={`${testId}-trigger`}
        aria-label={label}
        onPointerDown={(e) => {
          pressed.current = { type: e.pointerType, wasOpen: open }
        }}
        onPointerCancel={() => {
          pressed.current = null
        }}
        onFocus={show}
        onBlur={(e) => {
          if (!rootRef.current?.contains(e.relatedTarget as Node | null)) hide()
        }}
        onClick={() => {
          const p = pressed.current
          pressed.current = null
          // A touch tap toggles from the state before the press (the press focused it); a mouse click keeps it open; Enter toggles.
          if (p ? (p.type === 'mouse' ? true : !p.wasOpen) : !open) show()
          else hide()
        }}
        className={cn('inline-flex items-center justify-center', TOUCH_TARGET, 'focus-visible:shadow-glow focus-visible:outline-hidden', triggerClassName)}
      >
        {children}
      </button>
      {open && (
        <div
          ref={panelRef}
          id={id}
          role="tooltip"
          data-testid={`${testId}-panel`}
          style={style ?? { visibility: 'hidden', top: 0, insetInlineStart: 0 }}
          className="fixed z-40 w-max overflow-y-auto break-words rounded-lg border border-border bg-surface px-3 py-2 text-start text-caption font-normal text-fg shadow-md"
        >
          {content}
        </div>
      )}
    </span>
  )
}
