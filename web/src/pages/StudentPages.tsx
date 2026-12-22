import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { Preferences } from '../app/Preferences'
import GoogleSignIn from '../auth/GoogleSignIn'
import { homePath, meQuery, safeReturnTo } from '../auth/session'
import { joinClass } from '../auth/student-classes-api'
import { joinClassQuery, resendCode, signup, verifyCode, verifyLink, type JoinClass } from '../auth/student-api'
import { hasNameErrors, nameErrors } from '../auth/name-errors'
import { EMPTY_NAME_PARTS, namePartsBody, type NameParts } from '../auth/name-parts'
import { NameFields } from '../auth/NameFields'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { AuthLayout } from '../layouts/AuthLayout'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Input } from '../ui/Input'
import { MediaImage } from '../ui/MediaImage'
import { PasswordInput } from '../ui/PasswordInput'
import { SkeletonText } from '../ui/Skeleton'
import { useFieldErrors } from '../ui/useFieldErrors'
import { MIN_PASSWORD } from '../workspace/password'

// Student accounts (M1-T04a): the join page's start, signup from a join code
// and the email verification (code or link); the join itself (M1-T05).
// Spec: docs/specs/auth.md.

const joinRoute = getRouteApi('/join')
const signupRoute = getRouteApi('/signup')
const verifyRoute = getRouteApi('/verify-email')

function Notice({ testId, tone, children }: { testId: string; tone: 'ok' | 'error' | 'info'; children: string }) {
  const cls = {
    ok: 'bg-success-subtle text-success-fg',
    error: 'bg-danger-subtle text-danger-fg',
    info: 'bg-brand-subtle text-accent',
  }[tone]
  return (
    <p data-testid={testId} role={tone === 'error' ? 'alert' : 'status'} className={`animate-step-in rounded-lg px-3 py-2 text-sm motion-reduce:animate-none ${cls}`}>
      {children}
    </p>
  )
}

/** The class a join code opens: title, professor, institution, with the institution's logo and the banner. */
function ClassCard({ testId, code, cls }: { testId: string; code: string; cls: JoinClass }) {
  const { t } = useI18n()
  const { queryKey } = joinClassQuery(code)
  return (
    <div data-testid={testId} className="flex flex-col gap-3 rounded-xl border border-border bg-surface-muted px-4 py-3">
      <MediaImage testId={`${testId}-banner`} url={cls.banner_url} queryKey={queryKey} banner className="rounded-lg" />
      <div data-testid={`${testId}-row`} className="flex items-center gap-3">
        <MediaImage testId={`${testId}-logo`} url={cls.org_logo_url} queryKey={queryKey} className="size-10" />
        <div data-testid={`${testId}-text`} className="min-w-0">
          <p data-testid={`${testId}-title`} className="font-semibold">
            {cls.class_title}
          </p>
          <p data-testid={`${testId}-meta`} className="text-sm text-fg-muted">
            {t('student.classBy', { professor: cls.professor_name, org: cls.org_name })}
          </p>
        </div>
      </div>
    </div>
  )
}

/**
 * /join?code=: where the class's QR code and link lead. Anonymous: the class
 * and "create an account" / "log in", both coming back here. An unverified
 * student is asked to verify; a verified one confirms and joins (pending, or
 * active when the class approves automatically). Without a code: a field to
 * type one.
 */
export function JoinPage() {
  const { t } = useI18n()
  const { code } = joinRoute.useSearch()
  const me = useQuery(meQuery).data
  const cls = useQuery({ ...joinClassQuery(code ?? ''), enabled: Boolean(code) })
  const back = code ? `/join?code=${code}` : '/join'
  return (
    <AuthLayout testId="join" title={t('join.title')} subtitle={code ? undefined : t('join.noCode')} footer={<Preferences testId="join-prefs" />}>
      {!code && <CodeForm />}
      {code && (
        <p data-testid="join-code" dir="ltr" className="text-center font-mono text-3xl font-semibold tracking-[0.3em] text-accent">
          {code}
        </p>
      )}
      {code && cls.isPending && <SkeletonText testId="join-loading" lines={2} />}
      {code && cls.isError && (
        <Notice testId="join-invalid" tone="error">
          {t(isApiError(cls.error) && cls.error.code === 'invalid_code' ? 'student.invalidCode' : errorMessageKey(cls.error))}
        </Notice>
      )}
      {cls.data && <ClassCard testId="join-class" code={code!} cls={cls.data} />}
      {cls.data && !me && (
        <div data-testid="join-actions" className="flex flex-col gap-2">
          <Link data-testid="join-signup" to="/signup" search={{ code }} className={buttonClasses('primary', 'md')}>
            {t('student.createAccount')}
          </Link>
          <Link data-testid="join-login" to="/login" search={{ returnTo: back }} className="text-center text-sm text-accent hover:text-fg">
            {t('student.haveAccount')}
          </Link>
          <GoogleSignIn testId="join-google" returnTo={back} joinCode={code} />
        </div>
      )}
      {cls.data && me && me.kind !== 'student' && (
        <Notice testId="join-not-student" tone="info">
          {t('join.notStudent')}
        </Notice>
      )}
      {cls.data && me && me.kind === 'student' && !me.email_verified && (
        <Link data-testid="join-verify" to="/verify-email" search={{ returnTo: back }} className="text-center text-sm font-medium text-accent hover:text-fg">
          {t('student.verifyFirst')}
        </Link>
      )}
      {cls.data && code && me?.kind === 'student' && me.email_verified && <JoinConfirm code={code} professor={cls.data.professor_name} />}
    </AuthLayout>
  )
}

const JOIN_ERRORS: Record<string, MessageKey> = {
  invalid_code: 'student.invalidCode',
  other_org: 'join.error.otherOrg',
  class_read_only: 'join.error.readOnly',
  member_removed: 'join.error.removed',
  email_not_verified: 'student.verifyBanner',
}

/** The verified student's confirmation, then where the join stands. */
function JoinConfirm({ code, professor }: { code: string; professor: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const join = useMutation({ mutationFn: () => joinClass(qc, code) })
  const err = join.error ? ((isApiError(join.error) && JOIN_ERRORS[join.error.code]) || errorMessageKey(join.error)) : null
  if (join.data) {
    return (
      <div data-testid="join-done" className="flex flex-col gap-3">
        <Notice testId="join-status" tone={join.data.status === 'active' ? 'ok' : 'info'}>
          {join.data.status === 'active' ? t('join.active') : t('join.pending', { professor })}
        </Notice>
        <Link data-testid="join-home" to="/home" className={buttonClasses('primary', 'md')}>
          {t('join.myClasses')}
        </Link>
      </div>
    )
  }
  return (
    <div data-testid="join-confirm" className="flex flex-col gap-3">
      {err && (
        <Notice testId="join-error" tone="error">
          {t(err)}
        </Notice>
      )}
      <Button testId="join-submit" loading={join.isPending} onClick={() => !join.isPending && join.mutate()}>
        {t('join.submit')}
      </Button>
    </div>
  )
}

const joinCode = (value: string) => value.replace(/[\s-]/g, '').toUpperCase()
const JOIN_FIELDS = ['code'] as const
const checkJoinCode = (_: 'code', value: string): MessageKey | undefined => (/^[A-HJ-NP-Z2-9]{8}$/.test(joinCode(value)) ? undefined : 'join.codeFormat')

/** /join without a code: type the one the professor gave. */
function CodeForm() {
  const { t } = useI18n()
  const navigate = useNavigate()
  const [value, setValue] = useState('')
  const code = joinCode(value)
  // Checked when the field is left and on submit; the button stays enabled.
  const fields = useFieldErrors(value, JOIN_FIELDS, checkJoinCode)
  const codeError = fields.error('code')
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (fields.submit(e.currentTarget)) void navigate({ to: '/join', search: { code } })
  }
  return (
    <form data-testid="join-code-form" noValidate onSubmit={submit} className="flex flex-col gap-4">
      <Input
        testId="join-code-input"
        label={t('join.codeLabel')}
        error={codeError && t(codeError)}
        autoComplete="off"
        autoCapitalize="characters"
        spellCheck={false}
        maxLength={12}
        dir="ltr"
        value={value}
        onChange={(e) => {
          setValue(e.target.value)
          fields.input(e.target.value)
        }}
        onBlur={() => fields.blur('code', value.trim().length > 0)}
      />
      <Button testId="join-code-submit" type="submit">
        {t('student.continue')}
      </Button>
    </form>
  )
}

const SIGNUP_ERRORS: Record<string, MessageKey> = {
  invalid_code: 'student.invalidCode',
  invalid_email: 'student.error.email',
  weak_password: 'student.error.password',
  email_taken: 'student.error.emailTaken',
  account_prepared: 'student.error.accountPrepared',
}

/** /signup?code=: a student account in the institution of the class the code opens. */
export function SignupPage() {
  const { t, locale } = useI18n()
  const { code } = signupRoute.useSearch()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const cls = useQuery({ ...joinClassQuery(code ?? ''), enabled: Boolean(code) })
  const [names, setNames] = useState<NameParts>(EMPTY_NAME_PARTS)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const create = useMutation({
    mutationFn: () => signup(qc, { code: code!, ...namePartsBody(names, true), email: email.trim(), password, locale }),
    onSuccess: () => void navigate({ to: '/verify-email', search: { returnTo: `/join?code=${code}` }, replace: true }),
  })
  const fieldErrors = nameErrors(create.error)
  const nameFailed = hasNameErrors(fieldErrors)
  const err = create.error && !nameFailed ? ((isApiError(create.error) && SIGNUP_ERRORS[create.error.code]) || errorMessageKey(create.error)) : null
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!create.isPending) create.mutate()
  }

  return (
    <AuthLayout testId="signup" title={t('student.signupTitle')} subtitle={t('student.signupSubtitle')} footer={<Preferences testId="signup-prefs" />}>
      {!code ? (
        <Notice testId="signup-no-code" tone="info">
          {t('student.needCode')}
        </Notice>
      ) : cls.isPending ? (
        <SkeletonText testId="signup-loading" lines={2} />
      ) : !cls.data ? (
        <Notice testId="signup-invalid" tone="error">
          {t('student.invalidCode')}
        </Notice>
      ) : (
        <>
          <ClassCard testId="signup-class" code={code} cls={cls.data} />
          <form data-testid="signup-form" onSubmit={submit} className="flex flex-col gap-4">
            <NameFields testId="signup-name" value={names} onChange={setNames} errors={fieldErrors} />
            <Input
              testId="signup-email"
              label={t('login.email')}
              type="email"
              autoComplete="username"
              spellCheck={false}
              dir="ltr"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
            <PasswordInput
              testId="signup-password"
              label={t('login.password')}
              autoComplete="new-password"
              dir="ltr"
              required
              minLength={MIN_PASSWORD}
              hint={t('student.passwordHint', { count: MIN_PASSWORD })}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            {err && (
              <Notice testId="signup-error" tone="error">
                {t(err)}
              </Notice>
            )}
            <Button testId="signup-submit" type="submit" loading={create.isPending}>
              {t('student.createAccount')}
            </Button>
          </form>
          <GoogleSignIn testId="signup-google" returnTo={`/join?code=${code}`} joinCode={code} />
          <Link data-testid="signup-login" to="/login" search={{ returnTo: `/join?code=${code}` }} className="self-center text-sm text-accent hover:text-fg">
            {t('student.haveAccount')}
          </Link>
        </>
      )}
    </AuthLayout>
  )
}

const VERIFY_ERRORS: Record<string, MessageKey> = {
  wrong_code: 'student.error.wrongCode',
  verify_expired: 'student.error.codeExpired',
  verify_not_found: 'student.error.linkInvalid',
  rate_limited: 'student.error.resendWait',
  verify_locked: 'student.error.locked',
}

/**
 * /verify-email: the 6-digit code for the signed-in account, or (with
 * #token) the emailed link, which works in any browser.
 */
export function VerifyEmailPage() {
  const { t } = useI18n()
  const { returnTo: rawReturnTo } = verifyRoute.useSearch()
  const returnTo = safeReturnTo(rawReturnTo)
  const navigate = useNavigate()
  const qc = useQueryClient()
  const hash = useRouterState({ select: (s) => s.location.hash })
  const me = useQuery(meQuery).data
  const [code, setCode] = useState('')
  const link = useMutation({ mutationFn: (token: string) => verifyLink(qc, token) })
  const started = useRef(false)
  useEffect(() => {
    if (hash && !started.current) {
      started.current = true
      link.mutate(hash)
    }
  }, [hash, link])
  const check = useMutation({
    mutationFn: () => verifyCode(qc, code),
    onSuccess: (acct) => void navigate({ href: returnTo ?? homePath(acct.kind), replace: true }),
  })
  const resend = useMutation({ mutationFn: resendCode })
  const keyOf = (e: unknown) => (isApiError(e) && VERIFY_ERRORS[e.code]) || errorMessageKey(e)
  const next = returnTo ?? (me ? homePath(me.kind) : '/login')

  if (hash) {
    return (
      <AuthLayout testId="verify" title={t('student.verifyTitle')} footer={<Preferences testId="verify-prefs" />}>
        {link.isError ? (
          <Notice testId="verify-link-error" tone="error">
            {t(keyOf(link.error))}
          </Notice>
        ) : link.isSuccess ? (
          <Notice testId="verify-link-done" tone="ok">
            {t('student.verified')}
          </Notice>
        ) : (
          <SkeletonText testId="verify-link-loading" lines={1} />
        )}
        {(link.isSuccess || link.isError) && (
          <Link data-testid="verify-continue" to={next} className="text-center text-sm font-medium text-accent hover:text-fg">
            {t('student.continue')}
          </Link>
        )}
      </AuthLayout>
    )
  }

  return (
    <AuthLayout
      testId="verify"
      title={t('student.verifyTitle')}
      subtitle={me && !me.email_verified ? t('student.verifySubtitle', { email: me.email }) : undefined}
      footer={<Preferences testId="verify-prefs" />}
    >
      {!me ? (
        <Link data-testid="verify-login" to="/login" search={{ returnTo: returnTo ? `/verify-email?returnTo=${encodeURIComponent(returnTo)}` : '/verify-email' }} className="text-center text-sm text-accent hover:text-fg">
          {t('student.loginToVerify')}
        </Link>
      ) : me.email_verified ? (
        <>
          <Notice testId="verify-already" tone="ok">
            {t('student.verified')}
          </Notice>
          <Link data-testid="verify-already-continue" to={next} className="text-center text-sm font-medium text-accent hover:text-fg">
            {t('student.continue')}
          </Link>
        </>
      ) : (
        <form
          data-testid="verify-form"
          onSubmit={(e) => {
            e.preventDefault()
            if (!check.isPending) check.mutate()
          }}
          className="flex flex-col gap-4"
        >
          <Input
            testId="verify-code"
            label={t('student.code')}
            inputMode="numeric"
            autoComplete="one-time-code"
            dir="ltr"
            required
            maxLength={7}
            value={code}
            onChange={(e) => setCode(e.target.value)}
            className="font-mono tracking-[0.3em]"
          />
          {check.isError && (
            <Notice testId="verify-error" tone="error">
              {t(keyOf(check.error))}
            </Notice>
          )}
          {resend.isSuccess && (
            <Notice testId="verify-resent" tone="ok">
              {t('student.resent')}
            </Notice>
          )}
          {resend.isError && (
            <Notice testId="verify-resend-error" tone="error">
              {t(keyOf(resend.error))}
            </Notice>
          )}
          <Button testId="verify-submit" type="submit" loading={check.isPending}>
            {t('student.verifySubmit')}
          </Button>
          <Button testId="verify-resend" variant="ghost" loading={resend.isPending} onClick={() => resend.mutate()}>
            {t('student.resend')}
          </Button>
        </form>
      )}
    </AuthLayout>
  )
}
