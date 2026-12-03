import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type FocusEvent, type ReactNode } from 'react'
import { Button } from './Button'
import { cn } from './cn'
import { Icon } from './Icon'
import { ToastContext, type ToastApi, type ToastInput, type ToastKind } from './toast-context'

/** At most this many toasts are shown; a new one pushes the oldest out. */
export const MAX_TOASTS = 3

/** Every toast (info, error, or with an action) disappears after 3 s, paused while hovered or focused (owner, 2026-12-03). */
export const TOAST_MS = 3000

interface ToastItem {
  id: string
  kind: ToastKind
  message: string
  action?: ToastInput['action']
}

interface Timer {
  handle: ReturnType<typeof setTimeout> | null
  remaining: number
  startedAt: number
}

const KIND_STYLES: Record<ToastKind, string> = {
  info: 'border-border-strong',
  success: 'border-success-fg',
  error: 'border-danger',
}

interface ToastProviderProps {
  /** data-testid of the viewport; toasts are `${testId}-item-${id}` with `-message-${id}`, `-action-${id}` and `-dismiss-${id}`. */
  testId: string
  /** Accessible name of each dismiss button. */
  dismissLabel: string
  /** Accessible name of the toasts' region ("Notifications"), so a screen reader can find them. */
  regionLabel: string
  children: ReactNode
}

/**
 * Hosts the toast viewport (bottom, inline-end) and provides `useToast()`.
 * Toasts stop their countdown while hovered or focused, at most MAX_TOASTS show
 * at once, and the viewport sits above the student bottom tab bar when an
 * AppShell `tabbar` is on screen (it publishes `--bottom-bar-height`).
 *
 * The viewport is a named region and its one live region (polite): a toast
 * added to it is read once, no per-toast role. Dismissing the toast that holds
 * the focus moves it to the next toast (else the previous one), or back to
 * where it was before it entered the toasts (ui-components/persistent-toast-notifications).
 */
export function ToastProvider({ testId, dismissLabel, regionLabel, children }: ToastProviderProps) {
  const [items, setItems] = useState<ToastItem[]>([])
  const itemsRef = useRef<ToastItem[]>([])
  const timers = useRef(new Map<string, Timer>())
  const counter = useRef(0)
  const regionRef = useRef<HTMLDivElement>(null)
  // Where the focus was before it entered the toasts, and where it goes after a dismiss.
  const returnFocus = useRef<HTMLElement | null>(null)
  const focusAfter = useRef<{ toast: string } | 'back' | null>(null)
  const moving = useRef(false)

  /** Replaces the shown toasts; if a removed one holds the focus, it goes to the toast now in its place (else the one before), or back. */
  const replaceItems = useCallback((next: ToastItem[]) => {
    const prev = itemsRef.current
    const at = prev.findIndex((x) => !next.includes(x) && regionRef.current?.querySelector(`[data-toast-id="${x.id}"]`)?.contains(document.activeElement))
    if (at >= 0) {
      const kept = prev.slice(at + 1).find((x) => next.includes(x)) ?? prev.slice(0, at).reverse().find((x) => next.includes(x))
      focusAfter.current = kept ? { toast: kept.id } : 'back'
    }
    itemsRef.current = next
    setItems(next)
  }, [])

  const dismiss = useCallback(
    (id: string) => {
      const t = timers.current.get(id)
      if (t?.handle) clearTimeout(t.handle)
      timers.current.delete(id)
      replaceItems(itemsRef.current.filter((x) => x.id !== id))
    },
    [replaceItems],
  )

  // After a dismiss that removed the focused toast: the focus goes on (see dismiss).
  useLayoutEffect(() => {
    const to = focusAfter.current
    if (!to) return
    focusAfter.current = null
    if (to === 'back') {
      const back = returnFocus.current
      returnFocus.current = null
      if (back?.isConnected) back.focus()
      return
    }
    // The removed toast took the focus with it, so this focus comes from nowhere: keep returnFocus.
    moving.current = true
    regionRef.current?.querySelector<HTMLElement>(`[data-toast-id="${to.toast}"] [data-toast-dismiss]`)?.focus()
    moving.current = false
  }, [items])

  const onRegionFocus = (e: FocusEvent<HTMLDivElement>) => {
    const from = e.relatedTarget as HTMLElement | null
    if (!moving.current && !e.currentTarget.contains(from)) returnFocus.current = from
  }

  const start = useCallback(
    (id: string) => {
      const t = timers.current.get(id)
      if (!t || t.handle) return
      t.startedAt = Date.now()
      t.handle = setTimeout(() => dismiss(id), t.remaining)
    },
    [dismiss],
  )

  const pauseAll = useCallback(() => {
    for (const t of timers.current.values()) {
      if (!t.handle) continue
      clearTimeout(t.handle)
      t.handle = null
      t.remaining = Math.max(t.remaining - (Date.now() - t.startedAt), 1000)
    }
  }, [])

  const resumeAll = useCallback(() => {
    for (const id of timers.current.keys()) start(id)
  }, [start])

  const push = useCallback(
    ({ message, kind = 'info', durationMs, action }: ToastInput) => {
      const id = String(++counter.current)
      const next = [...itemsRef.current, { id, kind, message, action }]
      for (const dropped of next.slice(0, Math.max(next.length - MAX_TOASTS, 0))) {
        const t = timers.current.get(dropped.id)
        if (t?.handle) clearTimeout(t.handle)
        timers.current.delete(dropped.id)
      }
      // A pushed-out toast that holds the focus hands it on like a dismiss.
      replaceItems(next.slice(-MAX_TOASTS))
      // An action (an undo) stays longer, so a keyboard user can reach it.
      const ms = durationMs ?? TOAST_MS
      if (ms > 0) {
        timers.current.set(id, { handle: null, remaining: ms, startedAt: 0 })
        start(id)
      }
      return id
    },
    [start, replaceItems],
  )

  useEffect(() => {
    const live = timers.current
    return () => {
      for (const t of live.values()) if (t.handle) clearTimeout(t.handle)
      live.clear()
    }
  }, [])

  const api = useMemo<ToastApi>(() => ({ push, dismiss }), [push, dismiss])

  return (
    <ToastContext value={api}>
      {children}
      <div
        ref={regionRef}
        data-testid={testId}
        role="region"
        aria-label={regionLabel}
        aria-live="polite"
        onFocus={onRegionFocus}
        className="pointer-events-none fixed inset-x-4 bottom-[calc(1rem+var(--bottom-bar-height,0px))] z-50 flex flex-col items-stretch gap-2 sm:inset-x-auto sm:end-4 sm:w-96"
      >
        {items.map((t) => (
          <div
            key={t.id}
            data-testid={`${testId}-item-${t.id}`}
            data-toast-id={t.id}
            data-kind={t.kind}
            onMouseEnter={pauseAll}
            onMouseLeave={resumeAll}
            onFocus={pauseAll}
            onBlur={resumeAll}
            className={cn(
              'pointer-events-auto flex animate-toast-in items-start gap-3 rounded-xl border bg-surface p-3 text-sm shadow-md motion-reduce:animate-none',
              KIND_STYLES[t.kind],
            )}
          >
            <p data-testid={`${testId}-message-${t.id}`} className="flex-1 py-1.5">
              {t.message}
            </p>
            {t.action && (
              <Button
                testId={`${testId}-action-${t.id}`}
                variant="secondary"
                size="sm"
                onClick={() => {
                  t.action!.onClick()
                  dismiss(t.id)
                }}
              >
                {t.action.label}
              </Button>
            )}
            <Button
              testId={`${testId}-dismiss-${t.id}`}
              variant="ghost"
              size="icon"
              className="-me-1 -mt-1 size-8"
              aria-label={dismissLabel}
              data-toast-dismiss=""
              onClick={() => dismiss(t.id)}
            >
              <Icon testId={`${testId}-dismiss-icon-${t.id}`} name="close" className="size-4" />
            </Button>
          </div>
        ))}
      </div>
    </ToastContext>
  )
}
