// The admin's actions on a student's data (DR-T02): the export and the
// deletion after the password again, the deletion's cancellation and a
// request's rejection. Each dialog is mounted only while open.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent, type ReactNode } from 'react'
import {
  adminDataErrorKey,
  cancelStudentDeletion,
  downloadStudentExport,
  isStaleState,
  NOTE_MAX,
  refreshDataRights,
  rejectDataRequest,
  scheduleStudentDeletion,
  type AdminDataRequest,
} from '../admin/data-requests-api'
import { ConfirmModal, FormError } from '../admin/period-ui'
import type { StudentStatus } from '../admin/student-merge-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'

export interface ActionStudent {
  id: string
  display_name: string
  status: StudentStatus
}

interface ActionProps {
  orgId: string
  student: ActionStudent
  onClose: () => void
}

const isolate = (name: string) => `⁨${name}⁩`

/** The refusal of an action: the screen behind reads the state again when it changed. */
function useRefusal(orgId: string) {
  const qc = useQueryClient()
  return (err: unknown) => {
    if (isStaleState(err)) void refreshDataRights(qc, orgId)
  }
}

/** The password again (the re-authentication the action spends), then the action. */
function ReauthDialog({
  testId,
  title,
  submitLabel,
  danger,
  password,
  onPassword,
  pending,
  error,
  onSubmit,
  onClose,
  children,
}: {
  testId: string
  title: string
  submitLabel: string
  danger?: boolean
  password: string
  onPassword: (v: string) => void
  pending: boolean
  error: unknown
  onSubmit: () => void
  onClose: () => void
  children: ReactNode
}) {
  const { t } = useI18n()
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (password && !pending) onSubmit()
  }
  return (
    <Modal
      testId={testId}
      open
      onClose={onClose}
      busy={pending}
      title={title}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${testId}-cancel`} variant="ghost" disabled={pending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${testId}-submit`} type="submit" form={`${testId}-form`} variant={danger ? 'danger' : 'primary'} loading={pending} disabled={!password}>
            {submitLabel}
          </Button>
        </>
      }
    >
      <form id={`${testId}-form`} data-testid={`${testId}-form`} className="flex flex-col gap-4" onSubmit={submit}>
        {children}
        <Input
          testId={`${testId}-password`}
          label={t('adminData.password')}
          hint={t('adminData.passwordHint')}
          type="password"
          autoComplete="current-password"
          dir="ltr"
          value={password}
          required
          onChange={(e) => onPassword(e.target.value)}
        />
        {error != null && <FormError testId={`${testId}-error`} message={t(adminDataErrorKey(error))} />}
      </form>
    </Modal>
  )
}

export function ExportDialog({ orgId, student, onClose }: ActionProps) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const refused = useRefusal(orgId)
  const [password, setPassword] = useState('')
  const run = useMutation({
    mutationFn: () => downloadStudentExport(orgId, student.id, password),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('adminData.export.done') })
      // The open export request, if any, is now approved.
      void refreshDataRights(qc, orgId)
      onClose()
    },
    onError: (err) => {
      setPassword('')
      refused(err)
    },
  })
  return (
    <ReauthDialog
      testId="admin-export-dialog"
      title={t('adminData.export.title')}
      submitLabel={t('adminData.export.submit')}
      password={password}
      onPassword={setPassword}
      pending={run.isPending}
      error={run.error}
      onSubmit={() => run.mutate()}
      onClose={onClose}
    >
      <p data-testid="admin-export-dialog-body" className="text-sm text-fg-muted">
        {t('adminData.export.body', { name: isolate(student.display_name) })}
      </p>
    </ReauthDialog>
  )
}

export function ScheduleDeletionDialog({ orgId, student, onClose }: ActionProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const refused = useRefusal(orgId)
  const [password, setPassword] = useState('')
  const run = useMutation({
    mutationFn: () => scheduleStudentDeletion(orgId, student.id, password),
    onSuccess: (res) => {
      const date = fmt.date(res.deletion_at, 'long')
      toast.push({ kind: 'success', message: t(res.previous === 'self' ? 'adminData.delete.doneTakeover' : 'adminData.delete.done', { date }) })
      void refreshDataRights(qc, orgId)
      onClose()
    },
    onError: (err) => {
      setPassword('')
      refused(err)
    },
  })
  return (
    <ReauthDialog
      testId="admin-delete-dialog"
      title={t('adminData.delete.title')}
      submitLabel={t('adminData.delete.submit')}
      danger
      password={password}
      onPassword={setPassword}
      pending={run.isPending}
      error={run.error}
      onSubmit={() => run.mutate()}
      onClose={onClose}
    >
      <p data-testid="admin-delete-dialog-body" className="text-sm">
        {t('adminData.delete.body', { name: isolate(student.display_name) })}
      </p>
      <ul data-testid="admin-delete-dialog-effects" className="list-disc rounded-xl bg-danger-subtle p-4 ps-8 text-sm text-danger-fg">
        <li data-testid="admin-delete-dialog-delay">{t('adminData.delete.delay')}</li>
        <li data-testid="admin-delete-dialog-signin">{t('adminData.delete.noSignIn')}</li>
        <li data-testid="admin-delete-dialog-email">{t('adminData.delete.email')}</li>
      </ul>
      {student.status === 'pending_deletion' && (
        <p data-testid="admin-delete-dialog-takeover" className="text-sm font-medium">
          {t('adminData.delete.takeover')}
        </p>
      )}
    </ReauthDialog>
  )
}

export function CancelDeletionDialog({ orgId, student, onClose }: ActionProps) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const refused = useRefusal(orgId)
  const run = useMutation({
    mutationFn: () => cancelStudentDeletion(orgId, student.id),
    onSuccess: (res) => {
      // Two answers: the account is back, or the student's own deletion is pending again.
      toast.push({ kind: 'success', message: t(res.status === 'active' ? 'adminData.cancel.doneActive' : 'adminData.cancel.doneSelf') })
      void refreshDataRights(qc, orgId)
      onClose()
    },
    onError: refused,
  })
  return (
    <ConfirmModal
      testId="admin-cancel-dialog"
      open
      title={t('adminData.cancel.title')}
      body={t('adminData.cancel.body', { name: isolate(student.display_name) })}
      confirmLabel={t('adminData.cancel.submit')}
      pending={run.isPending}
      error={run.isError ? t(adminDataErrorKey(run.error)) : undefined}
      onConfirm={() => !run.isPending && run.mutate()}
      onClose={() => !run.isPending && onClose()}
    />
  )
}

export function RejectDialog({ orgId, request, onClose }: { orgId: string; request: AdminDataRequest; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const refused = useRefusal(orgId)
  const [note, setNote] = useState('')
  const run = useMutation({
    mutationFn: () => rejectDataRequest(orgId, request.id, note.trim()),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('adminData.reject.done') })
      void refreshDataRights(qc, orgId)
      onClose()
    },
    onError: refused,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!run.isPending) run.mutate()
  }
  return (
    <Modal
      testId="admin-reject-dialog"
      open
      onClose={onClose}
      busy={run.isPending}
      title={t('adminData.reject.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="admin-reject-dialog-cancel" variant="ghost" disabled={run.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="admin-reject-dialog-submit" type="submit" form="admin-reject-dialog-form" variant="danger" loading={run.isPending}>
            {t('adminData.reject.submit')}
          </Button>
        </>
      }
    >
      <form id="admin-reject-dialog-form" data-testid="admin-reject-dialog-form" className="flex flex-col gap-4" onSubmit={submit}>
        <p data-testid="admin-reject-dialog-body" className="text-sm text-fg-muted">
          {t('adminData.reject.body', { name: isolate(request.requester.display_name) })}
        </p>
        <Textarea testId="admin-reject-dialog-note" label={t('adminData.reject.note')} counter maxLength={NOTE_MAX} value={note} onChange={(e) => setNote(e.target.value)} />
        {run.isError && <FormError testId="admin-reject-dialog-error" message={t(adminDataErrorKey(run.error))} />}
      </form>
    </Modal>
  )
}
