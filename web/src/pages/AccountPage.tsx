import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { SignedInShell } from '../app/SignedInShell'
import { StudentShell } from '../app/StudentShell'
import { EmailPrefs } from '../app/EmailPrefs'
import { CalendarFeed } from '../app/CalendarFeed'
import { AiKeys } from '../app/AiKeys'
import { ProfessorPromptCard } from '../app/AiPromptField'
import { AiUsage } from '../app/AiUsage'
import type { KeyScope } from '../app/ai-api'
import { StudentProfile } from './StudentProfile'
import GoogleNotice from '../auth/GoogleNotice'
import { useGoogleReturn } from '../auth/google-return'
import { GoogleSection, SetPasswordSection } from './AccountGoogle'
import { describeAgent, devicesQuery, revokeDevice, revokeOtherDevices, type Device } from '../auth/password-api'
import { homePath, meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { Input } from '../ui/Input'
import { PasswordInput } from '../ui/PasswordInput'
import { changePassword } from '../auth/account-api'
import { isApiError } from '../api/client'
import type { MessageKey } from '../i18n/messages'
import { MIN_PASSWORD } from '../workspace/password'
import { useFieldErrors } from '../ui/useFieldErrors'

const OWN: KeyScope = { kind: 'own' }

/** /account: the signed-in devices, with sign-out of one or all the others. */
export function AccountPage() {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  const devices = useQuery(devicesQuery)
  const queryClient = useQueryClient()
  const toast = useToast()
  const [confirmAll, setConfirmAll] = useState(false)
  // Back from linking or confirming with Google; /app/me was read afresh with the page.
  const google = useGoogleReturn(true)
  const refresh = () => queryClient.invalidateQueries({ queryKey: devicesQuery.queryKey })

  const one = useMutation({
    mutationFn: (id: string) => revokeDevice(id),
    onSuccess: () => toast.push({ kind: 'success', message: t('account.devices.revoked') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
    onSettled: refresh,
  })
  const others = useMutation({
    mutationFn: revokeOtherDevices,
    onSuccess: (r) => {
      setConfirmAll(false)
      toast.push({ kind: 'success', message: t('account.devices.revokedOthers', { count: r.revoked }) })
    },
    onError: (err) => {
      setConfirmAll(false)
      toast.push({ kind: 'error', message: t(errorMessageKey(err)) })
    },
    onSettled: refresh,
  })
  const otherCount = devices.data?.filter((d) => !d.current).length ?? 0

  const content = (
    <>
      <PageHeader
        testId="account-header"
        title={t('account.title')}
        description={me?.email}
      />
      {me?.kind === 'student' && <StudentProfile />}
      <GoogleNotice testId="account-google-notice" back={google} />
      {me &&
        !me.impersonator_id &&
        (me.has_password === false ? <SetPasswordSection email={me.email} onChanged={refresh} /> : <PasswordSection email={me.email} onChanged={refresh} />)}
      {me && me.kind !== 'platform_admin' && !me.impersonator_id && <GoogleSection me={me} />}
      {me && me.kind !== 'platform_admin' && <EmailPrefs readOnly={!!me.impersonator_id} student={me.kind === 'student'} />}
      {me && me.kind !== 'platform_admin' && <CalendarFeed readOnly={!!me.impersonator_id} />}
      {/* The professor's own AI keys (M9-T01b); an impersonating admin sees none. */}
      {me?.kind === 'professor' && !me.impersonator_id && (
        <AiKeys scope={OWN} testId="account-ai-keys" title="ai.keys.title" hint="ai.keys.hint" whenOff="hide" />
      )}
      {me?.kind === 'professor' && !me.impersonator_id && <ProfessorPromptCard testId="account-ai-prompt" />}
      {/* The professor's AI usage this month and the limits (M9-T06b). */}
      {me?.kind === 'professor' && !me.impersonator_id && <AiUsage testId="account-ai-usage" />}
      <section data-testid="account-devices" className="rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
        <div data-testid="account-devices-heading" className="mb-4 flex flex-wrap items-center justify-between gap-3">
          <div data-testid="account-devices-text">
            <h2 data-testid="account-devices-title" className="text-base font-semibold">
              {t('account.devices.title')}
            </h2>
            <p data-testid="account-devices-hint" className="text-sm text-fg-muted">
              {t('account.devices.hint')}
            </p>
          </div>
          <Button testId="account-revoke-others" variant="secondary" disabled={otherCount === 0} onClick={() => setConfirmAll(true)}>
            {t('account.devices.revokeOthers')}
          </Button>
        </div>
        {devices.isPending ? (
          <SkeletonText testId="account-devices-loading" lines={3} />
        ) : devices.isError ? (
          <FormError testId="account-devices-error" message={t(errorMessageKey(devices.error))} />
        ) : (
          <ul data-testid="account-devices-list" className="divide-y divide-border">
            {devices.data.map((d) => (
              <DeviceRow key={d.id} device={d} pending={one.isPending && one.variables === d.id} onRevoke={() => one.mutate(d.id)} />
            ))}
          </ul>
        )}
      </section>
      <ConfirmModal
        testId="account-revoke-confirm"
        open={confirmAll}
        title={t('account.devices.confirmTitle')}
        body={t('account.devices.confirmBody', { count: otherCount })}
        confirmLabel={t('account.devices.revokeOthers')}
        pending={others.isPending}
        onConfirm={() => others.mutate()}
        onClose={() => setConfirmAll(false)}
      />
    </>
  )

  return (
    me?.kind === 'student' ? (
      // The student's Me tab (M1-T06): the profile, then the devices (M1-T07a).
      <StudentShell testId="account-shell" activeId="me">
        {content}
      </StudentShell>
    ) : (
      <SignedInShell
        testId="account-shell"
        nav={[
          { id: 'home', label: t('nav.home'), href: me ? homePath(me.kind) : '/', icon: 'home' },
          { id: 'account', label: t('nav.account'), href: '/account', icon: 'me' },
        ]}
        activeId="account"
      >
        {content}
      </SignedInShell>
    )
  )
}

function DeviceRow({ device, pending, onRevoke }: { device: Device; pending: boolean; onRevoke: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { browser, os } = describeAgent(device.user_agent)
  const name = [browser, os].filter(Boolean).join(' · ') || t('account.devices.unknown')
  return (
    <li data-testid={`account-device-${device.id}`} className="flex flex-wrap items-center justify-between gap-3 py-3">
      <div data-testid={`account-device-${device.id}-text`} className="min-w-0">
        <p data-testid={`account-device-${device.id}-name`} className="flex items-center gap-2 font-medium">
          {name}
          {device.current && (
            <Badge testId={`account-device-${device.id}-current`} tone="success">
              {t('account.devices.current')}
            </Badge>
          )}
        </p>
        <p data-testid={`account-device-${device.id}-meta`} className="text-sm text-fg-muted">
          {t('account.devices.lastUsed', { when: fmt.relative(device.last_used_at) })}
          {device.ip && (
            <>
              {' · '}
              <bdi data-testid={`account-device-${device.id}-ip`}>{device.ip}</bdi>
            </>
          )}
        </p>
      </div>
      {!device.current && (
        <Button testId={`account-device-${device.id}-revoke`} variant="ghost" size="sm" loading={pending} onClick={onRevoke}>
          {t('account.devices.revoke')}
        </Button>
      )}
    </li>
  )
}

const PASSWORD_ERRORS: Record<string, MessageKey> = {
  wrong_password: 'account.password.wrong',
  invalid_password: 'account.password.invalid',
  reauth_locked: 'account.password.locked',
  password_changed: 'account.password.changedElsewhere',
  no_password: 'account.password.none',
}

// One new-password field with a show/hide button, no confirmation field (forms/autofill-sign-up-form, M8-T08).
type PasswordField = 'current' | 'next'
const PASSWORD_FIELDS: PasswordField[] = ['current', 'next']
function checkPassword(field: PasswordField, v: Record<PasswordField, string>): MessageKey | undefined {
  if (field === 'current') return v.current.length === 0 ? 'account.password.currentRequired' : undefined
  return v.next.length < MIN_PASSWORD ? 'account.password.tooShort' : undefined
}

/** Account and security (M1-T07b): a new password; the other devices are signed out. */
function PasswordSection({ email, onChanged }: { email: string; onChanged: () => void }) {
  const { t } = useI18n()
  const toast = useToast()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const save = useMutation({
    mutationFn: () => changePassword(current, next),
    onSuccess: (r) => {
      setCurrent('')
      setNext('')
      toast.push({ kind: 'success', message: r.sessions_ended === 0 ? t('account.password.changedAlone') : t('account.password.changed', { count: r.sessions_ended }) })
      onChanged()
    },
  })
  // Checked when a field is left and on submit, not on each keystroke; the button stays enabled.
  const fields = useFieldErrors({ current, next }, PASSWORD_FIELDS, checkPassword)
  const fieldError = (f: PasswordField) => {
    const key = fields.error(f)
    return key && t(key)
  }
  const err = save.error ? ((isApiError(save.error) && PASSWORD_ERRORS[save.error.code]) || errorMessageKey(save.error)) : null
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (fields.submit(e.currentTarget) && !save.isPending) save.mutate()
  }
  return (
    <section data-testid="account-password" className="rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="account-password-title" className="text-base font-semibold">
        {t('account.password.title')}
      </h2>
      <p data-testid="account-password-hint" className="mb-4 text-sm text-fg-muted">
        {t('account.password.hint')}
      </p>
      <form data-testid="account-password-form" noValidate onSubmit={submit} onChange={() => save.error && save.reset()} className="grid gap-4 sm:grid-cols-2">
        {/* For password managers: which entry this form updates. */}
        <input data-testid="account-password-username" type="email" autoComplete="username" value={email} readOnly hidden />
        <Input
          testId="account-password-current"
          type="password"
          autoComplete="current-password"
          label={t('account.password.current')}
          error={fieldError('current')}
          value={current}
          onChange={(e) => {
            setCurrent(e.target.value)
            fields.input({ current: e.target.value, next })
          }}
          onBlur={() => fields.blur('current', current.length > 0)}
        />
        <PasswordInput
          testId="account-password-new"
          autoComplete="new-password"
          label={t('account.password.new')}
          hint={t('account.password.rule', { min: MIN_PASSWORD })}
          error={fieldError('next')}
          value={next}
          onChange={(e) => {
            setNext(e.target.value)
            fields.input({ current, next: e.target.value })
          }}
          onBlur={() => fields.blur('next', next.length > 0)}
        />
        {err && (
          <div data-testid="account-password-error-wrap" className="sm:col-span-2">
            <FormError testId="account-password-error" message={t(err)} />
          </div>
        )}
        <div data-testid="account-password-actions" className="sm:col-span-2">
          <Button testId="account-password-submit" type="submit" loading={save.isPending}>
            {t('account.password.submit')}
          </Button>
        </div>
      </form>
    </section>
  )
}
