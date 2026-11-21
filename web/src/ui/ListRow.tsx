import type { MouseEventHandler, ReactNode } from 'react'
import { cn } from './cn'
import { Icon } from './Icon'
import { listRowClasses, type ListRowVariant } from './list-row-styles'

interface ListRowContentProps {
  /** Parts: `${testId}-leading`, `-main`, `-title`, `-badges`, `-meta`, `-trailing`, `-chevron`. */
  testId: string
  variant?: ListRowVariant
  /** Before the text: an Avatar (entity rows), an icon tile, a color key. */
  leading?: ReactNode
  title: ReactNode
  /** Inline after the title (item rows: status pills; entity rows: under the name, the group tags). */
  badges?: ReactNode
  /** The meta line: 12px muted (11px in phone entity rows); several parts wrap with a 4/14 gap. */
  meta?: ReactNode
  /** At the end: a value ("17,75", "44 %"), a progress, a button. */
  trailing?: ReactNode
  /** The trailing chevron of a row that opens a page (18px muted, mirrored in RTL). */
  chevron?: boolean
}

/** The inside of a row; use it in a router Link with `listRowClasses()`. */
export function ListRowContent({ testId, variant = 'entity', leading, title, badges, meta, trailing, chevron }: ListRowContentProps) {
  const item = variant === 'item'
  return (
    <>
      {leading && (
        <span data-testid={`${testId}-leading`} className="flex shrink-0 items-center">
          {leading}
        </span>
      )}
      <span data-testid={`${testId}-main`} className={cn('flex min-w-0 flex-col', item ? 'flex-[1_1_22.5rem] gap-1' : 'flex-1 gap-0.5')}>
        <span data-testid={`${testId}-head`} className={cn('flex min-w-0 items-center gap-2', item ? 'flex-wrap' : 'flex-col items-start gap-1')}>
          <span data-testid={`${testId}-title`} className={cn('min-w-0 font-semibold text-fg', item ? 'text-heading' : 'truncate text-body')}>
            {title}
          </span>
          {badges && (
            <span data-testid={`${testId}-badges`} className="flex flex-wrap items-center gap-1">
              {badges}
            </span>
          )}
        </span>
        {meta && (
          <span
            data-testid={`${testId}-meta`}
            className={cn('flex flex-wrap items-center gap-x-3.5 gap-y-1 text-fg-muted', item ? 'text-caption' : 'text-micro md:text-caption')}
          >
            {meta}
          </span>
        )}
      </span>
      {trailing && (
        <span
          data-testid={`${testId}-trailing`}
          className={cn(
            'flex items-center text-fg tabular-nums',
            // Item rows: the stats block (progress, counts, pills) takes the rest of the row and wraps under the title when narrow.
            item ? 'min-w-0 flex-[1_1_25rem] flex-wrap gap-x-4.5 gap-y-1.5 text-body-sm' : 'shrink-0 gap-2 text-body font-semibold',
          )}
        >
          {trailing}
        </span>
      )}
      {chevron && <Icon testId={`${testId}-chevron`} name="chevronRight" size={18} mirror className="text-fg-muted" />}
    </>
  )
}

interface ListRowProps extends ListRowContentProps {
  /** `div` (default) for a static row; `li` in a list; a click makes it a `button`. */
  as?: 'div' | 'li'
  /** Makes the row one button (a plain row action; for navigation wrap ListRowContent in a Link). */
  onClick?: MouseEventHandler<HTMLButtonElement>
  /** A row selected in a list (the student whose panel is open): the accent tint. */
  selected?: boolean
  className?: string
}

/** A list row of the artboards' panels and phone lists (UX0-T05). */
export function ListRow({ as: Tag = 'div', onClick, selected = false, className, ...content }: ListRowProps) {
  const classes = listRowClasses(content.variant, !!onClick, cn(selected && 'bg-accent-subtle hover:bg-accent-subtle', className))
  if (onClick) {
    const button = (
      <button data-testid={content.testId} type="button" aria-current={selected || undefined} onClick={onClick} className={classes}>
        <ListRowContent {...content} />
      </button>
    )
    return Tag === 'li' ? (
      <li data-testid={`${content.testId}-item`} className="list-none">
        {button}
      </li>
    ) : (
      button
    )
  }
  return (
    <Tag data-testid={content.testId} className={classes}>
      <ListRowContent {...content} />
    </Tag>
  )
}
