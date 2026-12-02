import type { ReactNode } from 'react'
import { cn } from '../ui/cn'

interface PageHeaderProps {
  /** Parts: `-crumbs`, `-row`, `-text`, `-lockup`, `-title`, `-aside`, `-description`, `-meta`, `-actions`. */
  testId: string
  title: string
  /** Before the title: the entity's logo (MD-T03). */
  logo?: ReactNode
  description?: ReactNode
  /** Buttons aligned to the inline end (wrap below the title on phones). */
  actions?: ReactNode
  /** Above the title: a Breadcrumb or a BackLink (ui/Breadcrumb). */
  breadcrumb?: ReactNode
  /** Beside the title: a status pill (Assignment's "Date passée"). */
  titleAside?: ReactNode
  /** A 13px muted line of facts under the title, spaced 16px (Assignment: points, dates). */
  meta?: ReactNode[]
  /** `md`: the class header's meta line (Main): 14px, items centered (a pill among them), 8px under the title. Default `sm`. */
  metaSize?: 'sm' | 'md'
  /** `lg`: the class home's 32px title (Main: line height 1.1, 6px under the trail). Default: the 28px `title-1`. */
  titleSize?: 'default' | 'lg'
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
export function PageHeader({ testId, title, logo, description, actions, breadcrumb, titleAside, meta, metaSize = 'sm', titleSize = 'default', align }: PageHeaderProps) {
  const centered = (align ?? (meta && meta.length > 0 ? 'center' : 'end')) === 'center'
  return (
    <header data-testid={testId} className="mb-4.5">
      {breadcrumb && (
        <div data-testid={`${testId}-crumbs`} className="mb-2">
          {breadcrumb}
        </div>
      )}
      <div data-testid={`${testId}-row`} className={cn('flex flex-wrap justify-between gap-3', centered ? 'items-center' : 'items-end')}>
        <div className="min-w-0 flex-1 max-md:basis-full" data-testid={`${testId}-text`}>
          <div data-testid={`${testId}-heading`} className="flex flex-wrap items-center gap-2.5">
            {/* One box, so a long title wraps beside the logo, not under it. */}
            <div data-testid={`${testId}-lockup`} className="flex min-w-0 items-center gap-3">
              {logo}
              <h1
                data-testid={`${testId}-title`}
                className={cn('min-w-0 font-display text-balance', titleSize === 'lg' ? 'text-title-1-m md:text-display md:leading-[1.1]' : 'text-title-1-m md:text-title-1')}
              >
                {title}
              </h1>
            </div>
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
            <div
              data-testid={`${testId}-meta`}
              className={cn('flex flex-wrap gap-x-4 text-fg-muted', metaSize === 'md' ? 'mt-2 items-center gap-y-2 text-body' : 'mt-1 gap-y-1.5 text-body-sm')}
            >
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
