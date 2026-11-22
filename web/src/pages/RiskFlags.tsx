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
import { INTL_TAG } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { RISK_ERRORS as ERRORS, useLiftSnooze, useReasonTexts } from './risk-hooks'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Icon, type IconName } from '../ui/Icon'
import { Modal } from '../ui/Modal'
import { Textarea } from '../ui/Textarea'
import { Tooltip } from '../ui/Tooltip'
import { useToast } from '../ui/toast-context'
import { classKeys } from '../workspace/classes-api'
import { NOTE_MAX, riskKeys, snoozeFlag, SNOOZE_DAYS, type RiskFlag, type RiskRecord, type RiskRule, type RiskSnooze } from '../workspace/risk-api'

/** A record's text pieces, shared by the list items and the icon's accessible name. */
function useRecordParts() {
  const { t } = useI18n()
  const fmt = useFormat()
  return (r: RiskRecord) => ({
    when: fmt.dateTime(r.at, 'medium'),
    title: r.title && r.title.trim() !== '' ? r.title : t('risk.record.untitled'),
    value: r.value !== undefined ? t('risk.record.value', { value: fmt.decimal(r.value, 2) }) : undefined,
  })
}

/** Where a record's links lead (the student's page); the tooltip shows plain titles. */
type RecordLinks = { orgId: string; classId: string }

function RecordItem({ links, prefix, r, i }: { links?: RecordLinks; prefix: string; r: RiskRecord; i: number }) {
  const { t } = useI18n()
  const parts = useRecordParts()(r)
  const { when, title } = parts
  const id = `${prefix}-record-${i}`
  const link = (child: string) => {
    if (links && r.kind === 'lab' && r.id)
      return (
        <Link data-testid={`${id}-link`} to="/workspace/$orgId/classes/$classId/labs/$labId" params={{ ...links, labId: r.id }} className="font-medium hover:text-accent">
          {child}
        </Link>
      )
    if (links && r.kind === 'assignment' && r.id)
      return (
        <Link data-testid={`${id}-link`} to="/workspace/$orgId/classes/$classId/assignments/$assignmentId" params={{ ...links, assignmentId: r.id }} className="font-medium hover:text-accent">
          {child}
        </Link>
      )
    if (links && r.kind === 'column')
      return (
        <Link data-testid={`${id}-link`} to="/workspace/$orgId/classes/$classId" params={links} search={{ tab: 'grades' }} className="font-medium hover:text-accent">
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
            {parts.value !== undefined ? (
              <bdi data-testid={`${id}-value`} dir="ltr">
                {parts.value}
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
 * One icon per distinct reason of a rule (UX4-T08). The rule's main reason
 * keeps `…-flag-<rule>`; the others are `…-flag-<rule>-<reason>` (absences
 * "rate" is the low attendance, grades "drop" the fall). The data has no
 * severity: every live flag is one tone.
 */
const PRIMARY: Record<RiskRule, string> = { absences: 'count', deadlines: 'count', grades: 'under_pass', silence: 'days' }
const ICONS: Record<RiskRule, IconName> = { absences: 'calendar', deadlines: 'clock', grades: 'grades', silence: 'message' }
const REASON_ICONS: Record<string, IconName> = { rate: 'stats', drop: 'stats' }
/** The records the tooltip and the accessible name list before "+N autres". */
const RECORDS_SHOWN = 5

const reasonId = (rule: RiskRule, reason: string) => (reason === PRIMARY[rule] ? rule : `${rule}-${reason.replace('_', '-')}`)

/**
 * A flag in a list row: one small icon per reason, its text in a tooltip
 * (rule, the reason's sentence, and for the main reason the records behind it,
 * five at most) that opens on hover, focus and tap, and the same text as the
 * icon's accessible name. Snoozing is in the row menu; the records' links are
 * on the student's page.
 */
export function FlagIcons({ flag, prefix }: { flag: RiskFlag; prefix: string }) {
  const { t, locale } = useI18n()
  const reasonTexts = useReasonTexts()
  const recordParts = useRecordParts()
  const unit = new Intl.ListFormat(INTL_TAG[locale], { style: 'long', type: 'unit' })
  const rule = t(`risk.rule.${flag.rule}`)
  const kinds = flag.reasons.length > 0 ? flag.reasons : [PRIMARY[flag.rule]]
  const main = kinds.includes(PRIMARY[flag.rule]) ? PRIMARY[flag.rule] : kinds[0]!
  const recordText = (r: RiskRecord) => {
    const { when, title, value } = recordParts(r)
    switch (r.kind) {
      case 'session':
        return `${t('risk.record.session')} ${when}`
      case 'lab':
      case 'assignment':
        return `${title} ${t('risk.record.due', { date: when })}`
      case 'column':
        return [title, value, when].filter(Boolean).join(' ')
      case 'activity':
        return t('risk.record.activity', { date: when })
      default:
        return t('risk.record.joined', { date: when })
    }
  }
  return (
    <>
      {kinds.map((reason) => {
        const id = `${prefix}-flag-${reasonId(flag.rule, reason)}`
        const sentences = reasonTexts({ ...flag, reasons: [reason] })
        const shown = reason === main ? flag.records.slice(0, RECORDS_SHOWN) : []
        const more = reason === main ? flag.records.length - shown.length : 0
        const moreText = more > 0 ? t('risk.records.more', { count: more }) : ''
        const recordsLabel = shown.length > 0 ? t('risk.records.list', { title: t('risk.records'), items: unit.format([...shown.map(recordText), ...(moreText ? [moreText] : [])]) }) : ''
        const label = unit.format([rule, ...sentences, ...(recordsLabel ? [recordsLabel] : [])])
        return (
          <Tooltip
            key={reason}
            testId={id}
            label={label}
            triggerClassName="size-7 rounded-lg border border-warning/40 bg-warning-subtle text-warning-fg"
            content={
              <div data-testid={`${id}-text`} className="flex flex-col gap-1 text-start">
                <span data-testid={`${id}-rule`} className="font-semibold">
                  {rule}
                </span>
                <ul data-testid={`${id}-reasons`} className="flex flex-col gap-0.5">
                  {sentences.map((text, i) => (
                    <li key={i} data-testid={`${id}-reason-${i}`}>
                      {text}
                    </li>
                  ))}
                </ul>
                {shown.length > 0 && (
                  <>
                    <span data-testid={`${id}-records-title`} className="text-fg-muted">
                      {t('risk.records')}
                    </span>
                    <ul data-testid={`${id}-records`} className="flex flex-col gap-0.5">
                      {shown.map((r, i) => (
                        <RecordItem key={i} prefix={id} r={r} i={i} />
                      ))}
                    </ul>
                    {more > 0 && (
                      <span data-testid={`${id}-records-more`} className="text-fg-muted">
                        {moreText}
                      </span>
                    )}
                  </>
                )}
              </div>
            }
          >
            <Icon testId={`${id}-icon`} name={REASON_ICONS[reason] ?? ICONS[flag.rule]} size={16} />
          </Tooltip>
        )
      })}
    </>
  )
}

/** A live snooze in a list row: a muted, dashed icon (the dash is the non-colour cue) with the rule, the date and the note in its tooltip; "Réactiver" is in the row menu and on the student's page. */
export function SnoozedIcon({ snooze, prefix }: { snooze: RiskSnooze; prefix: string }) {
  const { t, locale } = useI18n()
  const fmt = useFormat()
  const id = `${prefix}-snoozed-${snooze.rule}`
  const title = t('risk.snoozed.badge', { rule: t(`risk.rule.${snooze.rule}`) })
  const until = t('risk.snoozed.until', { date: fmt.date(snooze.until, 'medium') })
  const unit = new Intl.ListFormat(INTL_TAG[locale], { style: 'long', type: 'unit' })
  return (
    <Tooltip
      testId={id}
      label={unit.format([title, until, ...(snooze.note ? [snooze.note] : [])])}
      triggerClassName="size-7 rounded-lg border border-dashed border-border-strong bg-surface-muted text-fg-muted"
      content={
        <div data-testid={`${id}-text`} className="flex flex-col gap-1 text-start">
          <span data-testid={`${id}-badge`} className="font-semibold">
            {title}
          </span>
          <span data-testid={`${id}-until`} className="text-fg-muted">
            {until}
          </span>
          {snooze.note && (
            <span data-testid={`${id}-note`} className="break-words">
              {snooze.note}
            </span>
          )}
        </div>
      }
    >
      <Icon testId={`${id}-icon`} name={ICONS[snooze.rule]} size={16} />
    </Tooltip>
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
        <RecordItem key={i} links={{ orgId, classId }} prefix={id} r={r} i={i} />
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
  const id = `${prefix}-snoozed-${snooze.rule}`
  const lift = useLiftSnooze(classId)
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
        <Button testId={`${id}-lift`} size="sm" variant="ghost" loading={lift.isPending} onClick={() => lift.mutate({ memberId, rule: snooze.rule })} aria-label={t('risk.lift.label', { rule: t(`risk.rule.${snooze.rule}`), name })}>
          {t('risk.lift.open')}
        </Button>
      )}
    </div>
  )
}

/** The snooze dialog (the student's page and the students list menu): an optional note (500 characters at most), 14 days. */
export function SnoozeDialog({ classId, memberId, name, rule, prefix, onClose }: { classId: string; memberId: string; name: string; rule: RiskRule; prefix: string; onClose: () => void }) {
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
