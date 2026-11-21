import { useEffect, useId, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from 'react'
import { cn } from './cn'
import { Icon, type IconName } from './Icon'
import { menuItemClass } from './menu-styles'

interface MenuProps {
  /** data-testid of the trigger button; the list is `${testId}-menu`. */
  testId: string
  /** Accessible name of the trigger. */
  label: string
  /** The trigger's content (an icon, initials…). */
  trigger: ReactNode
  triggerClassName?: string
  /** Which edge of the trigger the list aligns to (logical: start/end follow the text direction). */
  align?: 'start' | 'end'
  /** The items; call `close` after an action (MenuItem does it for you). */
  children: (close: () => void) => ReactNode
  /** Above the items, not focusable (a name and an address). */
  header?: ReactNode
  /**
   * Places the list against the viewport instead of the trigger's box (a
   * row action menu inside a scrolling table, whose overflow would clip
   * it). It opens below the trigger, or above it near the bottom of the
   * viewport, and closes when anything scrolls or the window resizes.
   */
  fixed?: boolean
}

/** Room the list needs below the trigger before it opens above instead. */
const FIXED_ROOM = 240

/** The fixed list's position, in logical insets (the trigger's edge in the text direction). */
function fixedPosition(button: HTMLElement, align: 'start' | 'end'): CSSProperties {
  const r = button.getBoundingClientRect()
  const w = document.documentElement.clientWidth
  const h = window.innerHeight
  const rtl = getComputedStyle(button).direction === 'rtl'
  // Distance from the viewport's inline-start or inline-end edge to the trigger's matching edge.
  const inline: CSSProperties =
    align === 'end' ? { insetInlineEnd: rtl ? r.left : w - r.right } : { insetInlineStart: rtl ? w - r.right : r.left }
  const below = h - r.bottom < FIXED_ROOM && r.top > h - r.bottom
  return { ...inline, ...(below ? { bottom: h - r.top + 8 } : { top: r.bottom + 8 }) }
}

/** The focusable items of the list `id`. By id rather than refs: close() is handed to the items during render. */
function itemsOf(id: string): HTMLElement[] {
  return Array.from(document.getElementById(id)?.querySelectorAll<HTMLElement>('[role^="menuitem"]') ?? [])
}

/**
 * A button that opens a list of actions (role menu). Opened from the keyboard
 * (Enter, Space, ArrowDown), the first item takes the focus; opened with a
 * pointer, the focus stays on the button and ArrowDown/ArrowUp enter the list.
 * Arrow keys, Home and End move between the items; Escape, Tab or a click
 * outside closes it and Escape gives focus back to the button.
 */
export function Menu({ testId, label, trigger, triggerClassName, align = 'end', children, header, fixed = false }: MenuProps) {
  const [open, setOpen] = useState(false)
  const [position, setPosition] = useState<CSSProperties | null>(null)
  const id = useId()
  const buttonId = `${id}-button`
  const rootRef = useRef<HTMLDivElement>(null)
  // Whether the opening came from the keyboard: only then does the first item take the focus.
  const fromKeyboard = useRef(false)
  const close = (focusButton = false) => {
    setOpen(false)
    if (focusButton) document.getElementById(buttonId)?.focus()
  }

  // A click or a focus outside closes it.
  useEffect(() => {
    if (!open) return
    const outside = (e: Event) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', outside)
    document.addEventListener('focusin', outside)
    return () => {
      document.removeEventListener('mousedown', outside)
      document.removeEventListener('focusin', outside)
    }
  }, [open])

  // A fixed list closes on any scroll or resize (it would drift from its trigger).
  useEffect(() => {
    if (!open || !fixed) return
    const dismiss = () => setOpen(false)
    window.addEventListener('scroll', dismiss, { capture: true, passive: true })
    window.addEventListener('resize', dismiss)
    return () => {
      window.removeEventListener('scroll', dismiss, { capture: true })
      window.removeEventListener('resize', dismiss)
    }
  }, [open, fixed])

  // The first item takes the focus when the list opens from the keyboard.
  useEffect(() => {
    // A fixed list must not scroll the page as it takes the focus: a scroll closes it.
    if (open && fromKeyboard.current) itemsOf(id)[0]?.focus({ preventScroll: fixed })
  }, [open, id, fixed])

  const onKeyDown = (e: KeyboardEvent) => {
    const list = itemsOf(id)
    const at = list.indexOf(document.activeElement as HTMLElement)
    const move = (i: number) => {
      e.preventDefault()
      list[(i + list.length) % list.length]?.focus()
    }
    if (e.key === 'ArrowDown') move(at + 1)
    else if (e.key === 'ArrowUp') move(at - 1)
    else if (e.key === 'Home') move(0)
    else if (e.key === 'End') move(list.length - 1)
    else if (e.key === 'Escape') {
      e.preventDefault()
      close(true)
    } else if (e.key === 'Tab') setOpen(false)
  }

  return (
    <div data-testid={`${testId}-root`} ref={rootRef} className="relative">
      <button
        id={buttonId}
        type="button"
        data-testid={testId}
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onClick={(e) => {
          // A click from Enter or Space has no pointer press (detail 0).
          fromKeyboard.current = e.detail === 0
          if (fixed) setPosition(fixedPosition(e.currentTarget, align))
          setOpen((o) => !o)
        }}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown' && !open) {
            e.preventDefault()
            fromKeyboard.current = true
            if (fixed) setPosition(fixedPosition(e.currentTarget, align))
            setOpen(true)
          } else if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && open) {
            // Opened with a pointer: the arrows enter the list.
            e.preventDefault()
            const list = itemsOf(id)
            list[e.key === 'ArrowDown' ? 0 : list.length - 1]?.focus()
          } else if (e.key === 'Escape' && open) {
            e.preventDefault()
            setOpen(false)
          }
        }}
        className={cn(
          'inline-flex items-center justify-center rounded-lg transition-[background-color,color,scale] duration-150 ease-out motion-reduce:transition-none',
          'focus-visible:shadow-glow focus-visible:outline-hidden motion-safe:active:scale-95',
          triggerClassName,
        )}
      >
        {trigger}
      </button>
      {open && (
        // The header (a name, an address) sits outside role="menu": a menu holds items only.
        // 244px: the artboards' 230px content-box menus with 6px padding and a 1px border.
        <div
          data-testid={`${testId}-popover`}
          onKeyDown={onKeyDown}
          style={fixed ? (position ?? undefined) : undefined}
          className={cn(
            'z-40 min-w-61 animate-pop-in rounded-xl border border-border bg-surface p-1.5 text-start text-body-sm font-normal text-fg shadow-md motion-reduce:animate-none',
            fixed ? 'fixed' : cn('absolute top-full mt-2', align === 'end' ? 'end-0' : 'start-0'),
          )}
        >
          {header && (
            <div data-testid={`${testId}-menu-header`} className="mb-1.5 border-b border-divider px-3 pt-2 pb-3">
              {header}
            </div>
          )}
          <div id={id} data-testid={`${testId}-menu`} role="menu" aria-label={label}>
            {children(() => close(true))}
          </div>
        </div>
      )}
    </div>
  )
}

interface MenuItemProps {
  testId: string
  onSelect: () => void
  close: () => void
  /** For a choice among several (theme): rendered as menuitemradio with aria-checked. */
  checked?: boolean
  /** A leading 16px icon (`${testId}-icon`). */
  icon?: IconName
  /** `danger`: a destructive action, in red ("Retirer de la classe"). */
  tone?: 'default' | 'danger'
  children: ReactNode
}

/** One action of a Menu; it closes the menu, then runs. */
export function MenuItem({ testId, onSelect, close, checked, icon, tone = 'default', children }: MenuItemProps) {
  return (
    <button
      type="button"
      data-testid={testId}
      role={checked === undefined ? 'menuitem' : 'menuitemradio'}
      aria-checked={checked}
      tabIndex={-1}
      onClick={() => {
        close()
        onSelect()
      }}
      className={cn(menuItemClass, tone === 'danger' && 'text-danger-fg', checked && 'font-semibold text-accent')}
    >
      {icon && <Icon testId={`${testId}-icon`} name={icon} size={16} />}
      {children}
    </button>
  )
}

/** A line between groups of items. */
export function MenuSeparator({ testId }: { testId: string }) {
  return <div data-testid={testId} role="separator" className="-mx-1.5 my-1.5 h-px bg-divider" />
}
