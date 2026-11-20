// The at-risk flags as the professor reads them (M11-T03b; docs/specs/early-warning.md):
// each flag says which rule matched, the numbers and the records behind it
// (sessions by date, labs, assignments and columns linking to their pages), and
// can be snoozed for 14 days with an optional note. Never a score or a rank.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { useReasonTexts } from './risk-hooks'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { classKeys } from '../workspace/classes-api'
import { liftSnooze, NOTE_MAX, riskKeys, snoozeFlag, SNOOZE_DAYS, type RiskFlag, type RiskRecord, type RiskRule, type RiskSnooze } from '../workspace/risk-api'

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_note: 'risk.error.note',
  class_read_only: 'class.error.readOnly',
}

function RecordItem({ orgId, classId, prefix, r, i }: { orgId: string; classId: string; prefix: string; r: RiskRecord; i: number }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const when = fmt.dateTime(r.at, 'medium')
  const id = `${prefix}-record-${i}`
  const title = r.title && r.title.trim() !== '' ? r.title : t('risk.record.untitled')
  const link = (child: string) => {
    if (r.kind === 'lab' && r.id)
      return (
        <Link data-testid={`${id}-link`} to="/workspace/$orgId/classes/$classId/labs/$labId" params={{ orgId, classId, labId: r.id }} className="font-medium hover:text-accent">
          {child}
        </Link>
      )
    if (r.kind === 'assignment' && r.id)
      return (
        <Link data-testid={`${id}-link`} to="/workspace/$orgId/classes/$classId/assignments/$assignmentId" params={{ orgId, classId, assignmentId: r.id }} className="font-medium hover:text-accent">
          {child}
        </Link>
      )
    if (r.kind === 'column')
      return (
        <Link data-testid={`${id}-link`} to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'grades' }} className="font-medium hover:text-accent">
          {child}
        </Link>
      )
    return (
      <span data-testid={`${id}-title`} className="font-medium">
        {child}
      </span>
    )
  }
  let body
  switch (r.kind) {
    case 'session':
      body = (
        <span data-testid={`${id}-text`}>
          {t('risk.record.session')}{' '}
          <bdi data-testid={`${id}-date`} dir="ltr">
            {when}
          </bdi>
        </span>
      )
      break
    case 'lab':
    case 'assignment':
      body = (
        <span data-testid={`${id}-text`}>
          {link(title)} <span data-testid={`${id}-due`} className="text-fg-muted">
            {t('risk.record.due', { date: when })}
          </span>
        </span>
      )
      break
    case 'column':
      body = (
        <span data-testid={`${id}-text`}>
          {link(title)}{' '}
          <span data-testid={`${id}-detail`} className="text-fg-muted">
            {r.value !== undefined ? (
              <bdi data-testid={`${id}-value`} dir="ltr">
                {fmt.decimal(r.value, 2)}/20
              </bdi>
            ) : null}{' '}
            {when}
          </span>
        </span>
      )
      break
    case 'activity':
      body = <span data-testid={`${id}-text`}>{t('risk.record.activity', { date: when })}</span>
      break
    default:
      body = <span data-testid={`${id}-text`}>{t('risk.record.joined', { date: when })}</span>
  }
  return (
    <li data-testid={id} data-kind={r.kind}>
      {body}
    </li>
  )
}

/**
 * One flag: its rule, the reasons with their numbers, the records behind it,
 * and "Mettre en pause" where the professor can write. `compact` (the list)
 * folds the records into a disclosure.
 */
export function FlagView({
  orgId,
  classId,
  memberId,
  name,
  flag,
  prefix,
  compact = false,
  canSnooze,
}: {
  orgId: string
  classId: string
  memberId: string
  name: string
  flag: RiskFlag
  prefix: string
  compact?: boolean
  canSnooze: boolean
}) {
  const { t } = useI18n()
  const reasons = useReasonTexts()(flag)
  const [snoozing, setSnoozing] = useState(false)
  const id = `${prefix}-flag-${flag.rule}`
  const records = flag.records.length > 0 && (
    <ul data-testid={`${id}-records`} className="mt-1 flex flex-col gap-0.5 text-xs">
      {flag.records.map((r, i) => (
        <RecordItem key={i} orgId={orgId} classId={classId} prefix={id} r={r} i={i} />
      ))}
    </ul>
  )
  return (
    <div data-testid={id} className="flex min-w-0 flex-col gap-1 rounded-lg border border-warning/40 bg-warning-subtle/40 px-3 py-2 text-sm">
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center justify-between gap-2">
        <Badge testId={`${id}-rule`} tone="warning">
          {t(`risk.rule.${flag.rule}`)}
        </Badge>
        {canSnooze && (
          <Button testId={`${id}-snooze`} size="sm" variant="ghost" onClick={() => setSnoozing(true)} aria-label={t('risk.snooze.label', { rule: t(`risk.rule.${flag.rule}`), name })}>
            {t('risk.snooze.open')}
          </Button>
        )}
      </div>
      <ul data-testid={`${id}-reasons`} className="flex flex-col gap-0.5">
        {reasons.map((text, i) => (
          <li key={i} data-testid={`${id}-reason-${i}`}>
            {text}
          </li>
        ))}
      </ul>
      {records &&
        (compact ? (
          <details data-testid={`${id}-details`}>
            <summary data-testid={`${id}-details-summary`} className="cursor-pointer text-xs text-fg-muted">
              {t('risk.records')}
            </summary>
            {records}
          </details>
        ) : (
          records
        ))}
      {snoozing && <SnoozeDialog classId={classId} memberId={memberId} name={name} rule={flag.rule} prefix={id} onClose={() => setSnoozing(false)} />}
    </div>
  )
}

/** A live snooze: the rule, until when, the note; "Réactiver" lifts it where the professor can write. */
export function SnoozedView({ classId, memberId, name, snooze, prefix, canLift }: { classId: string; memberId: string; name: string; snooze: RiskSnooze; prefix: string; canLift: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const id = `${prefix}-snoozed-${snooze.rule}`
  const lift = useMutation({
    mutationFn: () => liftSnooze(qc, classId, memberId, snooze.rule),
    onSuccess: () => toast.push({ kind: 'success', message: t('risk.lifted') }),
    onError: (err) => {
      // Already lifted elsewhere, or the class turned read-only: read again.
      if (isApiError(err) && (err.code === 'not_found' || err.code === 'class_read_only')) {
        void qc.invalidateQueries({ queryKey: riskKeys.flags(classId) })
        void qc.invalidateQueries({ queryKey: classKeys.detail(classId) })
      }
      toast.push({ kind: 'error', message: t(errorMessageKey(err, { ...ERRORS, not_found: 'risk.error.gone' })) })
    },
  })
  return (
    <div data-testid={id} className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-surface-muted px-3 py-2 text-sm">
      <span data-testid={`${id}-text`} className="min-w-0">
        <Badge testId={`${id}-badge`}>{t('risk.snoozed.badge', { rule: t(`risk.rule.${snooze.rule}`) })}</Badge>{' '}
        <span data-testid={`${id}-until`} className="text-xs text-fg-muted">
          {t('risk.snoozed.until', { date: fmt.date(snooze.until, 'medium') })}
        </span>
        {snooze.note && (
          <span data-testid={`${id}-note`} className="block break-words text-xs">
            {snooze.note}
          </span>
        )}
      </span>
      {canLift && (
        <Button testId={`${id}-lift`} size="sm" variant="ghost" loading={lift.isPending} onClick={() => lift.mutate()} aria-label={t('risk.lift.label', { rule: t(`risk.rule.${snooze.rule}`), name })}>
          {t('risk.lift.open')}
        </Button>
      )}
    </div>
  )
}

/** The snooze dialog: an optional note (500 characters at most), 14 days. */
function SnoozeDialog({ classId, memberId, name, rule, prefix, onClose }: { classId: string; memberId: string; name: string; rule: RiskRule; prefix: string; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [note, setNote] = useState('')
  const tooLong = [...note.trim()].length > NOTE_MAX
  const save = useMutation({
    mutationFn: () => snoozeFlag(qc, classId, memberId, rule, note),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('risk.snooze.done', { days: SNOOZE_DAYS }) })
      onClose()
    },
    onError: (err) => {
      if (isApiError(err) && (err.code === 'not_found' || err.code === 'class_read_only')) {
        void qc.invalidateQueries({ queryKey: riskKeys.flags(classId) })
        void qc.invalidateQueries({ queryKey: classKeys.detail(classId) })
      }
    },
  })
  const id = `${prefix}-snooze-dialog`
  return (
    <Modal
      testId={id}
      open
      onClose={() => !save.isPending && onClose()}
      title={t('risk.snooze.title', { rule: t(`risk.rule.${rule}`), name })}
      closeLabel={t('common.close')}
      busy={save.isPending}
      footer={
        <>
          <Button testId={`${id}-cancel`} variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${id}-confirm`} loading={save.isPending} disabled={tooLong} onClick={() => save.mutate()}>
            {t('risk.snooze.confirm')}
          </Button>
        </>
      }
    >
      <div data-testid={`${id}-form`} className="flex flex-col gap-3 p-5">
        <p data-testid={`${id}-text`} className="text-sm">
          {t('risk.snooze.body', { days: SNOOZE_DAYS })}
        </p>
        <Textarea
          testId={`${id}-note`}
          label={t('risk.snooze.note')}
          hint={t('risk.snooze.noteHint', { max: NOTE_MAX })}
          rows={3}
          value={note}
          error={tooLong ? t('risk.error.note') : undefined}
          onChange={(e) => {
            setNote(e.target.value)
            save.reset()
          }}
        />
        {save.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(save.error, { ...ERRORS, not_found: 'risk.error.gone' }))} />}
      </div>
    </Modal>
  )
}
