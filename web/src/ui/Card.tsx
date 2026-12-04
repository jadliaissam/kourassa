import type { ReactNode } from 'react'
import { cn } from './cn'

/**
 * The artboards' white surfaces (UX0-T04, design-spec §2 Card / Panel), flat
 * with a 1px border:
 * - `panel`: r18, the main desktop panels (lists, tables), p16-18.
 * - `section`: r16, the section and chart cards (p18), and every phone card
 *   (p 14px 16px).
 * - `kpi`: r14, the KPI tiles (p16).
 * `dashed` is the "create" box: no fill, a 1.5px dashed strong border.
 * `padding="none"` leaves the inside to a list or a table (rows to the edge).
 */
export type CardVariant = 'panel' | 'section' | 'kpi'

const RADII: Record<CardVariant, string> = {
  // Phone cards are r16 (every phone artboard).
  panel: 'rounded-3xl max-md:rounded-2xl',
  section: 'rounded-2xl',
  kpi: 'rounded-xl',
}

const PADDINGS: Record<CardVariant, string> = {
  panel: 'p-4 md:p-4.5',
  section: 'px-4 py-3.5 md:p-4.5',
  kpi: 'p-4',
}

interface CardProps {
  testId: string
  variant?: CardVariant
  dashed?: boolean
  padding?: 'default' | 'none'
  /** The element: a `section` with a heading, an `article` for a list item, a `div` otherwise. */
  as?: 'div' | 'section' | 'article' | 'aside'
  /** The anchor id (links that scroll to a card). */
  id?: string
  /** For a section: the id of its heading. */
  'aria-labelledby'?: string
  className?: string
  children: ReactNode
}

export function Card({ testId, variant = 'section', dashed = false, padding = 'default', as: Tag = 'div', className, children, ...rest }: CardProps) {
  return (
    <Tag
      {...rest}
      data-testid={testId}
      className={cn(
        RADII[variant],
        padding === 'default' && PADDINGS[variant],
        dashed ? 'border-create border-dashed border-border-strong' : 'border border-border bg-surface',
        className,
      )}
    >
      {children}
    </Tag>
  )
}

interface CardHeaderProps {
  /** data-testid of the header row; the title is `${testId}-title`, the action slot `${testId}-action`. */
  testId: string
  title: string
  /** The heading's id, for the card's aria-labelledby. */
  titleId?: string
  /** 15px (default, section cards) or 16px (desktop panels). */
  size?: 'md' | 'lg'
  /** At the end of the row: a 13px link or a small button. */
  action?: ReactNode
  className?: string
}

/** A card's title row: the h2 (15 or 16px, 600) and an action at its end. */
export function CardHeader({ testId, title, titleId, size = 'md', action, className }: CardHeaderProps) {
  return (
    <div data-testid={testId} className={cn('flex flex-wrap items-center justify-between gap-x-3 gap-y-1', className)}>
      <h2 data-testid={`${testId}-title`} id={titleId} className={cn('text-fg', size === 'lg' ? 'text-heading-lg' : 'text-heading')}>
        {title}
      </h2>
      {action && (
        <div data-testid={`${testId}-action`} className="flex max-w-full flex-wrap items-center gap-2 text-body-sm font-medium">
          {action}
        </div>
      )}
    </div>
  )
}
