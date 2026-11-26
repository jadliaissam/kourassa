import { Link } from '@tanstack/react-router'
import { useI18n } from '../i18n/i18n-context'
import type { Formatters } from '../i18n/format'
import { Badge } from '../ui/Badge'
import { Card, CardHeader } from '../ui/Card'
import { cn } from '../ui/cn'
import { ProgressBar } from '../ui/ProgressBar'
import { formatHours } from '../workspace/hours'
import type { OverviewHours } from '../workspace/overview-api'

interface TypeProps {
  orgId: string
  classId: string
  readOnly: boolean
  fmt: Formatters
}

/**
 * The teaching hours of the class, per type the server lists (H-T04,
 * class-overview.md "hours"). Without any allocation: the time done only, and
 * the sessions awaiting confirmation, which explain a low figure.
 */
export function HoursPanel({ hours, ...props }: TypeProps & { hours: OverviewHours[] }) {
  const { t } = useI18n()
  const allocated = hours.some((h) => h.allocated_minutes !== null)
  return (
    <Card testId="overview-hours" as="section" aria-labelledby="overview-hours-head-title">
      <CardHeader testId="overview-hours-head" titleId="overview-hours-head-title" title={t('overview.hours.title')} />
      <ul data-testid="overview-hours-list" className="mt-2 flex flex-col">
        {hours.map((h) => (
          <li key={h.type} data-testid={`overview-hours-${h.type}`} className="flex flex-col gap-2 border-t border-divider py-3 first:border-t-0 last:pb-0">
            {allocated ? (
              <TypeBreakdown h={h} {...props} />
            ) : (
              <>
                <p data-testid={`overview-hours-${h.type}-line`} className="flex flex-wrap items-baseline justify-between gap-3">
                  <span data-testid={`overview-hours-${h.type}-name`} className="font-semibold">
                    {t(`students.kind.${h.type}`)}
                  </span>
                  <Figure id={`overview-hours-${h.type}-done`} label={t('overview.hours.done')} value={formatHours(props.fmt, h.done_minutes)} inline />
                </p>
                {h.to_verify > 0 && (
                  <p data-testid={`overview-hours-${h.type}-pending`} className="text-caption text-fg-muted">
                    <ToVerify h={h} {...props} />
                  </p>
                )}
              </>
            )}
          </li>
        ))}
      </ul>
    </Card>
  )
}

function Figure({ id, label, value, over = false, inline = false }: { id: string; label: string; value: string; over?: boolean; inline?: boolean }) {
  return (
    <span data-testid={id} className={cn('flex min-w-0', inline ? 'items-baseline gap-2' : 'flex-col')}>
      <span data-testid={`${id}-label`} className="text-caption text-fg-muted">
        {label}
      </span>
      <span data-testid={`${id}-value`} className={cn('font-bold tabular-nums', over ? 'text-danger-fg' : 'text-fg')}>
        {value}
      </span>
    </span>
  )
}

/** The sessions awaiting confirmation, linked to where they are confirmed unless the class is read-only. */
function ToVerify({ h, orgId, classId, readOnly, fmt }: TypeProps & { h: OverviewHours }) {
  const { t } = useI18n()
  const id = `overview-hours-${h.type}-to-verify`
  const text = t('overview.hours.toVerify', { count: h.to_verify, time: formatHours(fmt, h.to_verify_minutes) })
  return readOnly ? (
    <span data-testid={id}>{text}</span>
  ) : (
    // The Présence tab's past sessions, where each one is confirmed.
    <Link data-testid={id} to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'attendance' }} className="font-semibold text-link hover:text-link-hover">
      {text}
    </Link>
  )
}

function TypeBreakdown({ h, ...props }: TypeProps & { h: OverviewHours }) {
  const { fmt } = props
  const { t } = useI18n()
  const id = `overview-hours-${h.type}`
  const type = t(`students.kind.${h.type}`)
  const total = h.allocated_minutes
  const over = h.over_minutes ?? 0
  const done = formatHours(fmt, h.done_minutes)
  return (
    <>
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center justify-between gap-2">
        <h3 data-testid={`${id}-name`} className="font-semibold">
          {type}
        </h3>
        {over > 0 && (
          <Badge testId={`${id}-over-badge`} tone="danger" icon="alertTriangle">
            {t('overview.hours.overBadge', { time: formatHours(fmt, over) })}
          </Badge>
        )}
        {total === null && (
          <span data-testid={`${id}-unallocated`} className="text-caption text-fg-muted">
            {t('overview.hours.none')}
          </span>
        )}
      </div>
      <div data-testid={`${id}-figures`} className="grid grid-cols-3 gap-3">
        {total !== null && <Figure id={`${id}-allocated`} label={t('overview.hours.allocated')} value={formatHours(fmt, total)} />}
        <Figure id={`${id}-done`} label={t('overview.hours.done')} value={done} />
        {total !== null &&
          (over > 0 ? (
            <Figure id={`${id}-over`} label={t('overview.hours.over')} value={formatHours(fmt, over)} over />
          ) : (
            <Figure id={`${id}-remaining`} label={t('overview.hours.remaining')} value={formatHours(fmt, h.remaining_minutes ?? 0)} />
          ))}
      </div>
      {total !== null && (
        <ProgressBar
          testId={`${id}-bar`}
          label={t('overview.hours.bar', { type })}
          valueText={t(over > 0 ? 'overview.hours.barOver' : 'overview.hours.barText', { done, allocated: formatHours(fmt, total) })}
          // Nothing allocated (0 h): any time done fills the bar.
          value={total > 0 ? (h.done_minutes / total) * 100 : h.done_minutes > 0 ? 100 : 0}
          tone={over > 0 ? 'danger' : 'accent'}
        />
      )}
      <p data-testid={`${id}-counts`} className="flex flex-wrap gap-x-4 gap-y-1 text-caption text-fg-muted">
        <span data-testid={`${id}-sessions`}>{t('overview.hours.sessions', { count: h.sessions })}</span>
        {h.to_verify > 0 && <ToVerify h={h} {...props} />}
        {h.cancelled > 0 && <span data-testid={`${id}-cancelled`}>{t('overview.hours.cancelled', { count: h.cancelled })}</span>}
      </p>
    </>
  )
}
