import { useMutation, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { lazy, Suspense, useState, type FormEvent } from 'react'
import { errorMessage } from '../api/messages'
import { useGoogleReturn } from '../auth/google-return'
import { Preferences } from '../app/Preferences'
import { Revisions } from '../app/Revisions'
import { homePath, login, safeReturnTo } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { AuthLayout } from '../layouts/AuthLayout'
import { Button } from '../ui/Button'
import { Input } from '../ui/Input'

const route = getRouteApi('/login')
// Lazy: Google sign-in stays out of the app shell.
const GoogleSignIn = lazy(() => import('../auth/GoogleSignIn'))
const GoogleNotice = lazy(() => import('../auth/GoogleNotice'))

export function LoginPage() {
  const { t } = useI18n()
  const search = route.useSearch()
  // Checked again here: an open redirect must not depend on one validator alone.
  const returnTo = safeReturnTo(search.returnTo)
  const google = useGoogleReturn()
  // A join link behind the sign-in: Google may create the student there.
  const joinCode = returnTo?.match(/^\/join\?code=([A-Za-z0-9]{8})/)?.[1]
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  const signIn = useMutation({
    mutationFn: () => login(queryClient, email.trim(), password),
    onSuccess: (account) => navigate({ href: returnTo ?? homePath(account.kind), replace: true }),
  })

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
          {/* Build shas stay on the page (deploy checks read them) but tiny and faint in a corner. */}
          <Revisions
            testId="login-revision"
            className="pointer-events-none fixed start-1 bottom-0.5 z-0 gap-x-1 text-[8px] leading-tight opacity-35 select-none print:hidden"
          />
        </div>
      }
    >
      {search.reset && !signIn.isError && (
        <p data-testid="login-reset-done" role="status" className="animate-step-in rounded-lg bg-success-subtle px-3 py-2 text-sm text-success-fg motion-reduce:animate-none">
          {t('login.resetDone')}
        </p>
      )}
      {search.expired && !signIn.isError && (
        <p data-testid="login-expired" role="status" className="animate-step-in rounded-lg bg-brand-subtle px-3 py-2 text-sm text-accent motion-reduce:animate-none">
          {t('login.sessionExpired')}
        </p>
      )}
      {google.error && !signIn.isError && (
        <Suspense>
          <GoogleNotice testId="login-google-notice" back={google} />
        </Suspense>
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
          onChange={(e) => setEmail(e.target.value)}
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
        {signIn.isError && (
          // Remounted after each attempt (hidden while pending), so the shake replays.
          <p
            data-testid="login-error"
            role="alert"
            className="animate-shake rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg motion-reduce:animate-none"
          >
            {errorMessage(t, signIn.error, { invalid_credentials: 'login.invalidCredentials' })}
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
      <Suspense>
        <GoogleSignIn testId="login-google" returnTo={returnTo} joinCode={joinCode} />
      </Suspense>
    </AuthLayout>
  )
}
