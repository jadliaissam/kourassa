// The live progress panel of a quiz (M3-T11): the class's students with
// their attempt (not started, answering with the answers given and the time
// left, submitted, scored), live over the staff channel, and extra time for
// one student on the spot (also once the quiz is closed, while their attempt
// runs). On the results screen (UX8-T04) a closed quiz shows it only while an
// attempt still runs (`hideIdle`). Spec: docs/specs/attempts.md (Live progress).
import { Link, useParams } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { useSocket, useSocketState } from '../realtime/socket-context'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { leaveProgress, progressKey, progressQuery, watchProgress, type ProgressRow, type ProgressState } from '../workspace/quiz-progress-api'
import { EXTENSION_MAX, QUIZ_ERRORS, setExtension, type Quiz } from '../workspace/quizzes-api'
import { numberOf } from '../workspace/questions-api'

const TONE: Record<ProgressState, 'neutral' | 'brand' | 'success' | 'warning'> = {
  not_started: 'neutral',
  in_progress: 'brand',
  submitted: 'success',
  grading: 'warning',
  scored: 'success',
}

/** `12:05` or `1:02:05`, in Latin digits. */
function clock(ms: number): string {
  const s = Math.max(0, Math.ceil(ms / 1000))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  return `${h > 0 ? `${h}:` : ''}${String(m).padStart(h > 0 ? 2 : 1, '0')}:${String(s % 60).padStart(2, '0')}`
}

export function QuizProgress({ classId, quiz, readOnly, hideIdle = false }: { classId: string; quiz: Quiz; readOnly: boolean; hideIdle?: boolean }) {
  const { t } = useI18n()
  const socket = useSocket()
  const qc = useQueryClient()
  const list = useQuery(progressQuery(classId, quiz.id))
  const { status } = useSocketState()
  // Attach on mount and again on each new connection (a new one has no channel), then read.
  useEffect(() => {
    if (status !== 'online') return
    watchProgress(socket, qc, quiz.id).catch(() => undefined)
  }, [status, socket, qc, quiz.id])
  useEffect(() => () => leaveProgress(socket), [socket, quiz.id])

  // The server's clock: its time when it answered plus the time since this
  // device received that answer. Not dataUpdatedAt: each pushed row merged in
  // moves it, while server_time stays the read's (the countdown froze).
  const offset = list.data ? Date.parse(list.data.server_time) - (list.data.received_at ?? list.dataUpdatedAt) : 0
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [])
  const serverNow = now + offset

  const counts = useMemo(() => {
    const c = { not_started: 0, in_progress: 0, done: 0 }
    for (const s of list.data?.students ?? []) {
      if (s.state === 'not_started') c.not_started++
      else if (s.state === 'in_progress') c.in_progress++
      else c.done++
    }
    return c
  }, [list.data])

  // A closed quiz keeps the panel only while someone is still answering (their extra time).
  if (hideIdle && list.data && counts.in_progress === 0) return null
  return (
    <section data-testid="quiz-progress" aria-labelledby="quiz-progress-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="quiz-progress-heading" className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="quiz-progress-title" data-testid="quiz-progress-title" className="text-base font-semibold">
          {t('progress.title')}
        </h2>
        <p data-testid="quiz-progress-counts" className="text-sm text-fg-muted">
          {t('progress.counts', { started: counts.in_progress, done: counts.done, waiting: counts.not_started })}
        </p>
      </div>
      {list.isPending ? (
        <SkeletonText testId="quiz-progress-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="quiz-progress-error" message={t(errorMessageKey(list.error))} />
      ) : list.data.students.length === 0 ? (
        <p data-testid="quiz-progress-empty" className="text-sm text-fg-muted">
          {t('progress.empty')}
        </p>
      ) : (
        <ul data-testid="quiz-progress-list" className="divide-y divide-border">
          {list.data.students.map((s) => (
            <Row key={s.member_id} classId={classId} quiz={quiz} row={s} serverNow={serverNow} readOnly={readOnly} />
          ))}
        </ul>
      )}
    </section>
  )
}

function Row({ classId, quiz, row, serverNow, readOnly }: { classId: string; quiz: Quiz; row: ProgressRow; serverNow: number; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const id = `quiz-progress-${row.member_id}`
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const [open, setOpen] = useState(false)
  const [minutes, setMinutes] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const left = row.deadline_at ? Date.parse(row.deadline_at) - serverNow : 0
  const running = row.state === 'in_progress' && left > 0
  // Extra time: while the quiz is open, or once closed for a student still answering.
  const extendable = !readOnly && (quiz.state === 'open' ? row.state !== 'submitted' && row.state !== 'grading' && row.state !== 'scored' : running)
  const parsed = numberOf(minutes)
  const added = parsed !== null && Number.isInteger(parsed) && parsed >= 1 && row.extension_minutes + parsed <= EXTENSION_MAX ? parsed : null
  const extend = useMutation({
    mutationFn: () => setExtension(qc, classId, quiz.id, row.member_id, row.extension_minutes + added!),
    onSuccess: async () => {
      setOpen(false)
      setMinutes('')
      toast.push({ kind: 'success', message: t('progress.extended', { name: row.name, minutes: added! }) })
      await qc.invalidateQueries({ queryKey: progressKey(quiz.id) })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (added !== null && !extend.isPending) extend.mutate()
  }
  useEffect(() => {
    if (open) input.current?.focus()
  }, [open])
  return (
    <li data-testid={id} className="flex flex-col gap-2 py-3">
      <div data-testid={`${id}-main`} className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span data-testid={`${id}-name`} dir="auto" className="min-w-0 flex-1 font-medium">
          {row.name}
        </span>
        <Badge testId={`${id}-state`} tone={TONE[row.state]}>
          {t(`progress.state.${row.state}`)}
        </Badge>
        {row.questions !== undefined && row.state === 'in_progress' && (
          <span data-testid={`${id}-answered`} className="text-sm tabular-nums text-fg-muted">
            {t('progress.answered', { answered: row.answered ?? 0, questions: row.questions })}
          </span>
        )}
        {row.state === 'in_progress' && (
          <span data-testid={`${id}-left`} dir="ltr" className={cn('min-w-[6ch] text-end font-mono text-sm tabular-nums', left <= 60_000 ? 'text-warning-fg' : 'text-fg-muted')}>
            {clock(left)}
          </span>
        )}
        {(row.state === 'submitted' || row.state === 'grading' || row.state === 'scored') && row.submitted_at && (
          <span data-testid={`${id}-submitted`} className="text-sm text-fg-muted">
            {fmt.time(row.submitted_at)}
          </span>
        )}
        {(row.state === 'grading' || row.state === 'scored' || row.state === 'submitted') && row.attempt_id && (
          <Link
            data-testid={`${id}-review`}
            to="/workspace/$orgId/classes/$classId/quizzes/$quizId/attempts/$attemptId"
            params={{ orgId, classId, quizId: quiz.id, attemptId: row.attempt_id }}
            className="text-sm font-medium text-accent hover:underline"
          >
            {row.state === 'grading' ? t('progress.grade') : t('progress.review')}
          </Link>
        )}
        {row.extension_minutes > 0 && (
          <span data-testid={`${id}-extension`} className="text-sm text-fg-muted">
            {t('progress.extension', { minutes: row.extension_minutes })}
          </span>
        )}
        {extendable && !open && (
          <Button testId={`${id}-extend`} variant="secondary" size="sm" onClick={() => setOpen(true)}>
            {t('progress.extend')}
          </Button>
        )}
      </div>
      {open && (
        <form data-testid={`${id}-extend-form`} noValidate onSubmit={submit} className="flex flex-wrap items-end gap-2">
          <div data-testid={`${id}-extend-presets`} className="flex gap-1">
            {[5, 10, 15].map((m) => (
              <Button key={m} testId={`${id}-extend-${m}`} variant="ghost" size="sm" onClick={() => setMinutes(String(m))}>
                {`+${fmt.number(m)}`}
              </Button>
            ))}
          </div>
          <Input
            ref={input}
            testId={`${id}-extend-minutes`}
            label={t('progress.extendMinutes')}
            inputMode="numeric"
            dir="ltr"
            maxLength={3}
            className="w-24"
            value={minutes}
            error={minutes && added === null ? t('progress.extendInvalid', { max: EXTENSION_MAX - row.extension_minutes }) : undefined}
            onChange={(e) => setMinutes(e.target.value)}
          />
          <Button testId={`${id}-extend-cancel`} variant="ghost" onClick={() => setOpen(false)}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${id}-extend-submit`} type="submit" disabled={added === null} loading={extend.isPending}>
            {t('progress.extendSubmit')}
          </Button>
          {extend.isError && <FormError testId={`${id}-extend-error`} message={t(errorMessageKey(extend.error, QUIZ_ERRORS))} />}
        </form>
      )}
    </li>
  )
}
