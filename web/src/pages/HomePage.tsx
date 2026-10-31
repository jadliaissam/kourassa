import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { SignedInShell } from '../app/SignedInShell'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { EmptyState } from '../ui/EmptyState'
import { errorMessageKey } from '../api/messages'
import { FormError } from '../admin/period-ui'
import { myClassesQuery } from '../auth/student-classes-api'
import { Badge } from '../ui/Badge'
import { buttonClasses } from '../ui/button-styles'
import { SkeletonText } from '../ui/Skeleton'

/** Student landing until the student shell (M1-T06): their classes, live (M1-T05). */
export function HomePage() {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  return (
    <SignedInShell testId="home-shell" nav={[{ id: 'home', label: t('nav.home'), href: '/home', icon: 'home' }]} activeId="home">
      <PageHeader testId="home-header" title={t('home.title')} />
      {me?.kind === 'student' && !me.email_verified && (
        <p data-testid="home-verify" role="status" className="mb-4 rounded-lg bg-brand-subtle px-3 py-2 text-sm text-accent">
          {t('student.verifyBanner')}{' '}
          <Link data-testid="home-verify-link" to="/verify-email" className="font-medium underline-offset-2 hover:underline">
            {t('student.verifyNow')}
          </Link>
        </p>
      )}
      {me?.kind === 'student' ? (
        <MyClasses />
      ) : (
        <div data-testid="home-card" className="rounded-lg border border-border bg-surface">
          <EmptyState testId="home-empty" title={t('home.emptyTitle')} description={t('home.emptyDescription')} />
        </div>
      )}
    </SignedInShell>
  )
}

/** The student's pending and active classes; membership.changed refetches them. */
function MyClasses() {
  const { t } = useI18n()
  const classes = useQuery(myClassesQuery)
  const join = (
    <Link data-testid="home-join" to="/join" className={buttonClasses('primary', 'md')}>
      {t('home.join')}
    </Link>
  )
  if (classes.isPending) return <SkeletonText testId="home-loading" lines={3} />
  if (classes.isError) return <FormError testId="home-error" message={t(errorMessageKey(classes.error))} />
  if (classes.data.length === 0) {
    return (
      <div data-testid="home-classes-card" className="rounded-lg border border-border bg-surface">
        <EmptyState testId="home-classes-empty" icon="classes" title={t('home.noClasses')} description={t('home.noClassesHint')} action={join} />
      </div>
    )
  }
  return (
    <div data-testid="home-classes" className="flex flex-col gap-4">
      <ul data-testid="home-class-list" className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {classes.data.map((c) => (
          <li key={c.member_id} data-testid={`home-class-${c.class_id}`} className="animate-step-in flex flex-col gap-2 rounded-2xl border border-border bg-surface p-4 shadow-sm motion-reduce:animate-none">
            <div data-testid={`home-class-head-${c.class_id}`} className="flex items-start justify-between gap-2">
              <span data-testid={`home-class-title-${c.class_id}`} className="font-semibold">
                {c.title}
              </span>
              <Badge testId={`home-class-status-${c.class_id}`} tone={c.status === 'active' ? 'success' : 'warning'}>
                {c.status === 'active' ? t('home.classActive') : t('home.classPending')}
              </Badge>
            </div>
            <span data-testid={`home-class-professor-${c.class_id}`} className="text-sm text-fg-muted">
              {c.professor_name}
            </span>
          </li>
        ))}
      </ul>
      <div data-testid="home-join-row">{join}</div>
    </div>
  )
}
