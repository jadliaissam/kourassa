// "Compter dans le carnet" (GF-T01): a gradebook column's own switch, apart
// from its publication. On, its grades count in the averages and the final,
// published or not; off, they are provisional (kept, counted in nothing).
// Used on the pages of the activities that have a column (an assignment, a
// quiz's results, a lab, a written exam); the gradebook's header has its own.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmModal } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'
import { GRADEBOOK_ERRORS, finalizeGrades, gradebookQuery, unfinalizeGrades } from './gradebook-api'

interface Props {
  classId: string
  /** The column's id: an assignment's, a quiz's, a lab grade's or a written exam's (the activity's own id but for a lab). */
  columnId: string
  testId: string
  readOnly?: boolean
  /** Called once the column changed, to read the activity again. */
  onChanged?: () => void
  className?: string
}

export function FinalSwitch({ classId, columnId, testId, readOnly = false, onChanged, className }: Props) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const book = useQuery(gradebookQuery(classId))
  const [ask, setAsk] = useState<'ungraded' | 'remove' | null>(null)
  const column = book.data?.columns.find((c) => c.id === columnId)
  const change = useMutation({
    mutationFn: async ({ on, confirmUngraded }: { on: boolean; confirmUngraded?: boolean }) => {
      if (on) await finalizeGrades(qc, classId, [columnId], confirmUngraded)
      else await unfinalizeGrades(qc, classId, [columnId])
      return on
    },
    onSuccess: (on) => {
      setAsk(null)
      toast.push({ kind: 'success', message: t(on ? 'gradebook.final.added' : 'gradebook.final.removed') })
      onChanged?.()
    },
    onError: (err) => {
      if (isApiError(err) && err.code === 'ungraded_work') setAsk('ungraded')
      else {
        setAsk(null)
        toast.push({ kind: 'error', message: t(errorMessageKey(err, GRADEBOOK_ERRORS)) })
      }
    },
  })
  if (!column) return null
  const final = Boolean(column.final_at)
  return (
    <div data-testid={`${testId}-box`} data-final={final ? 'true' : 'false'} className={className}>
      <Switch
        testId={testId}
        label={t('gradebook.final.switch')}
        hint={final ? t('gradebook.final.finalOn', { date: fmt.dateTime(column.final_at ?? '') }) : t('gradebook.final.provisionalHint')}
        checked={final}
        disabled={readOnly || change.isPending}
        onChange={(e) => {
          if (e.target.checked) change.mutate({ on: true })
          // Off changes what students see of a published column: confirmed.
          else if (column.published_at !== null) setAsk('remove')
          else change.mutate({ on: false })
        }}
      />
      <ConfirmModal
        testId={`${testId}-confirm`}
        open={ask !== null}
        title={ask === 'remove' ? t('gradebook.final.removeTitle', { title: column.title }) : t('gradebook.final.confirmTitle')}
        body={ask === 'remove' ? t('gradebook.final.removeBodyPublished') : t('gradebook.final.confirmBody')}
        confirmLabel={ask === 'remove' ? t('gradebook.final.remove') : t('gradebook.final.confirmUngraded')}
        pending={change.isPending}
        onConfirm={() => change.mutate(ask === 'remove' ? { on: false } : { on: true, confirmUngraded: true })}
        onClose={() => setAsk(null)}
      />
    </div>
  )
}
