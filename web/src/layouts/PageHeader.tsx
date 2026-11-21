import type { ReactNode } from 'react'
import { cn } from '../ui/cn'

interface PageHeaderProps {
  /** Parts: `-crumbs`, `-row`, `-text`, `-title`, `-aside`, `-description`, `-meta`, `-actions`. */
  testId: string
  title: string
  description?: string
  /** Buttons aligned to the inline end (wrap below the title on phones). */
  actions?: ReactNode
  /** Above the title: a Breadcrumb or a BackLink (ui/Breadcrumb). */
  breadcrumb?: ReactNode
  /** Beside the title: a status pill (Assignment's "Date passée"). */
  titleAside?: ReactNode
  /** A 13px muted line of facts under the title, spaced 16px (Assignment: points, dates). */
  meta?: ReactNode[]
  /**
   * How the actions line up with the title block: `end` (bottom: Classes,
   * Calendar, CourseContent) or `center` (the detail pages with a meta line:
   * Assignment, Lab, QuizDetail). Default: `center` with `meta`, else `end`.
   */
  align?: 'end' | 'center'
}

/**
 * The desktop page header (UX0-T06, every desktop artboard): the trail
 * (13px muted) 8px above a wrapping row: the Space Grotesk 28/600 title
 * (22px on phones) with its subtitle 2px below in `fg-muted`, and the
 * actions at the end (bottom-aligned, or centered beside a meta line), gap 12. The next block sits 18px below.
 */
export function PageHeader({ testId, title, description, actions, breadcrumb, titleAside, meta, align }: PageHeaderProps) {
  const centered = (align ?? (meta && meta.length > 0 ? 'center' : 'end')) === 'center'
  return (
    <header data-testid={testId} className="mb-4.5">
      {breadcrumb && (
        <div data-testid={`${testId}-crumbs`} className="mb-2">
          {breadcrumb}
        </div>
      )}
      <div data-testid={`${testId}-row`} className={cn('flex flex-wrap justify-between gap-3', centered ? 'items-center' : 'items-end')}>
        <div className="min-w-0 flex-1" data-testid={`${testId}-text`}>
          <div data-testid={`${testId}-heading`} className="flex flex-wrap items-center gap-2.5">
            <h1 data-testid={`${testId}-title`} className="min-w-0 font-display text-title-1-m text-balance md:text-title-1">
              {title}
            </h1>
            {titleAside && (
              <div data-testid={`${testId}-aside`} className="flex flex-wrap items-center gap-1.5">
                {titleAside}
              </div>
            )}
          </div>
          {description && (
            <p data-testid={`${testId}-description`} className="mt-0.5 text-fg-muted">
              {description}
            </p>
          )}
          {meta && meta.length > 0 && (
            <div data-testid={`${testId}-meta`} className="mt-1 flex flex-wrap gap-x-4 gap-y-1.5 text-body-sm text-fg-muted">
              {meta.map((m, i) => (
                <span key={i} data-testid={`${testId}-meta-${i}`}>
                  {m}
                </span>
              ))}
            </div>
          )}
        </div>
        {actions && (
          <div data-testid={`${testId}-actions`} className="flex flex-wrap items-center gap-2">
            {actions}
          </div>
        )}
      </div>
    </header>
  )
}
