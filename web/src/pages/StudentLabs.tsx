// A student's labs (M4-T02a): the class page's "TP" card (the normal labs
// open to them, due first) and a lab's page: its instructions, documents
// and exercises. Answering comes with M4-T02b.
import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { lazy, Suspense } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { StudentShell } from '../app/StudentShell'
import { myClassQuery } from '../auth/student-classes-api'
import { myLabQuery, type MyLabSummary } from '../auth/student-labs-api'
import { formatBytes } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import type { LabFile } from '../workspace/labs-api'

const Markdown = lazy(() => import('../markdown/Markdown'))

/** The class page's "TP" card (its data loaded with the page's): nothing when the class has no lab for the student. */
export function LabsCard({ classId, data: list }: { classId: string; data: UseQueryResult<MyLabSummary[]> }) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (list.isError) return <FormError testId="student-labs-error" message={t(errorMessageKey(list.error))} />
  if (!list.data || list.data.length === 0) return null
  return (
    <section data-testid="student-labs" aria-labelledby="student-labs-title" className="mb-4 rounded-2xl border border-border bg-surface shadow-sm">
      <h2 id="student-labs-title" data-testid="student-labs-title" className="border-b border-border px-4 py-3 font-semibold">
        {t('class.tab.labs')}
      </h2>
      <ul data-testid="student-labs-list" className="divide-y divide-border">
        {list.data.map((l) => (
          <li key={l.id} data-testid={`student-lab-${l.id}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-3">
            <Link
              data-testid={`student-lab-${l.id}-open`}
              to="/home/classes/$classId/labs/$labId"
              params={{ classId, labId: l.id }}
              dir="auto"
              className="min-w-0 flex-1 basis-48 truncate text-sm font-medium hover:text-accent"
            >
              {l.title}
            </Link>
            <Badge testId={`student-lab-${l.id}-state`} tone={l.state === 'open' ? 'success' : 'warning'}>
              {t(`labs.state.${l.state}`)}
            </Badge>
            <span data-testid={`student-lab-${l.id}-meta`} className="text-xs tabular-nums text-fg-muted">
              {t('labs.exercisesCount', { count: l.exercises })}
              {l.closes_at ? ` · ${t('labs.dueOn', { date: fmt.dateTime(l.closes_at, 'short') })}` : ''}
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

function FileLink({ testId, file }: { testId: string; file: LabFile }) {
  const fmt = useFormat()
  return (
    <a data-testid={testId} href={file.url} target="_blank" rel="noreferrer" dir="auto" className="inline-flex min-w-0 items-center gap-1 truncate text-sm font-medium text-accent hover:underline">
      <Icon testId={`${testId}-icon`} name="inbox" className="size-4 shrink-0" />
      {file.name} <span data-testid={`${testId}-size`} className="text-xs font-normal tabular-nums text-fg-muted">({formatBytes(fmt, file.size)})</span>
    </a>
  )
}

/** A lab's page (`/home/classes/$classId/labs/$labId`). */
export function StudentLabPage() {
  const { t } = useI18n()
  const fmt = useFormat()
  const { classId, labId } = useParams({ from: '/home/classes/$classId/labs/$labId' })
  const cls = useQuery(myClassQuery(classId))
  const lab = useQuery(myLabQuery(classId, labId))
  return (
    <StudentShell testId="student-lab-shell" activeId="classes">
      <div data-testid="student-lab-top" className="mb-2">
        <Link data-testid="student-lab-back" to="/home/classes/$classId" params={{ classId }} className="inline-flex items-center gap-1 text-sm text-fg-muted hover:text-fg">
          <Icon testId="student-lab-back-icon" name="arrowBack" className="size-4 rtl:-scale-x-100" />
          {cls.data?.title ?? t('nav.classes')}
        </Link>
      </div>
      {lab.isPending ? (
        <SkeletonText testId="student-lab-loading" lines={6} />
      ) : lab.isError ? (
        isApiError(lab.error) && lab.error.status === 404 ? (
          <PageHeader testId="student-lab-missing" title={t('labs.missing')} />
        ) : (
          <FormError testId="student-lab-error" message={t(errorMessageKey(lab.error))} />
        )
      ) : (
        <article data-testid="student-lab" className="flex flex-col gap-4">
          <PageHeader
            testId="student-lab-header"
            title={lab.data.title}
            description={lab.data.closes_at ? t('labs.dueOn', { date: fmt.dateTime(lab.data.closes_at, 'long') }) : undefined}
            actions={
              <Badge testId="student-lab-state" tone={lab.data.state === 'open' ? 'success' : 'warning'}>
                {t(`labs.state.${lab.data.state}`)}
              </Badge>
            }
          />
          {lab.data.state === 'closed' && (
            <p data-testid="student-lab-closed" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
              {t('labs.studentClosed')}
            </p>
          )}
          {lab.data.body_md !== '' && (
            <div data-testid="student-lab-body" className="rounded-2xl border border-border bg-surface p-4 shadow-sm sm:p-6">
              <Suspense fallback={<SkeletonText testId="student-lab-body-loading" lines={4} />}>
                <Markdown testId="student-lab-content" source={lab.data.body_md} />
              </Suspense>
            </div>
          )}
          {lab.data.files.length > 0 && (
            <section data-testid="student-lab-files" aria-labelledby="student-lab-files-title" className="rounded-2xl border border-border bg-surface p-4 shadow-sm sm:p-6">
              <h2 id="student-lab-files-title" data-testid="student-lab-files-title" className="mb-2 font-semibold">
                {t('labs.files')}
              </h2>
              <ul data-testid="student-lab-files-list" className="flex flex-col gap-2">
                {lab.data.files.map((f) => (
                  <li key={f.id} data-testid={`student-lab-file-${f.id}`}>
                    <FileLink testId={`student-lab-file-${f.id}-link`} file={f} />
                  </li>
                ))}
              </ul>
            </section>
          )}
          <ol data-testid="student-lab-exercises" className="flex flex-col gap-4">
            {lab.data.exercises.map((e, i) => (
              <li key={e.id} data-testid={`student-lab-exercise-${e.id}`} className="rounded-2xl border border-border bg-surface p-4 shadow-sm sm:p-6">
                <h2 data-testid={`student-lab-exercise-${e.id}-title`} dir="auto" className="mb-2 font-semibold">
                  {t('labs.exerciseNumber', { n: i + 1 })} · {e.title}
                </h2>
                {e.body_md !== '' && (
                  <Suspense fallback={<SkeletonText testId={`student-lab-exercise-${e.id}-loading`} lines={3} />}>
                    <Markdown testId={`student-lab-exercise-${e.id}-body`} source={e.body_md} />
                  </Suspense>
                )}
                {e.file && (
                  <div data-testid={`student-lab-exercise-${e.id}-file`} className="mt-2">
                    <FileLink testId={`student-lab-exercise-${e.id}-file-link`} file={e.file} />
                  </div>
                )}
              </li>
            ))}
          </ol>
        </article>
      )}
    </StudentShell>
  )
}
