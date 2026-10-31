import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { StudentShell } from '../app/StudentShell'
import { meQuery } from '../auth/session'
import { myClassesQuery, type MyClass } from '../auth/student-classes-api'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { buttonClasses } from '../ui/button-styles'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'

/**
 * The student's Classes tab (M1-T06): their classes as cards (group, status),
 * each opening the class page, and "+ Join a class". Live: membership.changed
 * refetches them (M1-T05). Spec: docs/specs/web-app.md.
 */
export function HomePage() {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  const classes = useQuery(myClassesQuery)
  return (
    <StudentShell testId="home-shell" activeId="classes">
      <PageHeader testId="home-header" title={t('home.title')} actions={classes.data?.length ? <JoinLink testId="home-join" /> : undefined} />
      {me && !me.email_verified && (
        <p data-testid="home-verify" role="status" className="mb-4 rounded-lg bg-brand-subtle px-3 py-2 text-sm text-accent">
          {t('student.verifyBanner')}{' '}
          <Link data-testid="home-verify-link" to="/verify-email" className="font-medium underline-offset-2 hover:underline">
            {t('student.verifyNow')}
          </Link>
        </p>
      )}
      {classes.isPending ? (
        <SkeletonText testId="home-loading" lines={3} />
      ) : classes.isError ? (
        <FormError testId="home-error" message={t(errorMessageKey(classes.error))} />
      ) : classes.data.length === 0 ? (
        <div data-testid="home-classes-card" className="rounded-lg border border-border bg-surface">
          <EmptyState
            testId="home-classes-empty"
            icon="classes"
            title={t('home.noClasses')}
            description={t('home.noClassesHint')}
            action={<JoinLink testId="home-join" />}
          />
        </div>
      ) : (
        <ul data-testid="home-class-list" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {classes.data.map((c) => (
            <ClassCard key={c.member_id} c={c} />
          ))}
        </ul>
      )}
    </StudentShell>
  )
}

function JoinLink({ testId }: { testId: string }) {
  const { t } = useI18n()
  return (
    <Link data-testid={testId} to="/join" className={buttonClasses('primary', 'md')}>
      <Icon testId={`${testId}-icon`} name="plus" />
      {t('home.join')}
    </Link>
  )
}

/** One class: title, status, professor and the student's groups; opens the class page. */
function ClassCard({ c }: { c: MyClass }) {
  const { t } = useI18n()
  const id = c.class_id
  return (
    <li data-testid={`home-class-${id}`} className="animate-step-in motion-reduce:animate-none">
      <Link
        data-testid={`home-class-link-${id}`}
        to="/home/classes/$classId"
        params={{ classId: id }}
        className="flex h-full flex-col gap-2 rounded-2xl border border-border bg-surface p-4 shadow-sm transition-[box-shadow,translate] duration-150 ease-out hover:shadow-md focus-visible:shadow-md motion-safe:hover:-translate-y-0.5 motion-reduce:transition-none"
      >
        <span data-testid={`home-class-head-${id}`} className="flex items-start justify-between gap-2">
          <span data-testid={`home-class-title-${id}`} className="font-semibold">
            {c.title}
          </span>
          <Badge testId={`home-class-status-${id}`} tone={c.status === 'active' ? 'success' : 'warning'}>
            {c.status === 'active' ? t('home.classActive') : t('home.classPending')}
          </Badge>
        </span>
        <span data-testid={`home-class-professor-${id}`} className="text-sm text-fg-muted">
          {c.professor_name}
        </span>
        <GroupChips testId={`home-class-groups-${id}`} groups={c.groups} />
      </Link>
    </li>
  )
}

/** The student's groups in a class (cours, TD, TP); nothing when there are none. */
export function GroupChips({ testId, groups }: { testId: string; groups: MyClass['groups'] }) {
  const { t } = useI18n()
  if (groups.length === 0) return null
  return (
    <span data-testid={testId} className="flex flex-wrap gap-1.5">
      {groups.map((g) => (
        <span
          key={g.id}
          data-testid={`${testId}-${g.id}`}
          className="rounded-full bg-surface-muted px-2 py-0.5 text-xs text-fg-muted"
          title={t(`students.kind.${g.kind}`)}
        >
          <span data-testid={`${testId}-${g.id}-kind`} className="sr-only">
            {t(`students.kind.${g.kind}`)}{' '}
          </span>
          {g.name}
        </span>
      ))}
    </span>
  )
}
