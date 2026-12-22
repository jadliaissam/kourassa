// The admin's "student login addresses" screen of one org: find a student by
// name, email or institutional ID, then change their primary address, send a
// reset link or manage their login emails (spec docs/specs/auth.md "Login
// emails").
import { useQuery } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AccountLogins } from '../admin/AccountLogins'
import { AdminShell } from '../admin/AdminShell'
import { orgQuery } from '../admin/orgs-api'
import { BackLink, FormError } from '../admin/period-ui'
import { MIN_QUERY, mergeErrorKey, studentSearchQuery, type StudentHit } from '../admin/student-merge-api'
import { useI18n } from '../i18n/i18n-context'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { PageHeader } from '../layouts/PageHeader'
import { AltName } from '../ui/AltName'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'

const route = getRouteApi('/admin/orgs/$orgId/student-logins')

export function StudentLoginsPage() {
  const { t } = useI18n()
  const { orgId } = route.useParams()
  const org = useQuery(orgQuery(orgId))
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const [chosen, setChosen] = useState<StudentHit | null>(null)
  const hits = useQuery(studentSearchQuery(orgId, q))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const next = text.trim()
    if (next.length >= MIN_QUERY) setQ(next)
  }

  return (
    <AdminShell active="orgs">
      <BackLink testId="student-logins-back" to="/admin/orgs/$orgId" params={{ orgId }}>
        {org.data?.name ?? t('org.back')}
      </BackLink>
      <PageHeader testId="student-logins-header" title={t('studentLogins.title')} description={t('studentLogins.description')} />
      {chosen ? (
        <div data-testid="student-logins-chosen" className="flex flex-col gap-4">
          <div data-testid="student-logins-chosen-row" className="flex flex-wrap items-center justify-between gap-3">
            <p data-testid="student-logins-chosen-name" className="font-medium text-fg">
              {chosen.display_name}
              <AltName name={chosen.alt_name} testId="student-logins-chosen-alt" className="ms-2" />
            </p>
            <Button testId="student-logins-another" variant="ghost" size="sm" onClick={() => setChosen(null)}>
              {t('studentLogins.another')}
            </Button>
          </div>
          <TimeZoneProvider timeZone={org.data?.timezone}>
            <AccountLogins accountId={chosen.id} testId="student-logins-card" />
          </TimeZoneProvider>
        </div>
      ) : (
        <Card testId="student-logins-search" as="section">
          <form data-testid="student-logins-form" className="flex items-end gap-2" onSubmit={submit}>
            <div data-testid="student-logins-query-wrap" className="min-w-0 flex-1">
              <Input
                testId="student-logins-query"
                label={t('merge.search.label')}
                hint={t('merge.search.hint')}
                value={text}
                minLength={MIN_QUERY}
                maxLength={100}
                onChange={(e) => setText(e.target.value)}
              />
            </div>
            <Button testId="student-logins-submit" type="submit" variant="secondary" loading={hits.isFetching} disabled={text.trim().length < MIN_QUERY}>
              {t('merge.search.submit')}
            </Button>
          </form>
          <div data-testid="student-logins-results" className="mt-3" aria-live="polite">
            {q.length < MIN_QUERY ? null : hits.isPending ? (
              <SkeletonText testId="student-logins-loading" lines={2} />
            ) : hits.isError ? (
              <FormError testId="student-logins-error" message={t(mergeErrorKey(hits.error))} />
            ) : hits.data.length === 0 ? (
              <p data-testid="student-logins-empty" className="text-sm text-fg-muted">
                {t('merge.search.empty')}
              </p>
            ) : (
              <ul data-testid="student-logins-list" className="divide-y divide-border rounded-xl border border-border">
                {hits.data.map((h) => (
                  <li key={h.id} data-testid={`student-logins-item-${h.id}`} className="flex items-center justify-between gap-3 p-3">
                    <div data-testid={`student-logins-hit-${h.id}`} className="min-w-0">
                      <p data-testid={`student-logins-hit-${h.id}-name`} className="font-medium text-fg">
                        {h.display_name}
                      </p>
                      <p data-testid={`student-logins-hit-${h.id}-email`} className="break-all text-sm text-fg-muted">
                        <bdi data-testid={`student-logins-hit-${h.id}-email-value`}>{h.email}</bdi>
                      </p>
                    </div>
                    <Button testId={`student-logins-pick-${h.id}`} variant="secondary" size="sm" disabled={h.status === 'pending_deletion'} onClick={() => setChosen(h)}>
                      {t('studentLogins.open')}
                    </Button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </Card>
      )}
    </AdminShell>
  )
}
