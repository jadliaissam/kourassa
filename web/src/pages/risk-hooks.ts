// Shared hooks of the at-risk screens (M11-T03b).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'
import { useToast } from '../ui/toast-context'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { classKeys, classQuery } from '../workspace/classes-api'
import { liftSnooze, riskKeys, type RiskFlag, type RiskRule } from '../workspace/risk-api'

export const RISK_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_note: 'risk.error.note',
  class_read_only: 'class.error.readOnly',
}

/** Whether the professor can write: a writable class (not archived, loaded) and no impersonation. */
export function useRiskWritable(classId: string) {
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const cls = useQuery(classQuery(classId))
  return !impersonating && cls.data?.archived_at === null
}

/** The reasons that matched, one plain sentence each, with the numbers behind them. */
export function useReasonTexts() {
  const { t } = useI18n()
  const fmt = useFormat()
  return (flag: RiskFlag): string[] => {
    const n = flag.numbers
    const num = (k: string) => fmt.number(n[k] ?? 0)
    return flag.reasons.flatMap((reason): string[] => {
      switch (`${flag.rule}.${reason}`) {
        case 'absences.count':
          return [t('risk.reason.absences.count', { absent: num('absent'), count: num('count') })]
        case 'absences.rate':
          return [t('risk.reason.absences.rate', { rate: fmt.number(n.rate ?? 0, { maximumFractionDigits: 1 }), counted: num('counted'), threshold: num('rate_threshold') })]
        case 'deadlines.count':
          return [t('risk.reason.deadlines.count', { missed: num('missed'), count: num('count') })]
        case 'grades.under_pass':
          return [t('risk.reason.grades.under_pass', { previous: fmt.decimal(n.previous ?? 0, 2), last: fmt.decimal(n.last ?? 0, 2), pass: fmt.decimal(n.pass_mark ?? 0, 2) })]
        case 'grades.drop':
          return [t('risk.reason.grades.drop', { drop: fmt.decimal(n.drop ?? 0, 2), previous: fmt.decimal(n.previous ?? 0, 2), last: fmt.decimal(n.last ?? 0, 2), threshold: num('drop_threshold') })]
        case 'silence.days':
          return [t('risk.reason.silence.days', { since: num('since_days'), days: num('days') })]
        default:
          return []
      }
    })
  }
}

/** Lifts a snooze (the student's page and the row menu): the flags are read again; a gone or read-only case refreshes the class too. */
export function useLiftSnooze(classId: string) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  return useMutation({
    mutationFn: ({ memberId, rule }: { memberId: string; rule: RiskRule }) => liftSnooze(qc, classId, memberId, rule),
    onSuccess: () => toast.push({ kind: 'success', message: t('risk.lifted') }),
    onError: (err) => {
      // Already lifted elsewhere, or the class turned read-only: read again.
      if (isApiError(err) && (err.code === 'not_found' || err.code === 'class_read_only')) {
        void qc.invalidateQueries({ queryKey: riskKeys.flags(classId) })
        void qc.invalidateQueries({ queryKey: classKeys.detail(classId) })
      }
      toast.push({ kind: 'error', message: t(errorMessageKey(err, { ...RISK_ERRORS, not_found: 'risk.error.gone' })) })
    },
  })
}

