import { cn } from '../ui/cn'
import { Icon, type IconName } from '../ui/Icon'

interface Props {
  /** The button's data-testid; parts are `-icon`, `-text`, `-label`, `-summary`, `-badge`. */
  testId: string
  icon: IconName
  label: string
  summary?: string
  current: boolean
  badge?: { text: string; label: string; alert?: boolean }
  onClick: () => void
}

/** A section's tile in the phone's "Sections de la classe" sheet (UX2-T04), the professor's and the student's. */
export function SectionTile({ testId, icon, label, summary, current, badge, onClick }: Props) {
  return (
    <button
      type="button"
      data-testid={testId}
      aria-current={current ? 'page' : undefined}
      onClick={onClick}
      className={cn(
        'relative flex min-h-25 w-full min-w-0 flex-col items-start justify-between gap-2 rounded-2xl p-3 text-start',
        current ? 'bg-accent-subtle text-accent-fg-strong' : 'bg-surface-muted text-fg',
      )}
    >
      <Icon testId={`${testId}-icon`} name={icon} size={22} />
      <span data-testid={`${testId}-text`} className="flex min-w-0 flex-col">
        <span data-testid={`${testId}-label`} className="text-body font-semibold">
          {label}
        </span>
        {summary && (
          <span data-testid={`${testId}-summary`} className="truncate text-caption font-normal text-fg-muted">
            {summary}
          </span>
        )}
      </span>
      {badge && (
        <span
          data-testid={`${testId}-badge`}
          role="img"
          aria-label={badge.label}
          className={cn(
            'absolute end-2.5 top-2.5 flex h-5 min-w-5 items-center justify-center rounded-pill px-1.25 text-micro font-semibold tabular-nums text-brand-fg',
            badge.alert ? 'bg-count-alert' : 'bg-brand',
          )}
        >
          {badge.text}
        </span>
      )}
    </button>
  )
}
