import { cn } from './cn'

interface DayBadgeProps {
  /** data-testid of the tile; parts are `${testId}-weekday`, `-day`, `-month`. */
  testId: string
  /** The capitals as the artboards write them ("JEU"); format them in the org time zone. */
  weekday: string
  day: string
  month: string
  /** The full date for assistive tech ("jeudi 19 novembre"); the tile's three parts are hidden from it. */
  label: string
  /** `accent`: today or the live session (white on the accent fill). */
  tone?: 'default' | 'accent'
  /**
   * `md` 52x58 with a 20px day (Presence, MobilePresence); `lg` 52x60 with 22px (Mobile's next session);
   * `xl` 64x72, r14, a 26px day and 11px captions (Main's next-session hero).
   */
  size?: 'md' | 'lg' | 'xl'
  className?: string
}

/**
 * The date tile of the sessions lists (UX0-T05; Presence, MobilePresence,
 * Mobile): r12, `surface-muted`; weekday and month 10px 700 +0.08em muted,
 * the day in Space Grotesk 600 between them.
 */
export function DayBadge({ testId, weekday, day, month, label, tone = 'default', size = 'md', className }: DayBadgeProps) {
  const accent = tone === 'accent'
  const small = cn(size === 'xl' ? 'text-overline-date' : 'text-overline tracking-[0.08em]', accent ? 'text-brand-fg/80' : 'text-fg-muted', size === 'lg' && 'font-semibold')
  return (
    <span
      data-testid={testId}
      role="img"
      aria-label={label}
      className={cn(
        'flex shrink-0 flex-col items-center justify-center',
        size === 'xl' ? 'h-18 w-16 rounded-xl' : cn('w-13 rounded-lg', size === 'lg' ? 'h-15' : 'h-14.5'),
        accent ? 'bg-brand text-brand-fg' : 'bg-surface-muted text-fg',
        className,
      )}
    >
      <span data-testid={`${testId}-weekday`} aria-hidden="true" className={small}>
        {weekday}
      </span>
      <span data-testid={`${testId}-day`} aria-hidden="true" className={cn('font-display font-semibold tabular-nums', size === 'xl' ? 'text-display-sm' : size === 'lg' ? 'text-title-1-m leading-[1.05]' : 'text-title-2 leading-[1.1]')}>
        {day}
      </span>
      <span data-testid={`${testId}-month`} aria-hidden="true" className={small}>
        {month}
      </span>
    </span>
  )
}
