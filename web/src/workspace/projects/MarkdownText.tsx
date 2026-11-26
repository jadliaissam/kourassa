// A project's Markdown text (description, agenda, minutes, notes, comments),
// rendered by the lazy Markdown chunk; the source shows while it loads.
import { lazy, Suspense } from 'react'
import { cn } from '../../ui/cn'

const Markdown = lazy(() => import('../../markdown/Markdown'))

export function MarkdownText({ testId, source }: { testId: string; source: string }) {
  const className = cn('text-body-sm text-fg-secondary')
  return (
    <Suspense
      fallback={
        <p data-testid={testId} dir="auto" className={cn('whitespace-pre-wrap', className)}>
          {source}
        </p>
      }
    >
      <Markdown testId={testId} source={source} className={className} />
    </Suspense>
  )
}
