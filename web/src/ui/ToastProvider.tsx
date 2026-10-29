import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Button } from './Button'
import { cn } from './cn'
import { Icon } from './Icon'
import { ToastContext, type ToastApi, type ToastInput, type ToastKind } from './toast-context'

interface ToastItem {
  id: string
  kind: ToastKind
  message: string
}

const KIND_STYLES: Record<ToastKind, string> = {
  info: 'border-border-strong',
  success: 'border-success-fg',
  error: 'border-danger',
}

interface ToastProviderProps {
  /** data-testid of the viewport; toasts are `${testId}-item-${id}` with `-message` and `-dismiss-${id}`. */
  testId: string
  /** Accessible name of each dismiss button. */
  dismissLabel: string
  children: ReactNode
}

/** Hosts the toast viewport (bottom, inline-end) and provides `useToast()`. */
export function ToastProvider({ testId, dismissLabel, children }: ToastProviderProps) {
  const [items, setItems] = useState<ToastItem[]>([])
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>())
  const counter = useRef(0)

  const dismiss = useCallback((id: string) => {
    clearTimeout(timers.current.get(id))
    timers.current.delete(id)
    setItems((list) => list.filter((t) => t.id !== id))
  }, [])

  const push = useCallback(
    ({ message, kind = 'info', durationMs }: ToastInput) => {
      const id = String(++counter.current)
      setItems((list) => [...list, { id, kind, message }])
      const ms = durationMs ?? (kind === 'error' ? 8000 : 5000)
      if (ms > 0) timers.current.set(id, setTimeout(() => dismiss(id), ms))
      return id
    },
    [dismiss],
  )

  useEffect(() => {
    const live = timers.current
    return () => {
      for (const t of live.values()) clearTimeout(t)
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
        className="pointer-events-none fixed inset-x-4 bottom-4 z-50 flex flex-col items-stretch gap-2 sm:inset-x-auto sm:end-4 sm:w-96"
      >
        {items.map((t) => (
          <div
            key={t.id}
            data-testid={`${testId}-item-${t.id}`}
            role={t.kind === 'error' ? 'alert' : 'status'}
            className={cn(
              'pointer-events-auto flex animate-toast-in items-start gap-3 rounded-lg border bg-surface p-3 text-sm shadow-md',
              KIND_STYLES[t.kind],
            )}
          >
            <p data-testid={`${testId}-message-${t.id}`} className="flex-1 py-1.5">
              {t.message}
            </p>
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
