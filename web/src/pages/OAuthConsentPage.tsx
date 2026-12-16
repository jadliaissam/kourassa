// The AI connector's consent page (MCP-T04; spec docs/specs/mcp.md "Consent
// page" and "As built (MCP-T01)"). /oauth/consent?error=<code>: the
// authorization endpoint could not send the browser back to the AI client and
// the page explains why. /oauth/consent?request=<id>: a signed-in professor
// reads who asks, for which institution and what access, then allows or
// refuses; the browser then goes to the client's redirect (redirect_to).
import { useMutation, useQuery } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { Preferences } from '../app/Preferences'
import { McpProviderLogo } from '../app/McpProviderLogo'
import {
  approveConsent,
  consentErrorCode,
  consentRequestQuery,
  denyConsent,
  SCOPE_WRITE,
  type ConsentErrorCode,
  type ConsentRequest,
} from '../app/mcp-api'
import { GoogleReauthButton } from '../auth/GoogleSignIn'
import { browser } from '../auth/google-api'
import { reauthenticate } from '../auth/impersonation-api'
import { homePath, meQuery, type Account } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { personName } from '../i18n/person-name'
import { AuthLayout } from '../layouts/AuthLayout'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { PasswordInput } from '../ui/PasswordInput'
import { RadioCardGroup } from '../ui/RadioCard'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { safeClientRedirect } from './oauth-redirect'

const route = getRouteApi('/oauth/consent')

const ERROR_TEXT: Record<ConsentErrorCode | 'other', MessageKey> = {
  invalid_request: 'mcp.consent.error.invalidRequest',
  invalid_client: 'mcp.consent.error.invalidClient',
  invalid_redirect_uri: 'mcp.consent.error.invalidRedirect',
  unauthorized_client: 'mcp.consent.error.unauthorizedClient',
  access_denied: 'mcp.consent.error.disabled',
  mcp_disabled: 'mcp.consent.error.disabled',
  other: 'mcp.consent.error.other',
}

/** The answers of the consent API, by code. */
const API_TEXT: Record<string, MessageKey> = {
  mcp_professor_only: 'mcp.consent.professorOnly',
  mcp_impersonation: 'mcp.consent.impersonation',
  not_found: 'mcp.consent.expired',
  mcp_disabled: 'mcp.consent.error.disabled',
  provider_not_allowed: 'mcp.consent.error.unauthorizedClient',
  bad_org: 'mcp.consent.badOrg',
  bad_scopes: 'mcp.consent.badScopes',
  grant_conflict: 'mcp.consent.conflict',
}

function Notice({ testId, tone, children }: { testId: string; tone: 'info' | 'error' | 'warning'; children: string }) {
  const cls = {
    info: 'bg-surface-muted text-fg',
    error: 'bg-danger-subtle text-danger-fg',
    warning: 'bg-warning-subtle text-warning-fg',
  }[tone]
  return (
    <p data-testid={testId} role={tone === 'error' ? 'alert' : 'status'} className={`rounded-lg px-3 py-2 text-sm ${cls}`}>
      {children}
    </p>
  )
}

/** /oauth/consent: an explained error, or the request to answer. */
export function OAuthConsentPage() {
  const { t } = useI18n()
  const { request, error } = route.useSearch()
  return (
    <AuthLayout
      testId="consent"
      width={request ? 'wide' : 'narrow'}
      title={t(request ? 'mcp.consent.title' : 'mcp.consent.errorTitle')}
      footer={<Preferences testId="consent-prefs" />}
    >
      {request ? <ConsentRequestView id={request} /> : <ConsentError code={consentErrorCode(error)} />}
    </AuthLayout>
  )
}

function ConsentError({ code }: { code: ConsentErrorCode | 'other' }) {
  const { t } = useI18n()
  return (
    <div data-testid="consent-error-view" data-code={code} className="flex flex-col gap-4">
      <Notice testId="consent-error" tone="error">
        {t(ERROR_TEXT[code])}
      </Notice>
      <p data-testid="consent-error-hint" className="text-sm text-fg-muted">
        {t('mcp.consent.error.hint')}
      </p>
      <HomeLink />
    </div>
  )
}

function HomeLink() {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  return (
    <Link data-testid="consent-home" to={me ? homePath(me.kind) : '/'} className="text-center text-sm text-accent hover:text-fg">
      {t('mcp.consent.home')}
    </Link>
  )
}

function ConsentRequestView({ id }: { id: string }) {
  const { t } = useI18n()
  const q = useQuery(consentRequestQuery(id))
  if (q.isPending) return <SkeletonText testId="consent-loading" lines={5} />
  if (q.isError) {
    const code = isApiError(q.error) ? q.error.code : ''
    if (code === 'reauth_required') return <Reauth onDone={() => void q.refetch()} />
    const key = API_TEXT[code]
    return (
      <div data-testid="consent-failed" data-code={code} className="flex max-w-md flex-col gap-4">
        <Notice testId="consent-failed-text" tone="error">
          {key ? t(key) : t(errorMessageKey(q.error))}
        </Notice>
        {code === 'not_found' && (
          <p data-testid="consent-failed-hint" className="text-sm text-fg-muted">
            {t('mcp.consent.error.hint')}
          </p>
        )}
        <HomeLink />
      </div>
    )
  }
  return <ConsentForm request={q.data} />
}

/** A sign-in older than 12 hours: the professor confirms their password (or Google), then the request reads again. */
function Reauth({ onDone, compact = false }: { onDone: () => void; compact?: boolean }) {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  const [password, setPassword] = useState('')
  const confirm = useMutation({ mutationFn: () => reauthenticate(password), onSuccess: onDone })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (password && !confirm.isPending) confirm.mutate()
  }
  const err = confirm.error
    ? errorMessageKey(confirm.error, { wrong_password: 'account.password.wrong', reauth_locked: 'account.password.locked', no_password: 'account.password.none' })
    : null
  return (
    <div data-testid="consent-reauth" className="flex max-w-md flex-col gap-4">
      <Notice testId="consent-reauth-text" tone={compact ? 'warning' : 'info'}>
        {t('mcp.consent.reauth')}
      </Notice>
      {me?.has_password !== false && (
        <form data-testid="consent-reauth-form" noValidate onSubmit={submit} className="flex flex-col gap-3">
          <input data-testid="consent-reauth-username" type="email" autoComplete="username" value={me?.email ?? ''} readOnly hidden />
          <PasswordInput
            testId="consent-reauth-password"
            autoComplete="current-password"
            label={t('login.password')}
            value={password}
            onChange={(e) => {
              setPassword(e.target.value)
              if (confirm.error) confirm.reset()
            }}
          />
          <Button testId="consent-reauth-submit" type="submit" disabled={!password} loading={confirm.isPending}>
            {t('mcp.consent.reauthSubmit')}
          </Button>
          {err && <Notice testId="consent-reauth-error" tone="error">{t(err)}</Notice>}
        </form>
      )}
      <GoogleReauthButton testId="consent-reauth-google" />
    </div>
  )
}

/** Which account the professor is authorizing: their full name and the email they signed in with. */
function ConsentAccount({ me }: { me: Account }) {
  const { t, locale } = useI18n()
  return (
    <div data-testid="consent-account" className="min-w-0 rounded-xl border border-border px-3 py-2.5">
      <p data-testid="consent-account-label" className="text-xs text-fg-muted">
        {t('mcp.consent.signedInAs')}
      </p>
      <p data-testid="consent-account-name" className="truncate font-semibold">
        <bdi data-testid="consent-account-name-text">{personName(locale, me.display_name, me.display_name_ar)}</bdi>
      </p>
      <p data-testid="consent-account-email" dir="ltr" className="break-all text-start text-sm text-fg-muted">
        {me.email}
      </p>
    </div>
  )
}

function ConsentForm({ request: r }: { request: ConsentRequest }) {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  const writeAsked = r.scopes.includes(SCOPE_WRITE)
  const [access, setAccess] = useState<'read' | 'write'>(writeAsked ? 'write' : 'read')
  const preset = r.orgs.find((o) => o.id === r.active_org_id)?.id ?? r.orgs[0]?.id ?? ''
  const [orgId, setOrgId] = useState(preset)
  const [reauth, setReauth] = useState(false)
  const [leaving, setLeaving] = useState<string | null>(null)
  const go = (to: string) => {
    if (!safeClientRedirect(to)) return
    setLeaving(to)
    browser.go(to)
  }
  const onError = (err: unknown) => {
    if (isApiError(err) && err.code === 'reauth_required') setReauth(true)
  }
  const approve = useMutation({
    mutationFn: () => approveConsent(r.id, { org_id: orgId, scopes: access === 'write' ? ['kourassa.read', SCOPE_WRITE] : ['kourassa.read'] }),
    onSuccess: (res) => go(res.redirect_to),
    onError,
  })
  const deny = useMutation({ mutationFn: () => denyConsent(r.id), onSuccess: (res) => go(res.redirect_to), onError })
  const failure = approve.error ?? deny.error
  const failCode = isApiError(failure) ? failure.code : ''
  const busy = approve.isPending || deny.isPending || leaving !== null
  const orgName = r.orgs.find((o) => o.id === orgId)?.name ?? ''
  const finished = failCode === 'not_found'

  if (leaving) {
    return (
      <Notice testId="consent-leaving" tone="info">
        {t('mcp.consent.leaving', { host: r.redirect_host })}
      </Notice>
    )
  }

  return (
    <div data-testid="consent-view" className="grid gap-6 lg:grid-cols-[minmax(0,5fr)_minmax(0,7fr)] lg:gap-10">
      <section data-testid="consent-side" className="flex min-w-0 flex-col gap-4 lg:border-e lg:border-border lg:pe-10">
        <div data-testid="consent-who" className="flex items-center gap-3">
          <McpProviderLogo testId="consent-provider-logo" provider={r.provider} size="lg" />
          <div data-testid="consent-who-text" className="min-w-0">
            <p data-testid="consent-provider" className="text-heading font-semibold">
              <bdi data-testid="consent-provider-name">{r.provider.name}</bdi>
            </p>
            <p data-testid="consent-client" className="flex flex-wrap items-center gap-2 text-sm text-fg-muted">
              <bdi data-testid="consent-client-name">{r.client.name}</bdi>
              {r.client.verified ? (
                <Badge testId="consent-verified" tone="success">
                  {t('mcp.consent.verified')}
                </Badge>
              ) : (
                <Badge testId="consent-unverified" tone="warning">
                  {t('mcp.consent.unverified')}
                </Badge>
              )}
            </p>
          </div>
        </div>
        <p data-testid="consent-asks" className="text-sm">
          {t('mcp.consent.asks', { provider: r.provider.name })}
        </p>
        {!r.client.verified && (
          <Notice testId="consent-unverified-hint" tone="warning">
            {t('mcp.consent.unverifiedHint', { domain: r.client.domain || r.redirect_host })}
          </Notice>
        )}
        <div data-testid="consent-facts" className="grid gap-3 sm:grid-cols-2 lg:grid-cols-1">
          {me && <ConsentAccount me={me} />}
          <div data-testid="consent-redirect" className="min-w-0 rounded-xl border border-border bg-surface-muted px-3 py-2.5">
            <p data-testid="consent-redirect-label" className="text-xs text-fg-muted">
              {t('mcp.consent.redirectTo')}
            </p>
            <p data-testid="consent-redirect-host" dir="ltr" className="break-all text-start text-lg font-semibold">
              {r.redirect_host}
            </p>
          </div>
        </div>
      </section>
      <section data-testid="consent-main" className="flex min-w-0 flex-col gap-5">
        {r.orgs.length === 0 ? (
          <Notice testId="consent-no-org" tone="error">
            {t('mcp.consent.noOrg')}
          </Notice>
        ) : r.orgs.length === 1 ? (
          <p data-testid="consent-org" className="text-sm">
            {t('mcp.consent.org', { org: orgName })}
          </p>
        ) : (
          <Select
            testId="consent-org-select"
            label={t('mcp.consent.orgSelect')}
            value={orgId}
            options={r.orgs.map((o) => ({ value: o.id, label: o.name }))}
            onChange={(e) => setOrgId(e.target.value)}
          />
        )}
        {writeAsked ? (
          <RadioCardGroup
            testId="consent-access"
            legend={t('mcp.consent.access')}
            name="consent-access"
            value={access}
            layout="wrap"
            onChange={(v) => setAccess(v === 'read' ? 'read' : 'write')}
            options={[
              { value: 'read', title: t('mcp.scope.read'), description: t('mcp.scope.readHint') },
              { value: 'write', title: t('mcp.scope.write'), description: `${t('mcp.scope.writeHint')} ${t('mcp.scope.writeNone')}` },
            ]}
          />
        ) : (
          <div data-testid="consent-scope" className="flex flex-col gap-1">
            <p data-testid="consent-scope-title" className="text-sm font-semibold">
              {t('mcp.scope.read')}
            </p>
            <p data-testid="consent-scope-hint" className="text-sm text-fg-muted">
              {t('mcp.scope.readHint')}
            </p>
          </div>
        )}
        <p data-testid="consent-acts-as" className="text-sm text-fg-muted">
          {t('mcp.consent.actsAs', { org: orgName || '—' })}
        </p>
        {reauth && (
          <Reauth
            compact
            onDone={() => {
              setReauth(false)
              approve.reset()
              deny.reset()
            }}
          />
        )}
        {failure != null && !(reauth && failCode === 'reauth_required') && (
          <Notice testId="consent-answer-error" tone="error">
            {API_TEXT[failCode] ? t(API_TEXT[failCode]) : t(errorMessageKey(failure))}
          </Notice>
        )}
        {finished ? (
          <HomeLink />
        ) : (
          <div data-testid="consent-actions" className="mt-auto flex flex-wrap justify-end gap-2 border-t border-border pt-4">
            <Button testId="consent-deny" variant="secondary" disabled={busy && !deny.isPending} loading={deny.isPending} onClick={() => deny.mutate()}>
              {t('mcp.consent.deny')}
            </Button>
            <Button
              testId="consent-approve"
              disabled={(busy && !approve.isPending) || !orgId || reauth}
              loading={approve.isPending}
              onClick={() => approve.mutate()}
            >
              {t(failCode === 'grant_conflict' ? 'mcp.consent.retry' : 'mcp.consent.approve')}
            </Button>
          </div>
        )}
      </section>
    </div>
  )
}

