// Where the professor's "request decided" notification leads (DR-T02). The
// notification names the request only: the student's page when a class of
// theirs has the student, else the request itself.
import { useQuery } from '@tanstack/react-query'
import { getRouteApi, Navigate } from '@tanstack/react-router'
import { BackLink, FormError } from '../admin/period-ui'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { dataRequestErrorKey, locatedRequestQuery } from '../workspace/data-requests-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { DataRequestItem } from './StudentDataRequests'

const route = getRouteApi('/workspace/$orgId/data-requests/$requestId')

export function DataRequestPage() {
  const { t } = useI18n()
  const { orgId, requestId } = route.useParams()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const found = useQuery(locatedRequestQuery(orgId, requestId))
  const student = found.data?.student
  if (student) {
    return <Navigate to="/workspace/$orgId/classes/$classId/students/$memberId" params={{ orgId, classId: student.classId, memberId: student.memberId }} replace />
  }
  return (
    <ProfessorShell orgId={orgId} active="classes">
      <BackLink testId="data-request-page-back" to="/workspace/$orgId" params={{ orgId }}>
        {t('dataRequests.page.back')}
      </BackLink>
      <PageHeader testId="data-request-page-header" title={t('dataRequests.page.title')} />
      {found.isPending ? (
        <SkeletonText testId="data-request-page-loading" lines={4} />
      ) : found.isError ? (
        <FormError testId="data-request-page-error" message={t(dataRequestErrorKey(found.error))} />
      ) : !found.data ? (
        <EmptyState testId="data-request-page-missing" icon="inbox" title={t('dataRequests.page.missing')} />
      ) : (
        <section data-testid="data-request-page" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
          <h2 data-testid="data-request-page-student" dir="auto" className="text-base font-semibold">
            {found.data.request.student.display_name}
          </h2>
          <p data-testid="data-request-page-no-class" className="mt-1 text-sm text-fg-muted">
            {t('dataRequests.page.noClass')}
          </p>
          <ul data-testid="data-request-page-list">
            <DataRequestItem request={found.data.request} writable={!impersonating} />
          </ul>
        </section>
      )}
    </ProfessorShell>
  )
}
