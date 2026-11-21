import type { MouseEvent } from 'react'

/** A left click without a modifier: the one a single-page app routes itself (others open a tab, a window...). */
export function isPlainClick(e: MouseEvent): boolean {
  return e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey
}
