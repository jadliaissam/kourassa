import { createContext, useContext } from 'react'

export type ToastKind = 'info' | 'success' | 'error'

export interface ToastInput {
  message: string
  kind?: ToastKind
  /** Milliseconds before it disappears; 0 keeps it until dismissed. Default 3000 for every kind (TOAST_MS). */
  durationMs?: number
  /** A button in the toast ("Annuler"): runs, then dismisses the toast. It lasts 3 s like any toast (paused while hovered or focused). */
  action?: { label: string; onClick: () => void }
}

export interface ToastApi {
  /** Shows a toast and returns its id. */
  push: (toast: ToastInput) => string
  dismiss: (id: string) => void
}

export const ToastContext = createContext<ToastApi | null>(null)

/** The toast API of the nearest <ToastProvider>. */
export function useToast(): ToastApi {
  const api = useContext(ToastContext)
  if (!api) throw new Error('useToast must be used inside <ToastProvider>')
  return api
}
