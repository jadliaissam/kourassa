import type { ReactNode } from 'react'
import { cn } from './cn'

interface KbdProps {
  testId: string
  /** Hidden from assistive tech: a hint next to a control that declares aria-keyshortcuts. */
  decorative?: boolean
  className?: string
  children: ReactNode
}

/** A key hint ("⌘K"): JetBrains Mono 11px, white, 1px border, r6, as the header search draws it. */
export function Kbd({ testId, decorative, className, children }: KbdProps) {
  return (
    <kbd
      data-testid={testId}
      aria-hidden={decorative || undefined}
      // A key combination reads left to right in Arabic too ("⌘K", not "K⌘").
      dir="ltr"
      className={cn(
        'inline-flex shrink-0 items-center rounded-xs border border-border bg-surface px-1.5 py-0.5 font-mono text-micro font-medium text-fg-muted',
        className,
      )}
    >
      {children}
    </kbd>
  )
}
