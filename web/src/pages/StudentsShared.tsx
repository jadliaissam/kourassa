import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FlagView, SnoozedView } from './RiskFlags'
import { ConfirmModal } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { useToast } from '../ui/toast-context'
import { createGroup, deleteGroup, GROUP_KINDS, renameGroup, type ClassGroup, type GroupKind, type Member } from '../workspace/class-members-api'
import type { MemberRisk } from '../workspace/risk-api'

// The Students tab's pieces shared by the phone list (ClassStudents) and the
// desktop one (StudentsDesktop): the group editor and a member's risk flags.

const GROUP_ERRORS: Record<string, MessageKey> = {
  group_exists: 'students.error.groupExists',
  invalid_group_name: 'students.error.groupName',
  group_has_sessions: 'students.error.groupHasSessions',
  group_has_slots: 'students.error.groupHasSlots',
}

const groupError = (err: unknown): MessageKey => (isApiError(err) && GROUP_ERRORS[err.code]) || errorMessageKey(err)

/** A member's flags and live snoozes under their name (professor-only; none for a member with neither). */
export function RiskCell({ orgId, classId, member, risk, canSnooze }: { orgId: string; classId: string; member: Pick<Member, 'id' | 'display_name'>; risk: MemberRisk | undefined; canSnooze: boolean }) {
  if (!risk || (risk.flags.length === 0 && risk.snoozed.length === 0)) return null
  const prefix = `students-risk-${member.id}`
  return (
    <div data-testid={prefix} className="mt-2 flex min-w-0 flex-col gap-1.5">
      {risk.flags.map((f) => (
        <FlagView key={f.rule} orgId={orgId} classId={classId} memberId={member.id} name={member.display_name} flag={f} prefix={prefix} compact canSnooze={canSnooze} />
      ))}
      {risk.snoozed.map((s) => (
        <SnoozedView key={s.rule} classId={classId} memberId={member.id} name={member.display_name} snooze={s} prefix={prefix} canLift={canSnooze} />
      ))}
    </div>
  )
}

export function GroupModal({
  classId,
  group,
  onClose,
  onDeleted,
}: {
  classId: string
  group: ClassGroup | 'new' | null
  onClose: () => void
  onDeleted: (id: string) => void
}) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const existing = group !== null && group !== 'new' ? group : null
  const [kind, setKind] = useState<GroupKind>(existing?.kind ?? 'td')
  const [name, setName] = useState(existing?.name ?? '')
  const [confirmDelete, setConfirmDelete] = useState(false)
  const save = useMutation({
    mutationFn: async () => {
      if (existing) await renameGroup(queryClient, classId, existing.id, name)
      else await createGroup(queryClient, classId, kind, name)
    },
    onSuccess: () => {
      toast.push({
        kind: 'success',
        message: t(existing ? 'students.groupRenamed' : 'students.groupCreated'),
      })
      onClose()
    },
  })
  const remove = useMutation({
    mutationFn: () => deleteGroup(queryClient, classId, existing!.id),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('students.groupDeleted') })
      onDeleted(existing!.id)
      onClose()
    },
    // A group with sessions or timetable slots stays: say why (M7-T06a).
    onError: (err) => toast.push({ kind: 'error', message: t(groupError(err)) }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }
  return (
    <>
      <Modal
        testId="students-group-modal"
        open={group !== null && !confirmDelete}
        onClose={onClose}
        title={existing ? t('students.editGroup') : t('students.newGroup')}
        closeLabel={t('common.close')}
        footer={
          <>
            {existing && (
              <Button testId="students-group-delete" variant="ghost" onClick={() => setConfirmDelete(true)}>
                {t('common.delete')}
              </Button>
            )}
            <Button testId="students-group-save" type="submit" form="students-group-form" loading={save.isPending}>
              {existing ? t('common.save') : t('common.create')}
            </Button>
          </>
        }
      >
        <form id="students-group-form" data-testid="students-group-form" onSubmit={submit} className="flex flex-col gap-4 p-5">
          {!existing && (
            <Select
              testId="students-group-kind"
              label={t('students.kindLabel')}
              value={kind}
              onChange={(e) => setKind(e.target.value as GroupKind)}
              options={GROUP_KINDS.map((k) => ({
                value: k,
                label: t(`students.kind.${k}`),
              }))}
            />
          )}
          <Input
            testId="students-group-name"
            label={t('students.groupName')}
            hint={t('students.groupNameHint')}
            value={name}
            maxLength={50}
            required
            onChange={(e) => setName(e.target.value)}
            error={save.isError ? t(groupError(save.error)) : undefined}
          />
        </form>
      </Modal>
      <ConfirmModal
        testId="students-group-confirm"
        open={confirmDelete}
        title={t('students.deleteGroup')}
        body={t('students.deleteGroupBody')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        onConfirm={() => remove.mutate()}
        onClose={() => setConfirmDelete(false)}
      />
    </>
  )
}
