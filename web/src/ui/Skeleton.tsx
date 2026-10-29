import { cn } from './cn'

interface SkeletonProps {
  testId: string
  /** Size and shape (e.g. `h-4 w-32`, `size-10 rounded-full`); match the final layout. */
  className?: string
}

/** A pulsing placeholder block; hidden from assistive tech. */
export function Skeleton({ testId, className }: SkeletonProps) {
  return (
    <div
      data-testid={testId}
      aria-hidden="true"
      className={cn('animate-pulse-soft rounded-md bg-surface-muted', className ?? 'h-4 w-full')}
    />
  )
}

interface SkeletonTextProps {
  /** Lines are `${testId}-line-${index}`. */
  testId: string
  lines?: number
}

/** Paragraph placeholder; the last line is shorter. */
export function SkeletonText({ testId, lines = 3 }: SkeletonTextProps) {
  return (
    <div data-testid={testId} aria-hidden="true" className="flex flex-col gap-2">
      {Array.from({ length: lines }, (_, i) => (
        <Skeleton key={i} testId={`${testId}-line-${i}`} className={i === lines - 1 && lines > 1 ? 'h-4 w-2/3' : 'h-4 w-full'} />
      ))}
    </div>
  )
}
