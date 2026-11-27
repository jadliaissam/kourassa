// What the admin's two data-rights screens share (DR-T02).
import type { AdminDataRequest } from '../admin/data-requests-api'
import type { StudentStatus } from '../admin/student-merge-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge, type BadgeTone } from '../ui/Badge'
import type { DataRequestState } from '../workspace/data-requests-api'

const ACCOUNT_TONE: Record<StudentStatus, BadgeTone> = { active: 'success', disabled: 'warning', pending_deletion: 'danger' }
const STATE_TONE: Record<DataRequestState, BadgeTone> = { open: 'warning', approved: 'success', rejected: 'danger', withdrawn: 'neutral', cancelled: 'neutral' }

export function AccountStatusBadge({ testId, status }: { testId: string; status: StudentStatus }) {
  const { t } = useI18n()
  return (
    <Badge testId={testId} tone={ACCOUNT_TONE[status]}>
      {t(`merge.status.${status}`)}
    </Badge>
  )
}

/** A request's kind, state, who asked and when, the reason and the note sent back. */
export function RequestFacts({ testId, request: r }: { testId: string; request: AdminDataRequest }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const updated = r.cancelled_at ?? r.decided_at
  return (
    <div data-testid={`${testId}-facts`} className="flex flex-col gap-1">
      <div data-testid={`${testId}-line`} className="flex flex-wrap items-center gap-2">
        <span data-testid={`${testId}-kind`} className="font-medium">
          {t(`dataRequests.kind.${r.kind}`)}
        </span>
        <Badge testId={`${testId}-state`} tone={STATE_TONE[r.state]}>
          {t(r.state === 'approved' ? `dataRequests.approved.${r.kind}` : `dataRequests.state.${r.state}`)}
        </Badge>
      </div>
      <p data-testid={`${testId}-requester`} className="text-fg-muted">
        {t('adminData.askedBy', { name: `⁨${r.requester.display_name}⁩`, email: `⁨${r.requester.email}⁩`, date: fmt.date(r.created_at, 'medium') })}
        {updated && ` · ${t('dataRequests.updated', { date: fmt.date(updated, 'medium') })}`}
      </p>
      <p data-testid={`${testId}-reason`} dir="auto" className="whitespace-pre-line break-words">
        {t('dataRequests.reasonLine', { reason: r.reason })}
      </p>
      {r.decision_note && (
        <p data-testid={`${testId}-note`} dir="auto" className="whitespace-pre-line break-words rounded-lg bg-surface-muted px-3 py-2">
          {t('dataRequests.noteLine', { note: r.decision_note })}
        </p>
      )}
    </div>
  )
}
