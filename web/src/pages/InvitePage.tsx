import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { keptInviteToken } from '../auth/google-api'
import { useGoogleReturn } from '../auth/google-return'
import GoogleNotice from '../auth/GoogleNotice'
import GoogleSignIn from '../auth/GoogleSignIn'
import { Preferences } from '../app/Preferences'
import { logout, meQuery } from '../auth/session'
import { hasNameErrors, nameErrors } from '../auth/name-errors'
import { EMPTY_NAME_PARTS, type NameParts } from '../auth/name-parts'
import { NameFields } from '../auth/NameFields'
import { useI18n } from '../i18n/i18n-context'
import { readLocaleCookie } from '../i18n/locale'
import type { MessageKey } from '../i18n/messages'
import { AuthLayout } from '../layouts/AuthLayout'
import { Button } from '../ui/Button'
import { MediaImage } from '../ui/MediaImage'
import { PasswordInput } from '../ui/PasswordInput'
import { MIN_PASSWORD } from '../workspace/password'
import { acceptInvite, lookupInvite, myInvitesQuery, type AcceptResult, type InviteLink } from '../workspace/invite-api'
import { myOrgsQuery } from '../workspace/workspace-api'

const LINK_ERRORS: Record<string, MessageKey> = {
  invite_not_found: 'inviteAccept.error.not_found',
  invite_expired: 'inviteAccept.error.expired',
  invite_revoked: 'inviteAccept.error.revoked',
  invite_used: 'inviteAccept.error.used',
  invite_org_archived: 'inviteAccept.error.org_archived',
  not_a_professor: 'invite.error.not_a_professor',
  account_disabled: 'inviteAccept.error.account_disabled',
  account_changed: 'inviteAccept.error.account_changed',
  rate_limited: 'errors.rateLimited',
}

const linkError = (err: unknown): MessageKey => (isApiError(err) && LINK_ERRORS[err.code]) || errorMessageKey(err)

/**
 * /invite#<token>: the link from the invite email. The token is in the
 * fragment, so it never reaches a server log; it is posted to the API.
 */
export function InvitePage() {
  const { t } = useI18n()
  const google = useGoogleReturn()
  const hash = useRouterState({ select: (s) => s.location.hash }).replace(/^#/, '')
  // Back from a refused Google acceptance: the address has no #token any more.
  const token = hash || (google.error ? keptInviteToken() : '')
  const lookup = useQuery({
    queryKey: ['invite', token],
    queryFn: () => lookupInvite(token),
    enabled: token !== '',
    retry: false,
    staleTime: Infinity,
  })

  return (
    <AuthLayout testId="invite" title={t('inviteAccept.title')} footer={<Preferences testId="invite-prefs" />}>
      {(lookup.data || (token === '' && google.error)) && <GoogleNotice testId="invite-google-notice" back={google} />}
      {token === '' ? (
        !google.error && <InviteError testId="invite-error" message={t('inviteAccept.error.not_found')} />
      ) : lookup.isPending ? (
        <p data-testid="invite-loading" className="text-sm text-fg-muted">
          {t('inviteAccept.loading')}
        </p>
      ) : !lookup.data ? (
        <InviteError testId="invite-error" message={t(linkError(lookup.error))} />
      ) : (
        <>
          <MediaImage testId="invite-org-banner" url={lookup.data.org_banner_url} queryKey={['invite', token]} banner />
          <MediaImage testId="invite-org-logo" url={lookup.data.org_logo_url} queryKey={['invite', token]} className="size-14 self-center" />
          <InviteForm token={token} link={lookup.data} />
        </>
      )}
    </AuthLayout>
  )
}

function InviteError({ testId, message }: { testId: string; message: string }) {
  return (
    <p data-testid={testId} role="alert" className="animate-step-in rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg motion-reduce:animate-none">
      {message}
    </p>
  )
}

function InviteForm({ token, link }: { token: string; link: InviteLink }) {
  const { t, setLocale } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const me = useQuery(meQuery).data
  const [names, setNames] = useState<NameParts>(EMPTY_NAME_PARTS)
  const [password, setPassword] = useState('')

  // The invite's language, unless the visitor already chose one.
  useEffect(() => {
    if (readLocaleCookie() === null) setLocale(link.locale)
  }, [link.locale, setLocale])

  const accept = useMutation({
    mutationFn: () => acceptInvite(token, link.has_account ? null : names, password),
    onSuccess: async (r: AcceptResult) => {
      const to = `/workspace/${r.org_id}`
      void queryClient.invalidateQueries({ queryKey: myOrgsQuery.queryKey })
      void queryClient.invalidateQueries({ queryKey: myInvitesQuery.queryKey })
      if (r.result === 'signed_in') {
        await queryClient.invalidateQueries({ queryKey: meQuery.queryKey })
        void navigate({ to: '/workspace/$orgId', params: { orgId: r.org_id }, replace: true })
      } else if (me && me.email.toLowerCase() === link.email.toLowerCase()) {
        void navigate({ to: '/workspace/$orgId', params: { orgId: r.org_id }, replace: true })
      } else {
        void navigate({ to: '/login', search: { returnTo: to }, replace: true })
      }
    },
  })
  const signOut = useMutation({ mutationFn: () => logout(queryClient) })
  // Signed in as the invited professor: opening the link joins the org, with
  // no click (the button stays for a retry after an error).
  const signedInAsInvited = Boolean(link.has_account && me?.kind === 'professor' && me.email.toLowerCase() === link.email.toLowerCase())
  const autoJoined = useRef(false)
  const { mutate: join } = accept
  useEffect(() => {
    if (!signedInAsInvited || autoJoined.current) return
    autoJoined.current = true
    join()
  }, [signedInAsInvited, join])
  const err = accept.error
  // Signed in as another account: joining must happen as the invited address.
  const otherAccount = me && me.email.toLowerCase() !== link.email.toLowerCase() ? me : null
  const nameFailed = hasNameErrors(nameErrors(err))
  const fieldErr = (code: string) => (isApiError(err) && err.code === code ? t(linkError(err)) : undefined)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!accept.isPending) accept.mutate()
  }

  if (otherAccount) {
    return (
      <div data-testid="invite-other" className="flex flex-col gap-4">
        <p data-testid="invite-other-message" className="text-sm">
          {t('inviteAccept.otherAccount', { org: link.org_name, other: `\u2068${otherAccount.email}\u2069`, email: `\u2068${link.email}\u2069` })}
        </p>
        <Button testId="invite-other-logout" loading={signOut.isPending} onClick={() => signOut.mutate()}>
          {t('inviteAccept.signOutFirst')}
        </Button>
      </div>
    )
  }

  return (
    <>
      <form data-testid="invite-form" onSubmit={submit} className="flex flex-col gap-4">
        <p data-testid="invite-intro" className="text-sm">
          {t('inviteAccept.intro', { org: link.org_name })}
        </p>
        <p data-testid="invite-email" className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
          <bdi data-testid="invite-email-value">{link.email}</bdi>
        </p>
        {link.has_account ? (
          <p data-testid="invite-existing" className="text-sm text-fg-muted">
            {t('inviteAccept.existing')}
          </p>
        ) : (
          <>
            {/* For password managers: the account the new password belongs to. */}
            <input data-testid="invite-username" type="email" autoComplete="username" value={link.email} readOnly hidden />
            <NameFields testId="invite-name" value={names} onChange={setNames} errors={nameErrors(err)} />
            <PasswordInput
              testId="invite-password"
              label={t('inviteAccept.password')}
              hint={t('inviteAccept.passwordHint', { min: String(MIN_PASSWORD) })}
              required
              minLength={MIN_PASSWORD}
              autoComplete="new-password"
              dir="ltr"
              value={password}
              error={fieldErr('invalid_password') && t('inviteAccept.error.password', { min: String(MIN_PASSWORD) })}
              onChange={(e) => setPassword(e.target.value)}
            />
          </>
        )}
        {err && !nameFailed && !fieldErr('invalid_password') && (
          <InviteError testId="invite-accept-error" message={t(linkError(err))} />
        )}
        <Button testId="invite-submit" type="submit" loading={accept.isPending}>
          {t(link.has_account ? 'inviteAccept.join' : 'inviteAccept.create', { org: link.org_name })}
        </Button>
      </form>
      <GoogleSignIn testId="invite-google" inviteToken={token} />
    </>
  )
}
