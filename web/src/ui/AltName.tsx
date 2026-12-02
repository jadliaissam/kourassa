import type { ReactNode } from 'react'
import { cn } from './cn'

interface AltNameProps {
  /** The name version the server did not show, or null/undefined (nothing is rendered). */
  name: string | null | undefined
  testId: string
  className?: string
  /** Replaces the plain text (the chat's highlighted spans). */
  children?: ReactNode
}

/**
 * The other version of a person's name (NAMES.md decision 9), muted and small,
 * in a <bdi> so an Arabic name inside French text (and the reverse) keeps its
 * own order. Absent when the person has only one version.
 */
export function AltName({ name, testId, className, children }: AltNameProps) {
  if (!name && !children) return null
  return (
    <bdi data-testid={testId} className={cn('text-xs text-fg-muted', className)}>
      {children ?? name}
    </bdi>
  )
}
