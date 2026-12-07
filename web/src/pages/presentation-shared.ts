// What the presentations' list and detail share (PR-T02).
import type { BadgeTone } from '../ui/Badge'
import type { useI18n } from '../i18n/i18n-context'
import type { useFormat } from '../i18n/time-zone'
import type { Presentation, PresentationStatus } from '../workspace/presentations-api'

export const STATUS_TONE: Record<PresentationStatus, BadgeTone> = { in_progress: 'neutral', ready_to_present: 'accent', done: 'success', cancelled: 'danger', excused: 'warning' }

/** The "when": the date and time, the room and the duration; an unscheduled one says so. */
export function whenText(t: ReturnType<typeof useI18n>['t'], fmt: ReturnType<typeof useFormat>, p: Pick<Presentation, 'scheduled_at' | 'room' | 'duration_minutes'>) {
  return [p.scheduled_at ? fmt.dateTime(p.scheduled_at, 'short') : t('presentations.noDate'), p.room ?? '', p.duration_minutes ? t('presentations.minutes', { count: p.duration_minutes }) : '']
    .filter(Boolean)
    .join(' · ')
}
