// The chat's emoji picker (UX3-T05): a button that opens a small grid of a
// static set (no dependency). Used by a message's "Réagir" (the server's
// `reaction_emojis`) and by the composer (COMPOSER_EMOJIS, inserted into the
// text). Closes on a pick, Escape and a click outside.
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { cn } from '../ui/cn'
import { Icon, type IconSize } from '../ui/Icon'

interface Props {
  /** data-testid of the trigger; the popover is `${testId}-list`, each emoji `${testId}-${index}`. */
  testId: string
  /** The trigger's accessible name. */
  label: string
  emojis: readonly string[]
  onPick: (emoji: string) => void
  disabled?: boolean
  triggerClassName?: string
  iconSize?: IconSize
  trigger?: ReactNode
}

export function EmojiPicker({ testId, label, emojis, onPick, disabled, triggerClassName, iconSize = 18, trigger }: Props) {
  const [open, setOpen] = useState(false)
  // Placed against the viewport (a scrolling list would clip it): above the trigger, or below near the top.
  const [position, setPosition] = useState<CSSProperties | null>(null)
  const wrap = useRef<HTMLSpanElement>(null)
  const list = useRef<HTMLDivElement>(null)
  // The focus moves to the first emoji on open; Escape (below) gives it back to the trigger.
  useEffect(() => {
    if (open) list.current?.querySelector<HTMLElement>('button')?.focus()
  }, [open, position])
  useEffect(() => {
    if (!open) return
    const down = (e: MouseEvent) => {
      if (!wrap.current?.contains(e.target as Node)) setOpen(false)
    }
    const close = () => setOpen(false)
    document.addEventListener('mousedown', down)
    window.addEventListener('scroll', close, true)
    window.addEventListener('resize', close)
    return () => {
      document.removeEventListener('mousedown', down)
      window.removeEventListener('scroll', close, true)
      window.removeEventListener('resize', close)
    }
  }, [open])
  return (
    <span
      ref={wrap}
      data-testid={`${testId}-wrap`}
      className="relative inline-flex"
      onKeyDown={(e) => {
        if (e.key === 'Escape' && open) {
          e.stopPropagation()
          setOpen(false)
          wrap.current?.querySelector<HTMLElement>('button')?.focus()
        }
      }}
    >
      <button
        type="button"
        data-testid={testId}
        aria-label={label}
        aria-haspopup="dialog"
        aria-expanded={open}
        disabled={disabled}
        onClick={(e) => {
          if (!open) {
            const r = e.currentTarget.getBoundingClientRect()
            const rtl = getComputedStyle(e.currentTarget).direction === 'rtl'
            const w = document.documentElement.clientWidth
            const inline: CSSProperties = { insetInlineEnd: Math.max(8, rtl ? r.left : w - r.right) }
            setPosition({ ...inline, ...(r.top > 220 ? { bottom: window.innerHeight - r.top + 8 } : { top: r.bottom + 8 }) })
          }
          setOpen((o) => !o)
        }}
        className={cn(
          'grid size-8.5 place-items-center rounded-full text-fg-muted transition-colors duration-150 hover:bg-surface-muted hover:text-fg focus-visible:shadow-glow focus-visible:outline-hidden disabled:opacity-50 motion-reduce:transition-none',
          triggerClassName,
        )}
      >
        {trigger ?? <Icon testId={`${testId}-icon`} name="smile" size={iconSize} />}
      </button>
      {open && (
        <div
          ref={list}
          data-testid={`${testId}-list`}
          onKeyDown={(e) => {
            const keys: Record<string, number> = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: 1, ArrowUp: -1 }
            const items = [...(list.current?.querySelectorAll<HTMLElement>('button') ?? [])]
            const at = items.indexOf(document.activeElement as HTMLElement)
            if (at < 0) return
            const rtl = getComputedStyle(e.currentTarget).direction === 'rtl'
            let next: number
            if (e.key === 'Home') next = 0
            else if (e.key === 'End') next = items.length - 1
            else if (e.key in keys) next = (at + keys[e.key]! * (rtl && e.key.endsWith('t') ? -1 : 1) + items.length) % items.length
            else return
            e.preventDefault()
            items[next]?.focus()
          }}
          role="dialog"
          aria-label={label}
          style={position ?? undefined}
          className={cn(
            'fixed z-50 grid max-w-[min(18rem,90vw)] grid-cols-[repeat(auto-fill,2.25rem)] gap-0.5 rounded-xl border border-border bg-surface p-1.5 shadow-raised',
            emojis.length > 10 ? 'w-72' : 'w-max',
          )}
        >
          {emojis.map((e, i) => (
            <button
              key={e}
              type="button"
              data-testid={`${testId}-${i}`}
              aria-label={e}
              onClick={() => {
                setOpen(false)
                onPick(e)
              }}
              className="grid size-9 place-items-center rounded-lg text-lg hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden"
            >
              {e}
            </button>
          ))}
        </div>
      )}
    </span>
  )
}
