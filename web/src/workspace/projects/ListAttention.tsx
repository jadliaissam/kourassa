// What a project of a list asks for (PX-T06): flags (icon and text, never color
// alone) and the next deadline or meeting, whichever comes first.
import { useI18n } from '../../i18n/i18n-context'
import { useFormat } from '../../i18n/time-zone'
import { Badge, type BadgeTone } from '../../ui/Badge'
import { Icon, type IconName } from '../../ui/Icon'
import type { ProfessorAttention, StudentAttention } from '../projects-api'

interface Flag {
  id: 'report' | 'revision' | 'no-report' | 'overdue' | 'meetings' | 'unread'
  icon: IconName
  tone: BadgeTone
  text: string
}

type Shared = Pick<ProfessorAttention, 'overdue_milestones' | 'unread' | 'next_due_at' | 'next_meeting_at'>

function useSharedFlags({ overdue_milestones, unread }: Shared): { overdue: Flag | false; unread: Flag | false } {
  const { t } = useI18n()
  return {
    overdue: overdue_milestones > 0 && {
      id: 'overdue',
      icon: 'alertTriangle',
      tone: 'danger',
      text: t('projects.list.flagOverdue', { count: overdue_milestones }),
    },
    unread: unread > 0 && {
      id: 'unread',
      icon: 'message',
      tone: 'accent',
      text: unread > 99 ? t('projects.list.flagUnreadMany') : t('projects.list.flagUnread', { count: unread }),
    },
  }
}

export function ProfessorAttentionFlags({ testId, id, attention }: { testId: string; id: string; attention: ProfessorAttention }) {
  const { t } = useI18n()
  const shared = useSharedFlags(attention)
  const flags: (Flag | false)[] = [
    attention.report_awaiting_feedback && { id: 'report', icon: 'fileText', tone: 'todo', text: t('projects.list.flagReport') },
    shared.overdue,
    attention.past_scheduled_meetings > 0 && {
      id: 'meetings',
      icon: 'calendar',
      tone: 'warning',
      text: t('projects.list.flagMeetings', { count: attention.past_scheduled_meetings }),
    },
    shared.unread,
  ]
  return <AttentionSummary testId={testId} id={id} flags={flags} next={attention} />
}

export function StudentAttentionFlags({ testId, id, attention }: { testId: string; id: string; attention: StudentAttention }) {
  const { t } = useI18n()
  const shared = useSharedFlags(attention)
  const flags: (Flag | false)[] = [
    shared.overdue,
    attention.revision_requested && { id: 'revision', icon: 'fileText', tone: 'warning', text: t('projects.list.flagRevision') },
    attention.no_report && { id: 'no-report', icon: 'file', tone: 'todo', text: t('projects.list.flagNoReport') },
    shared.unread,
  ]
  return <AttentionSummary testId={testId} id={id} flags={flags} next={attention} />
}

/** Test ids: `${testId}-flag-<flag>-${id}`, `-flags-${id}`, `-next-${id}`. Nothing to say draws nothing. */
function AttentionSummary({ testId, id, flags, next }: { testId: string; id: string; flags: (Flag | false)[]; next: Shared }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const shown = flags.filter((f) => f !== false)
  const { next_due_at: due, next_meeting_at: meeting } = next
  const meetingFirst = meeting !== null && (due === null || Date.parse(meeting) < Date.parse(due))
  const at = meetingFirst ? meeting : due
  if (shown.length === 0 && at === null) return null
  return (
    <div data-testid={`${testId}-attention-${id}`} className="flex flex-col gap-1.5">
      {shown.length > 0 && (
        <ul data-testid={`${testId}-flags-${id}`} aria-label={t('projects.list.attention')} className="flex flex-wrap gap-1.5">
          {shown.map((f) => (
            <li key={f.id} data-testid={`${testId}-flag-item-${f.id}-${id}`} className="flex">
              <Badge testId={`${testId}-flag-${f.id}-${id}`} tone={f.tone} icon={f.icon}>
                {f.text}
              </Badge>
            </li>
          ))}
        </ul>
      )}
      {at !== null && (
        <p data-testid={`${testId}-next-${id}`} className="flex items-center gap-1.5 text-caption tabular-nums text-fg-secondary">
          <Icon testId={`${testId}-next-icon-${id}`} name={meetingFirst ? 'calendar' : 'clock'} size={13} className="shrink-0" />
          {t(meetingFirst ? 'projects.list.nextMeeting' : 'projects.list.nextDue', { date: fmt.dateTime(at) })}
        </p>
      )}
    </div>
  )
}
