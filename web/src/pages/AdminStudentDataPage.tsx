// One student's data rights, for the admin (DR-T02): the account's state and
// who scheduled a pending deletion, the export, scheduling and cancelling the
// deletion (with or without a request), and the open requests.
import { useQuery } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { useState } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { adminDataErrorKey, studentDataRightsQuery, type AdminDataRequest, type StudentDataRights } from '../admin/data-requests-api'
import { orgQuery } from '../admin/orgs-api'
import { BackLink, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { useI18n } from '../i18n/i18n-context'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { CancelDeletionDialog, ExportDialog, RejectDialog, ScheduleDeletionDialog } from './AdminDataDialogs'
import { AccountStatusBadge, RequestFacts } from './AdminDataParts'

const route = getRouteApi('/admin/orgs/$orgId/students/$studentId/data-rights')

export function AdminStudentDataPage() {
  const { t } = useI18n()
  const { orgId, studentId } = route.useParams()
  const org = useQuery(orgQuery(orgId))
  const rights = useQuery(studentDataRightsQuery(orgId, studentId))
  return (
    <AdminShell active="orgs">
      <BackLink testId="admin-student-data-back" to="/admin/orgs/$orgId/data-requests" params={{ orgId }}>
        {t('adminData.title')}
      </BackLink>
      <PageHeader testId="admin-student-data-header" title={rights.data?.student.display_name ?? t('adminData.student.title')} description={org.data?.name} />
      <TimeZoneProvider timeZone={org.data?.timezone}>
        {rights.isPending ? (
          <SkeletonText testId="admin-student-data-loading" lines={5} />
        ) : rights.isError && isApiError(rights.error) && rights.error.status === 404 ? (
          <EmptyState testId="admin-student-data-missing" icon="me" title={t('adminData.error.notFound')} />
        ) : rights.data ? (
          <Rights key={studentId} orgId={orgId} data={rights.data} />
        ) : (
          <FormError testId="admin-student-data-error" message={t(adminDataErrorKey(rights.error))} />
        )}
      </TimeZoneProvider>
    </AdminShell>
  )
}

type Open = { do: 'export' | 'delete' | 'cancel' } | { do: 'reject'; request: AdminDataRequest }

function Rights({ orgId, data }: { orgId: string; data: StudentDataRights }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const [open, setOpen] = useState<Open | null>(null)
  const s = data.student
  const date = s.deletion_at ? fmt.dateTime(s.deletion_at) : ''
  // A staff deletion is the only one the admin cancels; the student's own can be taken over.
  const byStaff = s.deletion_by === 'staff'
  const canSchedule = s.status === 'active' || s.deletion_by === 'student'
  const close = () => setOpen(null)
  return (
    <div data-testid="admin-student-data" className="flex flex-col gap-4">
      <section data-testid="admin-student-data-account" className="flex flex-col gap-2 rounded-2xl border border-border bg-surface p-5 text-sm shadow-sm">
        <div data-testid="admin-student-data-head" className="flex flex-wrap items-center gap-2">
          <bdi data-testid="admin-student-data-email" className="break-all">
            {s.email}
          </bdi>
          <AccountStatusBadge testId="admin-student-data-status" status={s.status} />
        </div>
        <p data-testid="admin-student-data-deletion" data-by={s.deletion_by ?? 'none'} className={s.deletion_by ? 'font-medium text-danger-fg' : 'text-fg-muted'}>
          {s.deletion_by === null ? t('adminData.student.noDeletion') : t(byStaff ? 'adminData.student.byStaff' : 'adminData.student.byStudent', { date })}
        </p>
      </section>

      <section data-testid="admin-student-data-actions-card" aria-labelledby="admin-student-data-actions-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm">
        <h2 data-testid="admin-student-data-actions-title" id="admin-student-data-actions-title" className="text-base font-semibold">
          {t('adminData.student.actions')}
        </h2>
        <p data-testid="admin-student-data-actions-hint" className="text-sm text-fg-muted">
          {t('adminData.student.hint')}
        </p>
        <div data-testid="admin-student-data-actions" className="flex flex-wrap gap-2">
          <Button testId="admin-student-data-export" variant="secondary" onClick={() => setOpen({ do: 'export' })}>
            {t('adminData.export.open')}
          </Button>
          {canSchedule && (
            <Button testId="admin-student-data-schedule" variant="danger" onClick={() => setOpen({ do: 'delete' })}>
              {t('adminData.delete.open')}
            </Button>
          )}
          {byStaff && (
            <Button testId="admin-student-data-cancel" variant="secondary" onClick={() => setOpen({ do: 'cancel' })}>
              {t('adminData.cancel.open')}
            </Button>
          )}
        </div>
      </section>

      <section data-testid="admin-student-data-requests" aria-labelledby="admin-student-data-requests-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 text-sm shadow-sm">
        <h2 data-testid="admin-student-data-requests-title" id="admin-student-data-requests-title" className="text-base font-semibold">
          {t('adminData.student.requests')}
        </h2>
        {data.requests.length === 0 ? (
          <p data-testid="admin-student-data-requests-empty" className="text-fg-muted">
            {t('adminData.emptyOpen')}
          </p>
        ) : (
          <ul data-testid="admin-student-data-requests-list" className="flex flex-col divide-y divide-border">
            {data.requests.map((r) => (
              <li key={r.id} data-testid={`admin-request-${r.id}`} data-state={r.state} className="flex flex-col gap-2 py-3">
                <RequestFacts testId={`admin-request-${r.id}`} request={r} />
                <Button testId={`admin-request-${r.id}-reject`} size="sm" variant="secondary" className="self-start" onClick={() => setOpen({ do: 'reject', request: r })}>
                  {t('adminData.reject.open')}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </section>

      {open?.do === 'export' && <ExportDialog orgId={orgId} student={s} onClose={close} />}
      {open?.do === 'delete' && <ScheduleDeletionDialog orgId={orgId} student={s} onClose={close} />}
      {open?.do === 'cancel' && <CancelDeletionDialog orgId={orgId} student={s} onClose={close} />}
      {open?.do === 'reject' && <RejectDialog orgId={orgId} request={open.request} onClose={close} />}
    </div>
  )
}
