import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { FormError } from '../admin/period-ui'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { IconButton } from '../ui/IconButton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { addMark, deleteMark } from '../workspace/participation-api'
import { correctRecord, markPresent, sessionError, type RecordStatus, type RosterRow } from '../workspace/attendance-api'

// The one-student-at-a-time mode of the live session (UX5-T03; the phone
// remote's): the professor steps through the list as filtered and searched,
// sets the shown student's attendance (a "present" for a student without a
// record in an open session is the quick mark; every other change is a
// correction with a reason) and gives or takes a participation point. The
// same routes as the list's row, `PUT …/records/{member}`, `POST …/mark` and
// the participation marks (M1-T16).

const STATUSES: RecordStatus[] = ['present', 'late', 'absent', 'excused']
const TONE = { present: 'success', late: 'warning', excused: 'brand', absent: 'danger' } as const
const PRESETS = ['late', 'left', 'proof', 'error', 'absent'] as const
const REASON_MAX = 500
const ERRORS: Record<string, MessageKey> = {
  invalid_reason: 'correction.error.reason',
  invalid_member: 'live.error.notExpected',
  class_read_only: 'class.error.readOnly',
  session_not_open: 'attendance.error.notOpen',
  session_cancelled: 'attendance.error.cancelled',
}

interface LiveStepperProps {
  classId: string
  sessionId: string
  /** The students in the order and filter of the list. */
  rows: RosterRow[]
  /** The position in `rows` (clamped here: a row that leaves the filter moves the next one in). */
  index: number
  onIndexChange: (index: number) => void
  /** The session is open (a quick "present" is possible). */
  open: boolean
  /** Writes are refused (read-only class, impersonation) or the session has not started. */
  locked: boolean
  /** `+plus −minus` and the net, by member. */
  totals: Map<string, { plus: number; minus: number }>
  counts: { present: number; late: number; excused: number; missing: number }
}

export function LiveStepper({ classId, sessionId, rows, index, onIndexChange, open, locked, totals, counts }: LiveStepperProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [pending, setPending] = useState<RecordStatus | null>(null)
  const [reason, setReason] = useState('')
  const [error, setError] = useState<string | null>(null)
  const at = Math.min(index, rows.length - 1)
  const m = rows[at]
  const reset = () => {
    setPending(null)
    setReason('')
    setError(null)
  }
  const go = (to: number) => {
    reset()
    onIndexChange(to)
  }
  const fail = (err: unknown) => setError(t((isApiError(err) && ERRORS[err.code]) || sessionError(err)?.key || errorMessageKey(err)))
  const mark = useMutation({
    mutationFn: (memberId: string) => markPresent(qc, classId, sessionId, memberId),
    onError: fail,
  })
  const correct = useMutation({
    mutationFn: (v: { memberId: string; status: RecordStatus; reason: string }) => correctRecord(qc, classId, sessionId, v.memberId, v.status, v.reason),
    onSuccess: (_r, v) => {
      reset()
      toast.push({ kind: 'success', message: t('correction.saved', { name: m?.name ?? '', status: t(`checkIn.status.${v.status}`) }) })
    },
    onError: fail,
  })
  const point = useMutation({
    mutationFn: (v: { memberId: string; value: 1 | -1 }) => addMark(qc, classId, { member_id: v.memberId, value: v.value, session_id: sessionId }),
    onSuccess: (mk) =>
      toast.push({
        kind: 'success',
        message: t('participation.added', { mark: `⁦${mk.value === 1 ? '+1' : '−1'}⁩`, name: m?.name ?? '', tag: '' }),
        action: {
          label: t('participation.undo'),
          onClick: () => void deleteMark(qc, classId, mk.id).then(() => toast.push({ kind: 'info', message: t('participation.undone') }), (e: unknown) => toast.push({ kind: 'error', message: t(errorMessageKey(e)) })),
        },
      }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
  })

  if (!m) {
    return (
      <p data-testid="live-step-empty" className="py-8 text-center text-body-sm text-fg-muted">
        {t('live.noMatch')}
      </p>
    )
  }
  const id = 'live-step'
  const tot = totals.get(m.member_id)
  const net = tot ? tot.plus - tot.minus : 0
  const netText = `${net > 0 ? '+' : net < 0 ? '−' : ''}${fmt.number(Math.abs(net))}`
  const busy = mark.isPending || correct.isPending

  const choose = (s: RecordStatus) => {
    setError(null)
    if (s === m.status) return
    // A student without a record in an open session: "present" is the quick mark, no reason.
    if (s === 'present' && m.status === null && open) {
      mark.mutate(m.member_id)
      return
    }
    setPending(s)
  }
  const submit = () => {
    if (!pending) return
    if (reason.trim().length === 0) {
      setError(t('correction.error.reason'))
      return
    }
    correct.mutate({ memberId: m.member_id, status: pending, reason: reason.trim() })
  }

  return (
    <section data-testid={id} aria-label={t('live.step.points')} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-4">
      <div data-testid={`${id}-nav`} className="flex items-center justify-between gap-2">
        <IconButton testId={`${id}-prev`} label={t('live.step.prev')} icon="chevronLeft" mirror variant="secondary" disabled={at <= 0} onClick={() => go(at - 1)} />
        <p data-testid={`${id}-position`} className="text-body-sm text-fg-muted tabular-nums">
          {t('live.step.position', { n: fmt.number(at + 1), total: fmt.number(rows.length) })}
        </p>
        <IconButton testId={`${id}-next`} label={t('live.step.next')} icon="chevronRight" mirror variant="secondary" disabled={at >= rows.length - 1} onClick={() => go(at + 1)} />
      </div>

      <div data-testid={`${id}-student`} className="flex flex-col items-center gap-2 text-center">
        <Avatar testId={`${id}-avatar`} name={m.name} toneKey={m.member_id} size={72} />
        <h2 data-testid={`${id}-name`} className="font-display text-title-2">
          {m.name}
        </h2>
        <div data-testid={`${id}-facts`} className="flex flex-wrap items-center justify-center gap-2">
          {m.status ? (
            <Badge testId={`${id}-status`} tone={TONE[m.status]}>
              {t(`checkIn.status.${m.status}`)}
              {m.checked_in_at && ` · ${fmt.time(m.checked_in_at)}`}
            </Badge>
          ) : (
            <Badge testId={`${id}-status`} tone="neutral">
              {t('live.notYet')}
            </Badge>
          )}
          <Badge testId={`${id}-net`} tone={net > 0 ? 'success' : net < 0 ? 'danger' : 'neutral'}>
            <bdi data-testid={`${id}-net-text`} dir="ltr">
              {t('live.step.net', { net: netText })}
            </bdi>
          </Badge>
        </div>
      </div>

      {locked ? (
        <p data-testid={`${id}-locked`} role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-center text-body-sm text-fg-muted">
          {t('class.error.readOnly')}
        </p>
      ) : (
        <>
          <div data-testid={`${id}-statuses`} role="group" aria-label={t('live.step.statuses')} className="grid grid-cols-2 gap-2">
            {STATUSES.map((s) => (
              <Button
                key={s}
                testId={`${id}-set-${s}`}
                variant={m.status === s ? 'dark' : 'secondary'}
                aria-pressed={m.status === s}
                loading={mark.isPending && s === 'present'}
                disabled={busy || (m.status === s)}
                onClick={() => choose(s)}
                className="min-h-11"
              >
                {t(`checkIn.status.${s}`)}
              </Button>
            ))}
          </div>
          {pending && (
            <div data-testid={`${id}-reason-panel`} className="flex flex-col gap-3 rounded-xl bg-surface-muted p-3">
              <p data-testid={`${id}-reason-title`} className="text-body-sm font-semibold">
                {t('live.step.reasonTitle', { status: t(`checkIn.status.${pending}`) })}
              </p>
              <div data-testid={`${id}-presets`} role="group" aria-label={t('live.step.reasons')} className="flex flex-wrap gap-2">
                {PRESETS.map((p) => (
                  <Button key={p} testId={`${id}-preset-${p}`} size="sm" variant="secondary" onClick={() => setReason(t(`live.step.reason.${p}`))}>
                    {t(`live.step.reason.${p}`)}
                  </Button>
                ))}
              </div>
              <Textarea testId={`${id}-reason`} label={t('correction.reason')} maxLength={REASON_MAX} rows={2} required value={reason} onChange={(e) => setReason(e.target.value)} />
              <div data-testid={`${id}-reason-actions`} className="flex justify-end gap-2">
                <Button testId={`${id}-reason-cancel`} variant="ghost" onClick={reset}>
                  {t('common.cancel')}
                </Button>
                <Button testId={`${id}-reason-save`} loading={correct.isPending} onClick={submit}>
                  {t('correction.submit')}
                </Button>
              </div>
            </div>
          )}
          {error && <FormError testId={`${id}-error`} message={error} />}
          <div data-testid={`${id}-points`} className="grid grid-cols-2 gap-2">
            <Button testId={`${id}-minus`} variant="danger-outline" aria-label={t('live.step.minus', { name: m.name })} disabled={point.isPending} onClick={() => point.mutate({ memberId: m.member_id, value: -1 })} className="min-h-11">
              <bdi data-testid={`${id}-minus-text`} dir="ltr">
                −1
              </bdi>
            </Button>
            <Button testId={`${id}-plus`} variant="soft" aria-label={t('live.step.plus', { name: m.name })} disabled={point.isPending} onClick={() => point.mutate({ memberId: m.member_id, value: 1 })} className="min-h-11">
              <bdi data-testid={`${id}-plus-text`} dir="ltr">
                +1
              </bdi>
            </Button>
          </div>
        </>
      )}
      <p data-testid={`${id}-counts`} className="text-center text-caption text-fg-muted">
        {t('attendance.live.counts', { present: fmt.number(counts.present), late: fmt.number(counts.late) })} · {t('attendance.live.missing', { count: fmt.number(counts.missing) })}
      </p>
    </section>
  )
}
