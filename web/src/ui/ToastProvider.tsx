import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Button } from './Button'
import { cn } from './cn'
import { Icon } from './Icon'
import { ToastContext, type ToastApi, type ToastInput, type ToastKind } from './toast-context'

/** At most this many toasts are shown; a new one pushes the oldest out. */
export const MAX_TOASTS = 3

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
  children: ReactNode
}

/**
 * Hosts the toast viewport (bottom, inline-end) and provides `useToast()`.
 * Toasts stop their countdown while hovered or focused, at most MAX_TOASTS show
 * at once, and the viewport sits above the student bottom tab bar when an
 * AppShell `tabbar` is on screen (it publishes `--bottom-bar-height`).
 */
export function ToastProvider({ testId, dismissLabel, children }: ToastProviderProps) {
  const [items, setItems] = useState<ToastItem[]>([])
  const itemsRef = useRef<ToastItem[]>([])
  const timers = useRef(new Map<string, Timer>())
  const counter = useRef(0)

  const dismiss = useCallback((id: string) => {
    const t = timers.current.get(id)
    if (t?.handle) clearTimeout(t.handle)
    timers.current.delete(id)
    itemsRef.current = itemsRef.current.filter((x) => x.id !== id)
    setItems(itemsRef.current)
  }, [])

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
      itemsRef.current = next.slice(-MAX_TOASTS)
      setItems(itemsRef.current)
      // An action (an undo) stays longer, so a keyboard user can reach it.
      const ms = durationMs ?? (action ? 15000 : kind === 'error' ? 8000 : 5000)
      if (ms > 0) {
        timers.current.set(id, { handle: null, remaining: ms, startedAt: 0 })
        start(id)
      }
      return id
    },
    [start],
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
        data-testid={testId}
        aria-live="polite"
        className="pointer-events-none fixed inset-x-4 bottom-[calc(1rem+var(--bottom-bar-height,0px))] z-50 flex flex-col items-stretch gap-2 sm:inset-x-auto sm:end-4 sm:w-96"
      >
        {items.map((t) => (
          <div
            key={t.id}
            data-testid={`${testId}-item-${t.id}`}
            role={t.kind === 'error' ? 'alert' : 'status'}
            onMouseEnter={pauseAll}
            onMouseLeave={resumeAll}
            onFocus={pauseAll}
            onBlur={resumeAll}
            className={cn(
              'pointer-events-auto flex animate-toast-in items-start gap-3 rounded-xl border bg-surface p-3 text-sm shadow-lg motion-reduce:animate-none',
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
