// The class's "Devoirs" tab (M5-T02a): its assignments by due date with
// their state and submissions; a new one is created by its title, points
// and due date (a gradebook column too) and opens in its editor.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { ASSIGNMENT_ERRORS, ASSIGNMENT_TITLE_MAX, assignmentsQuery, createAssignment } from '../workspace/assignments-api'
import { numberOf } from '../workspace/questions-api'

export function AssignmentsTab({ classId, readOnly }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  // The due date is the org's wall clock: no form until its zone is known (M7-T09).
  const tz = useTimeZone()
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const qc = useQueryClient()
  const navigate = useNavigate()
  const list = useQuery(assignmentsQuery(classId))
  const [title, setTitle] = useState('')
  const [points, setPoints] = useState('20')
  const [due, setDue] = useState('')
  const create = useMutation({
    mutationFn: () => createAssignment(qc, classId, { title, max_points: numberOf(points) ?? 0, category_id: null, opens_at: '', closes_at: due, body_md: '' }),
    onSuccess: (a) => void navigate({ to: '/workspace/$orgId/classes/$classId/assignments/$assignmentId', params: { orgId, classId, assignmentId: a.id } }),
  })
  const ready = tz !== null && title.trim() !== '' && due !== '' && (numberOf(points) ?? 0) > 0
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !create.isPending) create.mutate()
  }
  return (
    <section data-testid="assignments" aria-label={t('class.tab.assignments')} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      {!readOnly && tz === null && <SkeletonText testId="assignments-new-zone-loading" lines={1} />}
      {!readOnly && tz !== null && (
        <form data-testid="assignments-new" noValidate onSubmit={submit} className="flex flex-wrap items-end gap-2">
          <div data-testid="assignments-new-field" className="min-w-0 flex-1 basis-64">
            <Input testId="assignments-new-title" label={t('assignments.newTitle')} placeholder={t('assignments.newPlaceholder')} dir="auto" value={title} maxLength={ASSIGNMENT_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
          </div>
          <div data-testid="assignments-new-points-field" className="w-28">
            <Input testId="assignments-new-points" label={t('assignments.points')} inputMode="decimal" dir="ltr" value={points} maxLength={7} onChange={(e) => setPoints(e.target.value)} />
          </div>
          <Input testId="assignments-new-due" type="datetime-local" label={t('assignments.due', { zone: tz })} value={due} onChange={(e) => setDue(e.target.value)} />
          <Button testId="assignments-new-submit" type="submit" disabled={!ready} loading={create.isPending}>
            <Icon testId="assignments-new-icon" name="plus" className="size-4" />
            {t('assignments.new')}
          </Button>
          {create.isError && (
            <div data-testid="assignments-new-failed" className="basis-full">
              <FormError testId="assignments-new-error" message={t(errorMessageKey(create.error, ASSIGNMENT_ERRORS))} />
            </div>
          )}
        </form>
      )}
      {list.isPending ? (
        <SkeletonText testId="assignments-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="assignments-error" message={t(errorMessageKey(list.error, ASSIGNMENT_ERRORS))} />
      ) : list.data.length === 0 ? (
        <EmptyState testId="assignments-empty" icon="inbox" title={t('assignments.empty')} description={t('assignments.emptyHint')} />
      ) : (
        <ul data-testid="assignments-list" className="flex flex-col divide-y divide-border">
          {list.data.map((a) => {
            const id = `assignments-a-${a.id}`
            return (
              <li key={a.id} data-testid={id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-3">
                <Link
                  data-testid={`${id}-open`}
                  to="/workspace/$orgId/classes/$classId/assignments/$assignmentId"
                  params={{ orgId, classId, assignmentId: a.id }}
                  dir="auto"
                  className="min-w-0 flex-1 basis-48 truncate text-sm font-medium hover:text-accent"
                >
                  {a.title}
                </Link>
                <Badge testId={`${id}-state`} tone={a.state === 'open' ? 'success' : 'neutral'}>
                  {t(`assignments.state.${a.state}`)}
                </Badge>
                <span data-testid={`${id}-meta`} className="text-xs tabular-nums text-fg-muted">
                  {a.closes_at ? t('assignments.dueOn', { date: fmt.dateTime(a.closes_at, 'short') }) : ''}
                  {' · '}
                  {t('assignments.submissionsCount', { count: a.submissions })}
                </span>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
