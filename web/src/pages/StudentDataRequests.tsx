import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import {
  createDataRequest,
  dataRequestErrorKey,
  dataRequestsKey,
  isStaleRequest,
  REASON_MAX,
  studentDataRequestsQuery,
  withdrawDataRequest,
  type DataRequest,
  type DataRequestKind,
  type DataRequestState,
} from '../workspace/data-requests-api'

// A professor asks the administrator to export or delete a student's data
// (DR-T02; spec docs/specs/data-rights.md "Staff requests (DR-T01s)"): the two
// requests with their reason, and the state of the ones already made. The
// professor never gets the file.

const STATE_TONE: Record<DataRequestState, BadgeTone> = { open: 'warning', approved: 'success', rejected: 'danger', withdrawn: 'neutral', cancelled: 'neutral' }

/**
 * The section of the student's page. `writable` is false in a read-only class
 * and under impersonation: the history stays, nothing can be asked or
 * withdrawn, and with no history nothing shows.
 */
export function StudentDataRequests({ orgId, studentId, name, accountActive, writable }: { orgId: string; studentId: string; name: string; accountActive: boolean; writable: boolean }) {
  const { t } = useI18n()
  const list = useInfiniteQuery(studentDataRequestsQuery(orgId, studentId))
  const [asking, setAsking] = useState<DataRequestKind | null>(null)
  const requests = list.data?.pages.flatMap((p) => p.requests) ?? []
  if (!writable && requests.length === 0 && !list.isError) return null
  const isOpen = (kind: DataRequestKind) => requests.some((r) => r.kind === kind && r.state === 'open')
  return (
    <section data-testid="data-requests" aria-labelledby="data-requests-title" className="rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <h2 data-testid="data-requests-title" id="data-requests-title" className="text-base font-semibold">
        {t('dataRequests.title')}
      </h2>
      <p data-testid="data-requests-hint" className="mb-3 mt-1 text-sm text-fg-muted">
        {t('dataRequests.hint')}
      </p>
      {writable && (
        <div data-testid="data-requests-actions" className="mb-3 flex flex-wrap gap-2">
          <Button testId="data-requests-export" variant="secondary" size="sm" disabled={!accountActive || list.isPending || isOpen('export')} onClick={() => setAsking('export')}>
            {t('dataRequests.askExport')}
          </Button>
          <Button testId="data-requests-deletion" variant="danger" size="sm" disabled={!accountActive || list.isPending || isOpen('deletion')} onClick={() => setAsking('deletion')}>
            {t('dataRequests.askDeletion')}
          </Button>
        </div>
      )}
      {writable && !accountActive && (
        <p data-testid="data-requests-inactive" className="mb-3 text-caption text-fg-muted">
          {t('dataRequests.error.notActive')}
        </p>
      )}
      {list.isPending ? (
        <SkeletonText testId="data-requests-loading" lines={2} />
      ) : list.isError && requests.length === 0 ? (
        <FormError testId="data-requests-error" message={t(dataRequestErrorKey(list.error))} />
      ) : requests.length === 0 ? (
        <p data-testid="data-requests-empty" className="text-sm text-fg-muted">
          {t('dataRequests.empty')}
        </p>
      ) : (
        <ul data-testid="data-requests-list" className="flex flex-col divide-y divide-border">
          {requests.map((r) => (
            <DataRequestItem key={r.id} request={r} writable={writable} />
          ))}
        </ul>
      )}
      {list.hasNextPage && (
        <div data-testid="data-requests-more-wrap" className="mt-2 flex justify-center">
          <Button testId="data-requests-more" variant="ghost" size="sm" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
            {t('dataRequests.more')}
          </Button>
        </div>
      )}
      {writable && asking && <AskDialog studentId={studentId} name={name} kind={asking} onClose={() => setAsking(null)} />}
    </section>
  )
}

/** One request as its professor sees it, with "Retirer" while it is open. */
export function DataRequestItem({ request: r, writable }: { request: DataRequest; writable: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const id = `data-request-${r.id}`
  const withdraw = useMutation({
    mutationFn: () => withdrawDataRequest(qc, r.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('dataRequests.withdrawn') }),
    onError: (err) => {
      if (!isStaleRequest(err)) return
      // Decided meanwhile: the list says how.
      toast.push({ kind: 'error', message: t(dataRequestErrorKey(err)) })
      void qc.invalidateQueries({ queryKey: dataRequestsKey })
    },
  })
  return (
    <li data-testid={id} data-state={r.state} className="flex flex-col gap-1 py-3 text-sm">
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center justify-between gap-2">
        <span data-testid={`${id}-kind`} className="font-medium">
          {t(`dataRequests.kind.${r.kind}`)}
        </span>
        <Badge testId={`${id}-state`} tone={STATE_TONE[r.state]}>
          {t(r.state === 'approved' ? `dataRequests.approved.${r.kind}` : `dataRequests.state.${r.state}`)}
        </Badge>
      </div>
      <p data-testid={`${id}-dates`} className="text-xs text-fg-muted">
        {t('dataRequests.asked', { date: fmt.date(r.created_at, 'medium') })}
        {(r.cancelled_at ?? r.decided_at) && ` · ${t('dataRequests.updated', { date: fmt.date((r.cancelled_at ?? r.decided_at)!, 'medium') })}`}
      </p>
      <p data-testid={`${id}-reason`} dir="auto" className="whitespace-pre-line break-words">
        {t('dataRequests.reasonLine', { reason: r.reason })}
      </p>
      {r.decision_note && (
        <p data-testid={`${id}-note`} dir="auto" className="whitespace-pre-line break-words rounded-lg bg-surface-muted px-3 py-2">
          {t('dataRequests.noteLine', { note: r.decision_note })}
        </p>
      )}
      {writable && r.state === 'open' && (
        <Button testId={`${id}-withdraw`} variant="ghost" size="sm" className="self-start" loading={withdraw.isPending} onClick={() => withdraw.mutate()}>
          {t('dataRequests.withdraw')}
        </Button>
      )}
      {withdraw.isError && !isStaleRequest(withdraw.error) && <FormError testId={`${id}-error`} message={t(dataRequestErrorKey(withdraw.error))} />}
    </li>
  )
}

/** Mounted only while open. The reason is required: the administrator reads it, the student never does. */
function AskDialog({ studentId, name, kind, onClose }: { studentId: string; name: string; kind: DataRequestKind; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [reason, setReason] = useState('')
  const send = useMutation({
    mutationFn: () => createDataRequest(qc, studentId, kind, reason.trim()),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('dataRequests.sent') })
      onClose()
    },
    onError: (err) => {
      if (isStaleRequest(err)) void qc.invalidateQueries({ queryKey: dataRequestsKey })
    },
  })
  const ready = reason.trim() !== ''
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !send.isPending) send.mutate()
  }
  return (
    <Modal
      testId="data-request-dialog"
      open
      onClose={onClose}
      busy={send.isPending}
      title={t(kind === 'export' ? 'dataRequests.dialog.exportTitle' : 'dataRequests.dialog.deletionTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="data-request-cancel" variant="ghost" disabled={send.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="data-request-submit" type="submit" form="data-request-form" variant={kind === 'deletion' ? 'danger' : 'primary'} loading={send.isPending} disabled={!ready}>
            {t('dataRequests.dialog.submit')}
          </Button>
        </>
      }
    >
      <form id="data-request-form" data-testid="data-request-form" className="flex flex-col gap-4" onSubmit={submit}>
        <p data-testid="data-request-body" className="text-sm text-fg-muted">
          {t(kind === 'export' ? 'dataRequests.dialog.exportBody' : 'dataRequests.dialog.deletionBody', { name: `⁨${name}⁩` })}
        </p>
        <Textarea
          testId="data-request-reason"
          label={t('dataRequests.dialog.reason')}
          hint={t('dataRequests.dialog.reasonHint')}
          counter
          required
          maxLength={REASON_MAX}
          value={reason}
          onChange={(e) => setReason(e.target.value)}
        />
        {send.isError && <FormError testId="data-request-error" message={t(dataRequestErrorKey(send.error))} />}
      </form>
    </Modal>
  )
}
