import type { ReactNode } from 'react'

interface PageHeaderProps {
  /** Parts: `-title`, `-description`, `-actions`. */
  testId: string
  title: string
  description?: string
  /** Buttons aligned to the inline end (wrap below the title on phones). */
  actions?: ReactNode
}

export function PageHeader({ testId, title, description, actions }: PageHeaderProps) {
  return (
    <header data-testid={testId} className="mb-6 flex flex-wrap items-start justify-between gap-x-4 gap-y-3">
      <div className="min-w-0 flex-1" data-testid={`${testId}-text`}>
        <h1 data-testid={`${testId}-title`} className="text-2xl font-semibold tracking-tight text-balance">
          {title}
        </h1>
        {description && (
          <p data-testid={`${testId}-description`} className="mt-1 text-sm text-fg-muted">
            {description}
          </p>
        )}
      </div>
      {actions && (
        <div data-testid={`${testId}-actions`} className="flex flex-wrap items-center gap-2">
          {actions}
        </div>
      )}
    </header>
  )
}
