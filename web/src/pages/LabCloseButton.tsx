// The professor's manual close of an open lab, normal or live (owner
// 2026-12-05; docs/specs/labs.md): a danger-outline button that asks to
// confirm (closing is for good: students then read their answers only; a
// live lab's session goes on), then closes it and says so. On the lab's
// page and on each open row of the class's labs list.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmModal } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import type { ButtonSize } from '../ui/button-styles'
import { Icon } from '../ui/Icon'
import { useToast } from '../ui/toast-context'
import { LAB_ERRORS, setLabState, type LabSummary } from '../workspace/labs-api'

export function LabCloseButton({
  classId,
  lab,
  testId,
  label,
  size = 'md',
  className,
}: {
  classId: string
  lab: Pick<LabSummary, 'id' | 'kind' | 'title'>
  testId: string
  label: string
  size?: ButtonSize
  className?: string
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [confirming, setConfirming] = useState(false)
  // A read-only impersonation cannot write: no button.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const live = lab.kind === 'live'
  const close = useMutation({
    mutationFn: () => setLabState(qc, classId, lab.id, 'close'),
    onSuccess: () => {
      setConfirming(false)
      toast.push({ kind: 'success', message: t('labs.closeDone') })
    },
  })
  if (impersonating) return null
  return (
    <>
      <Button testId={testId} variant="danger-outline" size={size} className={className} onClick={() => setConfirming(true)}>
        <Icon testId={`${testId}-icon`} name={live ? 'stop' : 'lock'} className="size-4" />
        {label}
      </Button>
      <ConfirmModal
        testId={`${testId}-confirm`}
        open={confirming}
        title={t('labs.closeTitle', { title: lab.title })}
        body={t(live ? 'labs.closeBodyLive' : 'labs.closeBody')}
        confirmLabel={t('labs.closeConfirm')}
        pending={close.isPending}
        error={close.isError ? t(errorMessageKey(close.error, LAB_ERRORS)) : undefined}
        onConfirm={() => close.mutate()}
        onClose={() => {
          setConfirming(false)
          close.reset()
        }}
      />
    </>
  )
}
