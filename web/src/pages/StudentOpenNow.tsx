// The class overview's "open now" (docs/specs/web-app.md, "Student class page
// tabs"): what the student can still do, each line leading to where it is done.
// Nothing while there is nothing.
import { Link } from '@tanstack/react-router'
import { endsAt } from '../auth/student-assignments-api'
import type { ClassTodo } from '../auth/student-class-todo'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Icon } from '../ui/Icon'
import { STUDENT_TAB_ICONS, studentTabLabel } from './student-class-labels'
import type { StudentClassTab } from './student-class-tabs'

const ROW = 'flex min-h-12 items-center gap-3 px-4 py-2 hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden'

function Line({ testId, tab, title, detail }: { testId: string; tab: StudentClassTab; title: string; detail: string | null }) {
  const { t } = useI18n()
  return (
    <>
      <Icon testId={`${testId}-icon`} name={STUDENT_TAB_ICONS[tab]} className="size-5 shrink-0 text-accent" />
      <span data-testid={`${testId}-text`} className="flex min-w-0 flex-1 flex-col">
        <span data-testid={`${testId}-title`} dir="auto" className="truncate text-sm font-medium">
          {title}
        </span>
        <span data-testid={`${testId}-detail`} className="text-xs text-fg-muted">
          {[studentTabLabel(t, tab), detail].filter(Boolean).join(' · ')}
        </span>
      </span>
      <Icon testId={`${testId}-chevron`} name="chevronRight" className="size-4 shrink-0 text-fg-muted rtl:-scale-x-100" />
    </>
  )
}

export function StudentOpenNow({ classId, todo }: { classId: string; todo: ClassTodo }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const count = todo.attendance.length + todo.quizzes.length + todo.assignments.length + todo.labs.length
  if (count === 0) return null
  /** A line leading to one of the page's tabs. */
  const toTab = (testId: string, tab: StudentClassTab, title: string, detail: string | null) => (
    <li key={testId} data-testid={`${testId}-item`}>
      <Link data-testid={testId} to="/home/classes/$classId" params={{ classId }} search={{ tab }} replace className={ROW}>
        <Line testId={testId} tab={tab} title={title} detail={detail} />
      </Link>
    </li>
  )
  return (
    <section data-testid="student-open-now" aria-labelledby="student-open-now-title" className="mb-4 rounded-2xl border border-border bg-surface shadow-sm">
      <h2 id="student-open-now-title" data-testid="student-open-now-title" className="border-b border-border px-4 py-3 font-semibold">
        {t('studentClass.openNow.title')}
      </h2>
      <ul data-testid="student-open-now-list" className="divide-y divide-border">
        {todo.attendance.map((s) =>
          toTab(`student-open-session-${s.id}`, 'attendance', s.group_name || t('attendance.wholeClass'), t('checkIn.openUntil', { time: fmt.time(s.ends_at) })),
        )}
        {todo.quizzes.map((q) => toTab(`student-open-quiz-${q.id}`, 'quizzes', q.title, t('take.closesAt', { date: fmt.dateTime(q.closes_at, 'short') })))}
        {todo.assignments.map((a) => {
          const end = endsAt(a)
          return toTab(`student-open-assignment-${a.id}`, 'assignments', a.title, end ? t('assignments.dueOn', { date: fmt.dateTime(end, 'short') }) : null)
        })}
        {todo.labs.map((l) => {
          const id = `student-open-lab-${l.id}`
          // A reopening for this student replaces the lab's own close.
          const until = l.extension_until && (!l.closes_at || Date.parse(l.extension_until) > Date.parse(l.closes_at)) ? l.extension_until : null
          const detail = until
            ? t('labs.extension.until', { date: fmt.dateTime(until, 'short') })
            : l.closes_at
              ? t('labs.dueOn', { date: fmt.dateTime(l.closes_at, 'short') })
              : null
          return (
            <li key={id} data-testid={`${id}-item`}>
              <Link data-testid={id} to="/home/classes/$classId/labs/$labId" params={{ classId, labId: l.id }} className={ROW}>
                <Line testId={id} tab="labs" title={l.title} detail={detail} />
              </Link>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
