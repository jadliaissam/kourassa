import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect, useState } from 'react'

export interface GoogleReturn {
  result?: 'linked' | 'reauthenticated'
  /** The redirect's `google_error` code. */
  error?: string
}

function read(search: object): GoogleReturn {
  const s = search as Record<string, unknown>
  return {
    result: s.google === 'linked' || s.google === 'reauthenticated' ? s.google : undefined,
    error: typeof s.google_error === 'string' ? s.google_error : undefined,
  }
}

/**
 * What the Google redirect said, as of the first render. With `strip`, the
 * parameters then leave the address bar, so a reload does not repeat them.
 */
export function useGoogleReturn(strip = false): GoogleReturn {
  const search = useRouterState({ select: (s) => s.location.search })
  const [back] = useState(() => read(search))
  const navigate = useNavigate()
  const present = Boolean(back.result || back.error)
  useEffect(() => {
    if (!strip || !present) return
    const drop = (s: object) => ({ ...s, google: undefined, google_error: undefined })
    void navigate({ to: '.', search: drop as never, hash: true, replace: true })
  }, [strip, present, navigate])
  return back
}
