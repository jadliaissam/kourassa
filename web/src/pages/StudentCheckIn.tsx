import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useLocation, useNavigate, useParams } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useRef, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { Preferences } from '../app/Preferences'
import { meQuery } from '../auth/session'
import {
  cancelledSessionsQuery,
  checkIn,
  checkInError,
  CODE_PATTERN,
  dropTicket,
  myAttendanceQuery,
  mySessionsQuery,
  normalizeCode,
  parseCheckInUrl,
  peekTicket,
  requestTicket,
  type CheckIn,
  type Credential,
  type MyAbsence,
  type MySession,
} from '../auth/student-attendance-api'
import { useDialog } from '../ui/useDialog'
import { useFieldErrors } from '../ui/useFieldErrors'
import type { MessageKey } from '../i18n/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { AuthLayout } from '../layouts/AuthLayout'
import { useSocket } from '../realtime/socket-context'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'

// The student's check-in (M1-T13): the QR deep link's page (/c/<session>#t=),
// the class page's attendance section with the scanner and the typed code,
// and the full-screen confirmation. Spec: docs/specs/attendance.md.

// The scanner (camera + decoder) is a lazy chunk (ROADMAP 2.7).
const QrScanner = lazy(() => import('../ui/QrScanner'))

/** Full screen, green (present) or orange (late), until the student dismisses it. */
export function CheckInConfirmation({ result, onDismiss }: { result: CheckIn; onDismiss: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  // Cancelled since (H-T01s): the record counts nowhere, the screen says only that.
  const cancelled = Boolean(useQuery(cancelledSessionsQuery(result.class_id)).data?.some((s) => s.id === result.session_id))
  const late = !cancelled && result.status === 'late'
  // The professor already set the record (absent, excused): it stands.
  const set = cancelled || result.status === 'absent' || result.status === 'excused'
  const ok = useRef<HTMLButtonElement>(null)
  // A native modal <dialog> (the page behind is inert, Esc dismisses it).
  const { ref } = useDialog(true, onDismiss)
  useEffect(() => ok.current?.focus(), [])
  return (
    <dialog
      ref={ref}
      data-testid="checkin-confirmation"
      data-status={cancelled ? 'cancelled' : result.status}
      role="alertdialog"
      aria-labelledby="checkin-confirmation-title"
      aria-describedby="checkin-confirmation-details"
      className={`m-0 h-dvh max-h-none w-screen max-w-none animate-fade-in flex-col items-center justify-center gap-6 p-6 text-center open:flex motion-reduce:animate-none ${
        set ? 'bg-surface-muted text-fg' : late ? 'bg-warning-subtle text-warning-fg' : 'bg-success-subtle text-success-fg'
      }`}
    >
      <span
        data-testid="checkin-confirmation-icon-wrap"
        className={`grid size-28 animate-success-pop place-items-center rounded-full motion-reduce:animate-none ${
          set ? 'bg-fg-muted text-surface' : late ? 'bg-warning-fg text-warning-subtle' : 'bg-success-fg text-success-subtle'
        }`}
      >
        <Icon testId="checkin-confirmation-icon" name={set ? 'calendar' : late ? 'clock' : 'check'} className="size-14" />
      </span>
      <h1 data-testid="checkin-confirmation-title" id="checkin-confirmation-title" className="text-3xl font-semibold">
        {cancelled ? t('checkIn.cancelled') : set ? t('checkIn.setByProfessor', { status: t(`checkIn.status.${result.status}`) }) : late ? t('checkIn.doneLate') : t('checkIn.donePresent')}
      </h1>
      <div data-testid="checkin-confirmation-details" className="flex flex-col gap-1 text-lg">
        <p data-testid="checkin-confirmation-class" className="font-semibold">
          {result.class_title}
        </p>
        {result.group_name && (
          <p data-testid="checkin-confirmation-group">{result.group_name}</p>
        )}
        {!cancelled && (
          <>
            <p data-testid="checkin-confirmation-time" className="font-mono text-4xl font-semibold tabular-nums" dir="ltr">
              {result.checked_in_at ? fmt.time(result.checked_in_at) : ''}
            </p>
            <p data-testid="checkin-confirmation-date" className="text-sm">
              {result.checked_in_at ? fmt.date(result.checked_in_at, 'long') : ''}
            </p>
          </>
        )}
      </div>
      <Button testId="checkin-confirmation-dismiss" ref={ok} variant="secondary" className="min-w-40" onClick={onDismiss}>
        {t('checkIn.dismiss')}
      </Button>
    </dialog>
  )
}

/** A failed check-in: the message, the wait when throttled, and "try again" when offline. */
function CheckInFailure({ testId, error, onRetry }: { testId: string; error: unknown; onRetry?: () => void }) {
  const { t } = useI18n()
  const e = checkInError(error)
  return (
    <div data-testid={testId} className="flex flex-col gap-2">
      <FormError testId={`${testId}-message`} message={e.wait ? t(e.key, { seconds: e.wait }) : t(e.key)} />
      {e.offline && onRetry && (
        <Button testId={`${testId}-retry`} variant="secondary" onClick={onRetry}>
          {t('checkIn.retry')}
        </Button>
      )}
    </div>
  )
}

/**
 * /c/<session>#t=<token>: where the projector's QR code leads. A signed-in
 * student checks in at once. Signed out, the token becomes a 3-minute ticket
 * kept in this tab, and the login comes back here to redeem it. The token
 * leaves the address bar at once.
 */
export function CheckInPage() {
  const { t } = useI18n()
  const { sessionId } = useParams({ from: '/c/$sessionId' })
  const me = useQuery(meQuery)
  const hash = useLocation({ select: (l) => l.hash })
  const navigate = useNavigate()
  const [token] = useState(() => /^t=([A-Za-z0-9_-]{16})$/.exec(hash)?.[1] ?? null)
  // The token leaves the address bar (and the history) at once.
  useEffect(() => {
    if (hash) void navigate({ to: '/c/$sessionId', params: { sessionId }, replace: true })
  }, [hash, navigate, sessionId])

  let body
  if (me.isPending) body = <SkeletonText testId="checkin-loading" lines={3} />
  else if (me.isError && me.data === undefined) body = <FormError testId="checkin-me-error" message={t(errorMessageKey(me.error))} />
  else if (!me.data) body = <SignedOut sessionId={sessionId} token={token} />
  else if (me.data.kind !== 'student')
    body = (
      <p data-testid="checkin-not-student" role="status" className="rounded-lg bg-brand-subtle px-3 py-2 text-sm text-accent">
        {t('checkIn.notStudent')}
      </p>
    )
  else body = <SignedIn sessionId={sessionId} token={token} />

  return (
    <AuthLayout testId="checkin" title={t('checkIn.title')} footer={<Preferences testId="checkin-prefs" />}>
      {body}
    </AuthLayout>
  )
}

/** Signed out: the token is checked now and kept as a ticket, then the login. */
function SignedOut({ sessionId, token }: { sessionId: string; token: string | null }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const returnTo = `/c/${sessionId}`
  const ticket = useMutation({
    mutationFn: () => requestTicket(sessionId, token!),
    onSuccess: () => void navigate({ to: '/login', search: { returnTo } }),
  })
  const started = useRef(false)
  useEffect(() => {
    if (token && !started.current) {
      started.current = true
      ticket.mutate()
    }
  }, [token, ticket])
  if (!token) {
    return (
      <div data-testid="checkin-signed-out" className="flex flex-col gap-3">
        <p data-testid="checkin-scan-again" className="text-sm text-fg-muted">
          {t('checkIn.scanAgain')}
        </p>
        <Link data-testid="checkin-login" to="/login" search={{ returnTo }} className={buttonClasses('primary', 'md')}>
          {t('checkIn.login')}
        </Link>
      </div>
    )
  }
  if (ticket.isError) return <CheckInFailure testId="checkin-error" error={ticket.error} onRetry={() => ticket.mutate()} />
  return (
    <p data-testid="checkin-redirecting" role="status" className="text-center text-sm text-fg-muted">
      {t('checkIn.toLogin')}
    </p>
  )
}

/** Signed in as a student: the token (or the ticket kept before the login) checks in once. */
function SignedIn({ sessionId, token }: { sessionId: string; token: string | null }) {
  const { t } = useI18n()
  const socket = useSocket()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [credential] = useState<Credential | null>(() => {
    if (token) return { token }
    const ticket = peekTicket(sessionId)
    return ticket ? { ticket } : null
  })
  const run = useMutation({
    mutationFn: () => checkIn(socket, qc, sessionId, credential!),
    onSettled: (_data, err) => {
      // A ticket serves once, unless the network lost the answer.
      if (!err || checkInError(err).offline !== true) dropTicket(sessionId)
    },
  })
  const started = useRef(false)
  useEffect(() => {
    if (credential && !started.current) {
      started.current = true
      run.mutate()
    }
  }, [credential, run])

  if (run.data) {
    return (
      <CheckInConfirmation
        result={run.data}
        onDismiss={() => void navigate({ to: '/home/classes/$classId', params: { classId: run.data.class_id }, search: { tab: 'attendance' } })}
      />
    )
  }
  if (!credential) {
    return (
      <div data-testid="checkin-no-code" className="flex flex-col gap-3">
        <p data-testid="checkin-no-code-hint" className="text-sm text-fg-muted">
          {t('checkIn.scanAgainSignedIn')}
        </p>
        <Link data-testid="checkin-home" to="/home" className={buttonClasses('primary', 'md')}>
          {t('checkIn.myClasses')}
        </Link>
      </div>
    )
  }
  if (run.isError) {
    return (
      <div data-testid="checkin-failed" className="flex flex-col gap-3">
        <CheckInFailure testId="checkin-error" error={run.error} onRetry={() => run.mutate()} />
        <Link data-testid="checkin-failed-home" to="/home" className="text-center text-sm text-accent hover:text-fg">
          {t('checkIn.myClasses')}
        </Link>
      </div>
    )
  }
  return (
    <p data-testid="checkin-running" role="status" className="text-center text-sm text-fg-muted">
      {t('checkIn.running')}
    </p>
  )
}

/**
 * The class page's attendance section: the open sessions of the student's
 * groups, each with "Check in" until the student has a record. Live through
 * attendance.session (a session opens or closes).
 */
export function StudentAttendance({ classId }: { classId: string }) {
  const { t } = useI18n()
  const sessions = useQuery(mySessionsQuery(classId))
  // Those this page listed and the professor then cancelled (H-T01s): said, never why.
  const cancelled = (useQuery(cancelledSessionsQuery(classId)).data ?? []).filter((s) => s.group_name !== null)
  // Here, outside the list: the confirmation stays until dismissed even when
  // the session closes or the list refetches.
  const [result, setResult] = useState<CheckIn | null>(null)
  const top = useRef<HTMLDivElement>(null)
  let body
  if (sessions.data === undefined) {
    body = sessions.isError ? (
      <FormError testId="student-attendance-error" message={t(errorMessageKey(sessions.error))} />
    ) : (
      <SkeletonText testId="student-attendance-loading" lines={2} />
    )
  } else if (sessions.data.length === 0 && cancelled.length === 0) {
    body = (
      <p data-testid="student-attendance-none" className="flex flex-col items-center gap-3 py-6 text-center text-sm text-fg-muted">
        <span data-testid="student-attendance-none-icon-wrap" className="grid size-12 place-items-center rounded-full bg-brand-subtle text-accent">
          <Icon testId="student-attendance-none-icon" name="calendar" />
        </span>
        {t('checkIn.noSession')}
      </p>
    )
  } else if (sessions.data.length > 0) {
    body = (
      <ul data-testid="student-attendance-sessions" className="flex flex-col gap-3">
        {sessions.data.map((s) => (
          <SessionCard key={s.id} session={s} onDone={setResult} />
        ))}
      </ul>
    )
  }
  return (
    <div data-testid="student-attendance" ref={top} tabIndex={-1} className="flex flex-col gap-3 outline-none">
      <AbsenceCount classId={classId} />
      {cancelled.map((s) => (
        <p key={s.id} data-testid={`student-attendance-cancelled-${s.id}`} role="status" className="rounded-xl border border-border bg-surface-muted p-3 text-sm">
          <span data-testid={`student-attendance-cancelled-${s.id}-group`} className="font-medium">
            {s.group_name || t('attendance.wholeClass')}
          </span>
          {' · '}
          <span data-testid={`student-attendance-cancelled-${s.id}-text`} className="text-fg-muted">
            {t('checkIn.cancelled')}
          </span>
        </p>
      ))}
      {body}
      {result && (
        <CheckInConfirmation
          result={result}
          onDismiss={() => {
            setResult(null)
            top.current?.focus()
          }}
        />
      )}
    </div>
  )
}

/**
 * The student's unexcused absences against the class's limit (M7-T07):
 * plain below the warning, a warning one absence before the limit, stronger
 * at or over it. Nothing when the class has no limit.
 */
function AbsenceCount({ classId }: { classId: string }) {
  const { t } = useI18n()
  const absence = useQuery({ ...myAttendanceQuery(classId), select: (d) => d.absence }).data
  if (!absence) return null
  const level = absenceLevel(absence)
  return (
    <div
      data-testid="student-absence"
      data-level={level}
      className={cn(
        'flex flex-col gap-0.5 rounded-lg px-3 py-2 text-sm',
        level === 'limit' ? 'bg-danger-subtle text-danger-fg' : level === 'warning' ? 'bg-warning-subtle text-warning-fg' : 'bg-surface-muted text-fg',
      )}
    >
      <p data-testid="student-absence-count" className="font-medium tabular-nums">
        {t('studentAbsence.count', { count: absence.count, limit: absence.limit })}
      </p>
      {level !== 'ok' && (
        <p data-testid="student-absence-note" role="status">
          {t(level === 'limit' ? 'studentAbsence.atLimit' : 'studentAbsence.nearLimit')}
        </p>
      )}
    </div>
  )
}

/** ok below the warning; warning at limit − 1 (when the limit is 2 or more); limit at or over it. */
function absenceLevel({ count, limit }: MyAbsence): 'ok' | 'warning' | 'limit' {
  if (count >= limit) return 'limit'
  if (limit >= 2 && count >= limit - 1) return 'warning'
  return 'ok'
}

const STATUS_TONE = { present: 'success', late: 'warning', excused: 'brand', absent: 'danger' } as const

function SessionCard({ session: s, onDone }: { session: MySession; onDone: (r: CheckIn) => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const [open, setOpen] = useState(false)
  const id = `student-attendance-session-${s.id}`
  return (
    <li data-testid={id} className="flex animate-step-in flex-col gap-3 rounded-xl border border-border bg-surface-muted p-3 motion-reduce:animate-none">
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center justify-between gap-2">
        <div data-testid={`${id}-info`} className="flex flex-col">
          <span data-testid={`${id}-group`} className="font-medium">
            {s.group_name || t('attendance.wholeClass')}
          </span>
          <span data-testid={`${id}-until`} className="text-sm text-fg-muted">
            {t('checkIn.openUntil', { time: fmt.time(s.ends_at) })}
          </span>
        </div>
        {s.check_in ? (
          <Badge testId={`${id}-status`} tone={STATUS_TONE[s.check_in.status]}>
            {s.check_in.checked_in_at
              ? t('checkIn.recordAt', { status: t(`checkIn.status.${s.check_in.status}`), time: fmt.time(s.check_in.checked_in_at) })
              : t(`checkIn.status.${s.check_in.status}`)}
          </Badge>
        ) : (
          !open && (
            <Button testId={`${id}-check-in`} onClick={() => setOpen(true)}>
              <Icon testId={`${id}-check-in-icon`} name="scan" className="size-4" />
              {t('checkIn.action')}
            </Button>
          )
        )}
      </div>
      {!s.check_in && open && <CheckInPanel testId={`${id}-panel`} sessionId={s.id} onCancel={() => setOpen(false)} onDone={onDone} />}
    </li>
  )
}

/** The scanner (on demand: it asks for the camera) and the typed code, for one session. */
const CODE_FIELDS = ['code'] as const
const checkCode = (_: 'code', value: string): MessageKey | undefined => (CODE_PATTERN.test(normalizeCode(value)) ? undefined : 'checkIn.error.codeFormat')

function CheckInPanel({ testId, sessionId, onCancel, onDone }: { testId: string; sessionId: string; onCancel: () => void; onDone: (r: CheckIn) => void }) {
  const { t } = useI18n()
  const socket = useSocket()
  const qc = useQueryClient()
  const [scanning, setScanning] = useState(false)
  const [noCamera, setNoCamera] = useState(false)
  const [foreign, setForeign] = useState(false)
  const [value, setValue] = useState('')
  const run = useMutation({
    mutationFn: ({ session, credential }: { session: string; credential: Credential }) => checkIn(socket, qc, session, credential),
    onSuccess: (data) => {
      setScanning(false)
      onDone(data)
    },
  })
  const busy = useRef(false)
  const last = useRef<{ session: string; credential: Credential } | null>(null)
  const submit = (session: string, credential: Credential) => {
    if (busy.current) return
    busy.current = true
    last.current = { session, credential }
    run.mutate({ session, credential }, { onSettled: () => (busy.current = false) })
  }
  const code = normalizeCode(value)
  // Checked when the field is left and on submit; the button stays enabled.
  const fields = useFieldErrors(value, CODE_FIELDS, checkCode)
  const codeError = fields.error('code')
  const onCode = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (fields.submit(e.currentTarget)) submit(sessionId, { code })
  }
  const onScan = (text: string) => {
    const link = parseCheckInUrl(text)
    if (!link || link.sessionId !== sessionId) {
      setForeign(true)
      return
    }
    setForeign(false)
    // A failed scan stays failed until the code on the screen changes.
    if (run.isError && last.current && 'token' in last.current.credential && last.current.credential.token === link.token) return
    submit(link.sessionId, { token: link.token })
  }

  return (
    <div data-testid={testId} className="flex flex-col gap-4">
      {scanning ? (
        <div data-testid={`${testId}-scanner`} className="mx-auto flex w-full max-w-xs flex-col gap-2">
          <Suspense fallback={<SkeletonText testId={`${testId}-scanner-loading`} lines={4} />}>
            <QrScanner
              testId={`${testId}-camera`}
              label={t('checkIn.cameraLabel')}
              onScan={onScan}
              onUnavailable={() => {
                setScanning(false)
                setNoCamera(true)
              }}
            />
          </Suspense>
          <p data-testid={`${testId}-scanner-hint`} role="status" className="text-center text-sm text-fg-muted">
            {foreign ? t('checkIn.foreignQr') : t('checkIn.scanHint')}
          </p>
          <Button testId={`${testId}-scanner-stop`} variant="ghost" onClick={() => setScanning(false)}>
            {t('checkIn.stopScan')}
          </Button>
        </div>
      ) : (
        <Button testId={`${testId}-scan`} variant="secondary" onClick={() => setScanning(true)}>
          <Icon testId={`${testId}-scan-icon`} name="scan" className="size-4" />
          {t('checkIn.scan')}
        </Button>
      )}
      {noCamera && (
        <p data-testid={`${testId}-no-camera`} role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
          {t('checkIn.noCamera')}
        </p>
      )}
      <form data-testid={`${testId}-code-form`} noValidate onSubmit={onCode} className="flex flex-col gap-3">
        <Input
          testId={`${testId}-code`}
          label={t('checkIn.codeLabel')}
          hint={t('checkIn.codeHint')}
          error={codeError && t(codeError)}
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
          inputMode="text"
          maxLength={9}
          dir="ltr"
          className="font-mono tracking-[0.3em] uppercase"
          value={value}
          onChange={(e) => {
            setValue(e.target.value)
            fields.input(e.target.value)
          }}
          onBlur={() => fields.blur('code', value.trim().length > 0)}
        />
        {run.isError && (
          <CheckInFailure
            testId={`${testId}-error`}
            error={run.error}
            onRetry={() => last.current && submit(last.current.session, last.current.credential)}
          />
        )}
        <div data-testid={`${testId}-actions`} className="flex flex-wrap justify-end gap-2">
          <Button testId={`${testId}-cancel`} variant="ghost" onClick={onCancel}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${testId}-submit`} type="submit" loading={run.isPending}>
            {t('checkIn.submit')}
          </Button>
        </div>
      </form>
    </div>
  )
}
