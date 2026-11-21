import { Fragment } from 'react'
import { cn } from './cn'

export interface HighlightPart {
  text: string
  mark: boolean
}

/** Text with its matching parts marked (the search results' and thread's highlight; fill and ink: `mark` / `mark-fg`). */
export function Highlight({ testId, parts, className }: { testId: string; parts: HighlightPart[]; className?: string }) {
  return (
    <>
      {parts.map((p, i) =>
        p.mark ? (
          <mark key={i} data-testid={`${testId}-mark-${i}`} className={cn('rounded-3xs bg-mark px-0.5 text-mark-fg', className)}>
            {p.text}
          </mark>
        ) : (
          <Fragment key={i}>{p.text}</Fragment>
        ),
      )}
    </>
  )
}
