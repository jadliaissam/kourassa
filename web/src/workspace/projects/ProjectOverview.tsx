// The overview of a project (professor and student pages): what to do, the
// next meeting and the milestones' progress, each leading to its tab. The
// caller reads the data and decides what is "to do".
import { useI18n } from '../../i18n/i18n-context'
import { useFormat } from '../../i18n/time-zone'
import { Button } from '../../ui/Button'
import { Card, CardHeader } from '../../ui/Card'
import { Icon } from '../../ui/Icon'
import { ProgressBar } from '../../ui/ProgressBar'
import { SkeletonText } from '../../ui/Skeleton'
import type { ProjectMeeting, ProjectTab } from '../projects-api'

export interface ProjectTodo {
  /** Used in test ids; kebab-case plus the item's id. */
  id: string
  text: string
  tab: ProjectTab
}

export function ProjectOverview({
  testId,
  loading,
  todos,
  todosComplete,
  nextMeeting,
  milestones,
  onOpen,
}: {
  testId: string
  loading: boolean
  /** Null hides the card (nothing can be done on this project). */
  todos: ProjectTodo[] | null
  /** False when a source could not be read: an empty list then does not say "nothing to do". */
  todosComplete: boolean
  /** Null when the meetings could not be read; undefined when none is ahead. */
  nextMeeting: ProjectMeeting | null | undefined
  /** Null when the milestones could not be read. */
  milestones: { done: number; total: number } | null
  onOpen: (tab: ProjectTab) => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (loading) return <SkeletonText testId={`${testId}-loading`} lines={4} />

  const progressText = milestones ? t('projects.overviewTab.progressValue', { done: milestones.done, total: milestones.total }) : ''

  return (
    <div data-testid={testId} className="flex flex-col gap-4">
      {todos && (todos.length > 0 || todosComplete) && (
        <Card testId={`${testId}-todo`} as="section">
          <CardHeader testId={`${testId}-todo-header`} title={t('projects.overviewTab.todo')} className="mb-2" />
          {todos.length === 0 ? (
            <p data-testid={`${testId}-todo-empty`} className="text-body-sm text-fg-muted">
              {t('projects.overviewTab.todoEmpty')}
            </p>
          ) : (
            <ul data-testid={`${testId}-todo-list`} className="divide-y divide-divider">
              {todos.map((todo) => (
                <li key={todo.id} data-testid={`${testId}-todo-item-${todo.id}`}>
                  <button
                    type="button"
                    data-testid={`${testId}-todo-${todo.id}`}
                    onClick={() => onOpen(todo.tab)}
                    className="flex min-h-11 w-full items-center justify-between gap-3 rounded-sm py-2 text-start text-body-sm text-fg hover:text-accent"
                  >
                    <span data-testid={`${testId}-todo-text-${todo.id}`} dir="auto" className="min-w-0 break-words">
                      {todo.text}
                    </span>
                    <Icon testId={`${testId}-todo-chevron-${todo.id}`} name="chevronRight" size={16} className="shrink-0 text-fg-muted rtl:-scale-x-100" />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </Card>
      )}

      <div data-testid={`${testId}-cards`} className="grid items-start gap-4 sm:grid-cols-2">
        {nextMeeting !== null && (
          <Card testId={`${testId}-next`} as="section">
            <CardHeader testId={`${testId}-next-header`} title={t('projects.overviewTab.nextMeeting')} className="mb-2" />
            {nextMeeting ? (
              <div data-testid={`${testId}-next-meeting`} className="space-y-0.5">
                <p data-testid={`${testId}-next-title`} dir="auto" className="break-words font-medium text-fg">
                  {nextMeeting.title}
                </p>
                <p data-testid={`${testId}-next-date`} className="text-caption tabular-nums text-fg-muted">
                  {fmt.dateTime(nextMeeting.scheduled_at)}
                </p>
                {nextMeeting.location && (
                  <p data-testid={`${testId}-next-location`} dir="auto" className="text-caption text-fg-muted">
                    {t('projects.meetings.location', { location: nextMeeting.location })}
                  </p>
                )}
              </div>
            ) : (
              <p data-testid={`${testId}-next-empty`} className="text-body-sm text-fg-muted">
                {t('projects.overviewTab.nextMeetingEmpty')}
              </p>
            )}
            <Button testId={`${testId}-next-open`} variant="ghost" size="sm" className="mt-2" onClick={() => onOpen('meetings')}>
              {t('projects.overviewTab.openMeetings')}
            </Button>
          </Card>
        )}

        {milestones && (
          <Card testId={`${testId}-progress`} as="section">
            <CardHeader testId={`${testId}-progress-header`} title={t('projects.overviewTab.progress')} className="mb-2" />
            {milestones.total === 0 ? (
              <p data-testid={`${testId}-progress-empty`} className="text-body-sm text-fg-muted">
                {t('projects.milestones.empty')}
              </p>
            ) : (
              <div data-testid={`${testId}-progress-body`} className="space-y-2">
                <p data-testid={`${testId}-progress-value`} className="text-body-sm tabular-nums text-fg">
                  {progressText}
                </p>
                <ProgressBar
                  testId={`${testId}-progress-bar`}
                  label={t('projects.overviewTab.progress')}
                  valueText={progressText}
                  tone={milestones.done === milestones.total ? 'success' : 'accent'}
                  value={(milestones.done / milestones.total) * 100}
                />
              </div>
            )}
            <Button testId={`${testId}-progress-open`} variant="ghost" size="sm" className="mt-2" onClick={() => onOpen('plan')}>
              {t('projects.overviewTab.openPlan')}
            </Button>
          </Card>
        )}
      </div>
    </div>
  )
}
