import { useInfiniteQuery } from '@tanstack/react-query'
import { useMemo, useState, type FormEvent } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { orgsListQuery } from '../admin/orgs-api'
import { FormError } from '../admin/period-ui'
import { auditQuery, type AuditEntry, type AuditFilters } from '../admin/professors-api'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { InZone } from '../i18n/InZone'
import { zonedDayStart } from '../i18n/format'
import { useTimeZone } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'

/** Action families the filter offers (a prefix matches all actions of the family). */
const FAMILIES = ['auth.', 'org.', 'invite.', 'academic_year.', 'semester.', 'professor.', 'impersonation.', 'course.', 'class.', 'attendance.', 'timetable.', 'participation.', 'gradebook.', 'quiz.', 'lab.', 'student.', 'file.', 'feedback.', 'chat.'] as const

interface Draft {
  org: string
  actor: string
  action: string
  from: string
  to: string
}

const EMPTY: Draft = { org: '', actor: '', action: '', from: '', to: '' }

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/** IDs shortened to their first 8 characters; codes and numbers in full. */
const short = (v: unknown) => (typeof v === 'string' ? (UUID.test(v) ? v.slice(0, 8) : v) : JSON.stringify(v))

/** Days are those of the zone the rows are shown in; the "to" day is included (the bound is the next day's start). */
function filtersOf(d: Draft, timeZone: string): AuditFilters {
  return {
    org: d.org || undefined,
    actor: d.actor.trim() || undefined,
    action: d.action || undefined,
    from: zonedDayStart(d.from, timeZone)?.toISOString(),
    to: zonedDayStart(d.to, timeZone, 1)?.toISOString(),
  }
}

export function AuditPage() {
  const { t } = useI18n()
  const timeZone = useTimeZone()
  const [draft, setDraft] = useState(EMPTY)
  const [applied, setApplied] = useState<AuditFilters>({})
  // The first page of orgs (50) only: enough for now; a searchable picker can come later.
  const orgs = useInfiniteQuery(orgsListQuery('all')).data?.pages.flatMap((p) => p.orgs) ?? []
  const log = useInfiniteQuery(auditQuery(applied))
  const rows = useMemo(() => log.data?.pages.flatMap((p) => p.entries) ?? [], [log.data])
  const set = (k: keyof Draft, v: string) => setDraft((d) => ({ ...d, [k]: v }))

  const submit = (e: FormEvent) => {
    e.preventDefault()
    // Days of the chosen org's zone (its rows are shown in it), else the console's (M7-T09).
    const zone = draft.org ? orgs.find((o) => o.id === draft.org)?.timezone : timeZone
    if (zone) setApplied(filtersOf(draft, zone))
  }

  return (
    <AdminShell active="audit">
      <PageHeader testId="audit-header" title={t('audit.title')} description={t('audit.description')} />
      <form data-testid="audit-filters" onSubmit={submit} className="mb-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <Select
          testId="audit-org"
          label={t('audit.filter.org')}
          value={draft.org}
          onChange={(e) => set('org', e.target.value)}
          options={[{ value: '', label: t('audit.filter.all') }, ...orgs.map((o) => ({ value: o.id, label: o.name }))]}
        />
        <Input testId="audit-actor" label={t('audit.filter.actor')} type="email" dir="ltr" value={draft.actor} onChange={(e) => set('actor', e.target.value)} />
        <Select
          testId="audit-action"
          label={t('audit.filter.action')}
          value={draft.action}
          onChange={(e) => set('action', e.target.value)}
          options={[{ value: '', label: t('audit.filter.all') }, ...FAMILIES.map((f) => ({ value: f, label: t(`audit.family.${f.slice(0, -1)}` as 'audit.family.auth') }))]}
        />
        <Input testId="audit-from" label={t('audit.filter.from')} type="date" dir="ltr" value={draft.from} onChange={(e) => set('from', e.target.value)} />
        <Input testId="audit-to" label={t('audit.filter.to')} type="date" dir="ltr" value={draft.to} onChange={(e) => set('to', e.target.value)} />
        <div data-testid="audit-filter-actions" className="flex items-end gap-2">
          <Button testId="audit-apply" type="submit">
            {t('audit.apply')}
          </Button>
          <Button
            testId="audit-clear"
            variant="ghost"
            onClick={() => {
              setDraft(EMPTY)
              setApplied({})
            }}
          >
            {t('audit.clear')}
          </Button>
        </div>
      </form>
      {log.isPending ? (
        <SkeletonText testId="audit-loading" lines={4} />
      ) : log.isError ? (
        <FormError testId="audit-error" message={t(errorMessageKey(log.error))} />
      ) : (
        <Table<AuditEntry>
          testId="audit-table"
          caption={t('audit.title')}
          rows={rows}
          rowKey={(e) => e.id}
          empty={<EmptyState testId="audit-empty" icon="inbox" title={t('audit.empty')} />}
          columns={[
            { key: 'at', header: t('audit.col.at'), cell: (e) => <span data-testid={`audit-row-at-${e.id}`} className="whitespace-nowrap tabular-nums"><InZone timeZone={e.org_id ? e.org_timezone : undefined}>{(f) => f.dateTime(e.at)}</InZone></span> },
            { key: 'action', header: t('audit.col.action'), cell: (e) => <code data-testid={`audit-row-action-${e.id}`} dir="ltr" className="font-mono text-xs">{e.action}</code> },
            { key: 'org', header: t('audit.col.org'), cell: (e) => e.org_name ?? '–' },
            {
              key: 'actor',
              header: t('audit.col.actor'),
              cell: (e) =>
                e.actor_email ? (
                  <bdi data-testid={`audit-row-actor-${e.id}`}>{e.actor_email}</bdi>
                ) : e.actor_id ? (
                  <code data-testid={`audit-row-actor-${e.id}`} dir="ltr" className="font-mono text-xs">
                    {e.actor_id.slice(0, 8)}
                  </code>
                ) : (
                  t('audit.anonymous')
                ),
            },
            {
              key: 'details',
              header: t('audit.col.details'),
              cell: (e) => (
                <code data-testid={`audit-row-meta-${e.id}`} dir="ltr" className="font-mono text-xs break-all text-fg-muted">
                  {[e.target_type && `${e.target_type}:${e.target_id?.slice(0, 8)}`, ...Object.entries(e.meta).map(([k, v]) => `${k}=${short(v)}`)]
                    .filter(Boolean)
                    .join(' ')}
                </code>
              ),
            },
          ]}
        />
      )}
      {log.hasNextPage && (
        <div data-testid="audit-more" className="mt-4 flex justify-center">
          <Button testId="audit-load-more" variant="secondary" loading={log.isFetchingNextPage} onClick={() => void log.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
    </AdminShell>
  )
}
