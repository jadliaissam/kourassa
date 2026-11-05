import { useMutation, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { errorMessageKey } from '../api/messages'
import { Preferences } from '../app/Preferences'
import { Revisions } from '../app/Revisions'
import { homePath, login, orgChoices, safeReturnTo } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { AuthLayout } from '../layouts/AuthLayout'
import { Button } from '../ui/Button'
import { Input } from '../ui/Input'

const route = getRouteApi('/login')

export function LoginPage() {
  const { t } = useI18n()
  const search = route.useSearch()
  // Checked again here: an open redirect must not depend on one validator alone.
  const returnTo = safeReturnTo(search.returnTo)
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  const signIn = useMutation({
    mutationFn: (orgId?: string) => login(queryClient, email.trim(), password, orgId),
    onSuccess: (account) => navigate({ href: returnTo ?? homePath(account.kind), replace: true }),
  })
  // A student whose password matched accounts in several institutions picks one.
  const choices = orgChoices(signIn.error)

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!signIn.isPending) signIn.mutate()
  }

  return (
    <AuthLayout
      testId="login"
      title={t('login.title')}
      footer={
        <div data-testid="login-footer-content" className="flex flex-col items-center gap-4">
          <Preferences testId="login-prefs" />
          <Revisions testId="login-revision" />
        </div>
      }
    >
      {search.reset && !signIn.isError && (
        <p data-testid="login-reset-done" role="status" className="animate-step-in rounded-lg bg-success-subtle px-3 py-2 text-sm text-success-fg motion-reduce:animate-none">
          {t('login.resetDone')}
        </p>
      )}
      {search.deleted && !signIn.isError && (
        <p data-testid="login-deleted" role="status" className="animate-step-in rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg motion-reduce:animate-none">
          {t('login.deletionRequested')}
        </p>
      )}
      {search.expired && !signIn.isError && (
        <p data-testid="login-expired" role="status" className="animate-step-in rounded-lg bg-brand-subtle px-3 py-2 text-sm text-accent motion-reduce:animate-none">
          {t('login.sessionExpired')}
        </p>
      )}
      <form data-testid="login-form" onSubmit={onSubmit} className="flex flex-col gap-4">
        <Input
          testId="login-email"
          label={t('login.email')}
          type="email"
          name="email"
          autoComplete="username"
          dir="ltr"
          required
          value={email}
          onChange={(e) => {
            setEmail(e.target.value)
            // Another address: the institutions offered no longer apply.
            if (choices) signIn.reset()
          }}
        />
        <Input
          testId="login-password"
          label={t('login.password')}
          type="password"
          name="password"
          autoComplete="current-password"
          dir="ltr"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        {choices && (
          <fieldset data-testid="login-orgs" className="flex flex-col gap-2 rounded-lg border border-border p-3">
            <legend data-testid="login-orgs-legend" className="px-1 text-sm font-medium">
              {t('login.chooseOrg')}
            </legend>
            {choices.map((o) => (
              <Button key={o.id} testId={`login-org-${o.id}`} variant="secondary" onClick={() => signIn.mutate(o.id)}>
                {o.name}
              </Button>
            ))}
          </fieldset>
        )}
        {signIn.isError && !choices && (
          // Remounted after each attempt (hidden while pending), so the shake replays.
          <p
            data-testid="login-error"
            role="alert"
            className="animate-shake rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg motion-reduce:animate-none"
          >
            {t(errorMessageKey(signIn.error, { invalid_credentials: 'login.invalidCredentials' }))}
          </p>
        )}
        <Button testId="login-submit" type="submit" loading={signIn.isPending}>
          {t('login.submit')}
        </Button>
        <Link
          data-testid="login-forgot"
          to="/forgot"
          className="self-center text-sm text-fg-muted transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
        >
          {t('login.forgot')}
        </Link>
      </form>
      <div data-testid="login-divider" className="flex items-center gap-3 text-xs text-fg-muted">
        <span data-testid="login-divider-start" className="h-px flex-1 bg-border" />
        <span data-testid="login-divider-label">{t('login.or')}</span>
        <span data-testid="login-divider-end" className="h-px flex-1 bg-border" />
      </div>
      {/* Inert until Google sign-in ships (M0-T15). */}
      <Button testId="login-google" variant="secondary" disabled title={t('login.googleSoon')}>
        {t('login.google')}
      </Button>
    </AuthLayout>
  )
}
