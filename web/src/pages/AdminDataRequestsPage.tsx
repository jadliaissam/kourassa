// The admin's data requests of one org (DR-T02; spec docs/specs/data-rights.md
// "Staff requests (DR-T01s)"): the professors' requests, open ones first
// (the default filter), and a look-up to reach any student of the org. A
// request is approved by doing it: the export, or the deletion.
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { adminDataErrorKey, orgDataRequestsQuery, REQUEST_FILTERS, type AdminDataRequest, type RequestFilter } from '../admin/data-requests-api'
import { orgQuery } from '../admin/orgs-api'
import { BackLink, FormError } from '../admin/period-ui'
import { mergeErrorKey, MIN_QUERY, studentSearchQuery } from '../admin/student-merge-api'
import { useI18n } from '../i18n/i18n-context'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { ExportDialog, RejectDialog, ScheduleDeletionDialog } from './AdminDataDialogs'
import { AccountStatusBadge, RequestFacts } from './AdminDataParts'

const route = getRouteApi('/admin/orgs/$orgId/data-requests')

type Action = { do: 'export' | 'delete' | 'reject'; request: AdminDataRequest }

export function AdminDataRequestsPage() {
  const { t } = useI18n()
  const { orgId } = route.useParams()
  const filter: RequestFilter = route.useSearch().state ?? 'open'
  const navigate = useNavigate()
  const org = useQuery(orgQuery(orgId))
  return (
    <AdminShell active="orgs">
      <BackLink testId="admin-data-back" to="/admin/orgs/$orgId" params={{ orgId }}>
        {org.data?.name ?? t('org.back')}
      </BackLink>
      <PageHeader testId="admin-data-header" title={t('adminData.title')} description={t('adminData.description')} />
      <TimeZoneProvider timeZone={org.data?.timezone}>
        <div data-testid="admin-data-body" className="flex flex-col gap-5">
          <div data-testid="admin-data-filters">
            <ChipRow testId="admin-data-filter" label={t('adminData.filter.label')} className="max-md:px-0">
              {REQUEST_FILTERS.map((f) => (
                <FilterChip
                  key={f}
                  testId={`admin-data-filter-${f}`}
                  pressed={filter === f}
                  onClick={() => void navigate({ to: '/admin/orgs/$orgId/data-requests', params: { orgId }, search: { state: f === 'open' ? undefined : f }, replace: true })}
                >
                  {t(`adminData.filter.${f}`)}
                </FilterChip>
              ))}
            </ChipRow>
          </div>
          <RequestList key={filter} orgId={orgId} filter={filter} />
          <StudentLookup orgId={orgId} />
        </div>
      </TimeZoneProvider>
    </AdminShell>
  )
}

function RequestList({ orgId, filter }: { orgId: string; filter: RequestFilter }) {
  const { t } = useI18n()
  const list = useInfiniteQuery(orgDataRequestsQuery(orgId, filter))
  // The row is copied: an action's dialog outlives the row once the list is read again.
  const [action, setAction] = useState<Action | null>(null)
  const requests = list.data?.pages.flatMap((p) => p.requests) ?? []
  const close = () => setAction(null)
  return (
    <section data-testid="admin-data-requests" aria-label={t('adminData.requests')} className="flex flex-col gap-3">
      {list.isPending ? (
        <SkeletonText testId="admin-data-loading" lines={4} />
      ) : list.isError && requests.length === 0 ? (
        <FormError testId="admin-data-error" message={t(adminDataErrorKey(list.error))} />
      ) : requests.length === 0 ? (
        <EmptyState testId="admin-data-empty" icon="inbox" title={t(filter === 'open' ? 'adminData.emptyOpen' : 'adminData.empty')} />
      ) : (
        <ul data-testid="admin-data-list" className="flex flex-col gap-3">
          {requests.map((r) => {
            const id = `admin-request-${r.id}`
            return (
              <li key={r.id} data-testid={id} data-state={r.state} className="flex flex-col gap-2 rounded-2xl border border-border bg-surface p-4 text-sm shadow-sm">
                <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
                  <Link data-testid={`${id}-student`} to="/admin/orgs/$orgId/students/$studentId/data-rights" params={{ orgId, studentId: r.student.id }} className="font-semibold text-accent hover:underline">
                    {r.student.display_name}
                  </Link>
                  <AccountStatusBadge testId={`${id}-account`} status={r.student.status} />
                </div>
                <bdi data-testid={`${id}-email`} className="self-start break-all text-fg-muted">
                  {r.student.email}
                </bdi>
                <RequestFacts testId={id} request={r} />
                {r.state === 'open' && (
                  <div data-testid={`${id}-actions`} className="flex flex-wrap gap-2">
                    {r.kind === 'export' ? (
                      <Button testId={`${id}-export`} size="sm" onClick={() => setAction({ do: 'export', request: r })}>
                        {t('adminData.export.open')}
                      </Button>
                    ) : (
                      <Button testId={`${id}-delete`} size="sm" variant="danger" onClick={() => setAction({ do: 'delete', request: r })}>
                        {t('adminData.delete.open')}
                      </Button>
                    )}
                    <Button testId={`${id}-reject`} size="sm" variant="secondary" onClick={() => setAction({ do: 'reject', request: r })}>
                      {t('adminData.reject.open')}
                    </Button>
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {list.hasNextPage && (
        <div data-testid="admin-data-more-wrap" className="flex justify-center">
          <Button testId="admin-data-more" variant="secondary" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
            {t('dataRequests.more')}
          </Button>
        </div>
      )}
      {action?.do === 'export' && <ExportDialog orgId={orgId} student={action.request.student} onClose={close} />}
      {action?.do === 'delete' && <ScheduleDeletionDialog orgId={orgId} student={action.request.student} onClose={close} />}
      {action?.do === 'reject' && <RejectDialog orgId={orgId} request={action.request} onClose={close} />}
    </section>
  )
}

/** Any student of the org, with or without a request: the same look-up as the accounts' merge. */
function StudentLookup({ orgId }: { orgId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const hits = useQuery(studentSearchQuery(orgId, q))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const next = text.trim()
    if (next.length >= MIN_QUERY) setQ(next)
  }
  return (
    <section data-testid="admin-data-lookup" aria-labelledby="admin-data-lookup-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <h2 data-testid="admin-data-lookup-title" id="admin-data-lookup-title" className="text-base font-semibold">
        {t('adminData.lookup.title')}
      </h2>
      <p data-testid="admin-data-lookup-hint" className="mb-4 text-sm text-fg-muted">
        {t('adminData.lookup.hint')}
      </p>
      <form data-testid="admin-data-lookup-form" className="flex flex-wrap items-end gap-2" onSubmit={submit}>
        <div data-testid="admin-data-lookup-query-wrap" className="min-w-0 flex-1 basis-60">
          <Input testId="admin-data-lookup-query" label={t('merge.search.label')} hint={t('merge.search.hint')} value={text} minLength={MIN_QUERY} maxLength={100} onChange={(e) => setText(e.target.value)} />
        </div>
        <Button testId="admin-data-lookup-search" type="submit" variant="secondary" loading={hits.isFetching} disabled={text.trim().length < MIN_QUERY}>
          {t('merge.search.submit')}
        </Button>
      </form>
      <div data-testid="admin-data-lookup-results" className="mt-3" aria-live="polite">
        {q.length < MIN_QUERY ? null : hits.isPending ? (
          <SkeletonText testId="admin-data-lookup-loading" lines={2} />
        ) : hits.isError ? (
          <FormError testId="admin-data-lookup-error" message={t(mergeErrorKey(hits.error))} />
        ) : hits.data.length === 0 ? (
          <p data-testid="admin-data-lookup-empty" className="text-sm text-fg-muted">
            {t('merge.search.empty')}
          </p>
        ) : (
          <ul data-testid="admin-data-lookup-list" className="divide-y divide-border rounded-xl border border-border">
            {hits.data.map((h) => {
              const id = `admin-data-hit-${h.id}`
              return (
                <li key={h.id} data-testid={id} className="flex flex-wrap items-center justify-between gap-3 p-3 text-sm">
                  <div data-testid={`${id}-info`} className="flex min-w-0 flex-col gap-0.5">
                    <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
                      <span data-testid={`${id}-name`} className="font-medium">
                        {h.display_name}
                      </span>
                      <AccountStatusBadge testId={`${id}-status`} status={h.status} />
                    </div>
                    <bdi data-testid={`${id}-email`} className="self-start break-all">
                      {h.email}
                    </bdi>
                    <span data-testid={`${id}-seen`} className="text-xs text-fg-muted">
                      {h.last_seen_at ? t('merge.account.lastSeen', { date: fmt.date(h.last_seen_at, 'medium') }) : t('merge.account.neverSeen')}
                    </span>
                  </div>
                  <Link data-testid={`${id}-open`} to="/admin/orgs/$orgId/students/$studentId/data-rights" params={{ orgId, studentId: h.id }} className={buttonClasses('secondary', 'sm')}>
                    {t('adminData.lookup.open')}
                  </Link>
                </li>
              )
            })}
          </ul>
        )}
      </div>
    </section>
  )
}
