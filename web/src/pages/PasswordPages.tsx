import { useMutation } from '@tanstack/react-query'
import { Link, useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect, useState, type FormEvent } from 'react'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { Preferences } from '../app/Preferences'
import { requestReset, resetPassword } from '../auth/password-api'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { AuthLayout } from '../layouts/AuthLayout'
import { Button } from '../ui/Button'
import { Input } from '../ui/Input'
import { MIN_PASSWORD } from '../workspace/password'

function Notice({ testId, tone, children }: { testId: string; tone: 'ok' | 'error'; children: string }) {
  return (
    <p
      data-testid={testId}
      role={tone === 'error' ? 'alert' : 'status'}
      className={
        tone === 'error'
          ? 'animate-step-in rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg motion-reduce:animate-none'
          : 'animate-step-in rounded-lg bg-success-subtle px-3 py-2 text-sm text-success-fg motion-reduce:animate-none'
      }
    >
      {children}
    </p>
  )
}

function BackToLogin({ testId }: { testId: string }) {
  const { t } = useI18n()
  return (
    <Link data-testid={testId} to="/login" className="text-center text-sm text-accent transition-colors duration-150 hover:text-fg motion-reduce:transition-none">
      {t('forgot.back')}
    </Link>
  )
}

/** /forgot: asks for an email; the answer is the same whether or not it has an account. */
export function ForgotPage() {
  const { t } = useI18n()
  const [email, setEmail] = useState('')
  const send = useMutation({ mutationFn: () => requestReset(email.trim()) })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!send.isPending) send.mutate()
  }

  return (
    <AuthLayout testId="forgot" title={t('forgot.title')} subtitle={t('forgot.subtitle')} footer={<Preferences testId="forgot-prefs" />}>
      {send.isSuccess ? (
        <Notice testId="forgot-sent" tone="ok">
          {t('forgot.sent')}
        </Notice>
      ) : (
        <form data-testid="forgot-form" onSubmit={submit} className="flex flex-col gap-4">
          <Input
            testId="forgot-email"
            label={t('login.email')}
            type="email"
            required
            autoComplete="username"
            dir="ltr"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
          {send.isError && (
            <Notice testId="forgot-error" tone="error">
              {t(errorMessageKey(send.error))}
            </Notice>
          )}
          <Button testId="forgot-submit" type="submit" loading={send.isPending}>
            {t('forgot.submit')}
          </Button>
        </form>
      )}
      <BackToLogin testId="forgot-back" />
    </AuthLayout>
  )
}

const RESET_ERRORS: Record<string, MessageKey> = {
  reset_not_found: 'reset.error.not_found',
  reset_expired: 'reset.error.expired',
  reset_used: 'reset.error.used',
}

/** /reset#<token>: the link from the reset email (token in the fragment). */
export function ResetPage() {
  const { t } = useI18n()
  const navigate = useNavigate()
  // Read once, then dropped from the address bar and the history entry.
  const hash = useRouterState({ select: (s) => s.location.hash }).replace(/^#/, '')
  const [token] = useState(hash)
  useEffect(() => {
    if (window.location.hash) window.history.replaceState(window.history.state, '', window.location.pathname)
  }, [])
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [mismatch, setMismatch] = useState(false)
  const reset = useMutation({
    mutationFn: () => resetPassword(token, password),
    onSuccess: () => void navigate({ to: '/login', search: { reset: true }, replace: true }),
  })
  const err = reset.error
  const linkErr = isApiError(err) ? RESET_ERRORS[err.code] : undefined
  const pwErr = isApiError(err) && err.code === 'invalid_password'

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (password !== confirm) {
      setMismatch(true)
      return
    }
    setMismatch(false)
    if (!reset.isPending) reset.mutate()
  }

  return (
    <AuthLayout testId="reset" title={t('reset.title')} footer={<Preferences testId="reset-prefs" />}>
      {token === '' || linkErr ? (
        <>
          <Notice testId="reset-error" tone="error">
            {t(linkErr ?? 'reset.error.not_found')}
          </Notice>
          <Link data-testid="reset-again" to="/forgot" className="text-center text-sm text-accent transition-colors duration-150 hover:text-fg motion-reduce:transition-none">
            {t('reset.again')}
          </Link>
        </>
      ) : (
        <form data-testid="reset-form" onSubmit={submit} className="flex flex-col gap-4">
          <p data-testid="reset-intro" className="text-sm text-fg-muted">
            {t('reset.intro')}
          </p>
          <Input
            testId="reset-password"
            label={t('reset.password')}
            hint={t('inviteAccept.passwordHint', { min: String(MIN_PASSWORD) })}
            type="password"
            required
            minLength={MIN_PASSWORD}
            autoComplete="new-password"
            dir="ltr"
            value={password}
            error={pwErr ? t('inviteAccept.error.password', { min: String(MIN_PASSWORD) }) : undefined}
            onChange={(e) => setPassword(e.target.value)}
          />
          <Input
            testId="reset-confirm"
            label={t('inviteAccept.confirm')}
            type="password"
            required
            autoComplete="new-password"
            dir="ltr"
            value={confirm}
            error={mismatch ? t('inviteAccept.error.mismatch') : undefined}
            onChange={(e) => setConfirm(e.target.value)}
          />
          {err && !pwErr && (
            <Notice testId="reset-failed" tone="error">
              {t(errorMessageKey(err))}
            </Notice>
          )}
          <Button testId="reset-submit" type="submit" loading={reset.isPending}>
            {t('reset.submit')}
          </Button>
        </form>
      )}
      <BackToLogin testId="reset-back" />
    </AuthLayout>
  )
}
