// A project's meetings under two headings, "upcoming" then "past", for the
// professor and the student screens. Spec: docs/specs/projects.md.
import type { ReactNode } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { useNow } from '../ui/useNow'
import { splitMeetings, type ProjectMeeting } from './projects-api'

export function MeetingSections({
  testId,
  meetings,
  children,
}: {
  /** data-testid of the wrapper; sections are `${testId}-upcoming` and `-past`, each with `-title` and `-list`. */
  testId: string
  meetings: ProjectMeeting[]
  /** One <li>; `lapsed` is a meeting still "scheduled" although its time has passed. */
  children: (meeting: ProjectMeeting, lapsed: boolean) => ReactNode
}) {
  const { t } = useI18n()
  // A meeting moves to "past" when its time comes, without a reload.
  const now = useNow(meetings.map((m) => m.scheduled_at))
  const groups = splitMeetings(meetings, now)

  return (
    <div data-testid={testId} className="flex flex-col gap-4">
      {(['upcoming', 'past'] as const).map(
        (group) =>
          groups[group].length > 0 && (
            <div key={group} data-testid={`${testId}-${group}`}>
              <h3 data-testid={`${testId}-${group}-title`} className="mb-2 border-b border-divider pb-1 text-body-sm font-semibold text-fg-muted">
                {t(`projects.meetings.${group}`)}
              </h3>
              <ul data-testid={`${testId}-${group}-list`} className="divide-y divide-divider">
                {groups[group].map((m) => children(m, group === 'past' && m.state === 'scheduled'))}
              </ul>
            </div>
          ),
      )}
    </div>
  )
}
