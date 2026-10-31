import type { ReactNode } from 'react'
import { cn } from './cn'

type Tone = 'neutral' | 'brand' | 'success' | 'warning' | 'danger'

const TONES: Record<Tone, string> = {
  neutral: 'bg-surface-muted text-fg-muted',
  brand: 'bg-brand-subtle text-accent',
  success: 'bg-success-subtle text-success-fg',
  warning: 'bg-warning-subtle text-warning-fg',
  danger: 'bg-danger-subtle text-danger-fg',
}

interface BadgeProps {
  testId: string
  tone?: Tone
  children: ReactNode
}

export function Badge({ testId, tone = 'neutral', children }: BadgeProps) {
  return (
    <span
      data-testid={testId}
      className={cn('inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap', TONES[tone])}
    >
      {children}
    </span>
  )
}
