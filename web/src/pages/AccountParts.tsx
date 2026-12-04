// The Account screen's own parts (UX12-T08; artboards Account and MAccount):
// the header with the avatar, the section anchor nav, the profile section
// (display name, interface language, time zone) and the password strength.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { saveProfessorNames } from '../auth/account-api'
import { meQuery, type Account } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { LOCALES, type MessageKey } from '../i18n/messages'
import { useTimeZone } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Icon, type IconName } from '../ui/Icon'
import { Input } from '../ui/Input'
import { ProgressBar } from '../ui/ProgressBar'
import { SegmentedControl } from '../ui/SegmentedControl'
import { useToast } from '../ui/toast-context'

/** The card every section of the page uses (r18 desktop, r16 phone; the title 18px, 15px on phones). */
export const ACCOUNT_CARD =
  "scroll-mt-4 rounded-2xl border border-border bg-surface px-4 py-3.5 md:rounded-3xl md:px-6 md:py-5.5"
export const ACCOUNT_CARD_TITLE = "text-heading text-fg md:text-title-3"

/** The page header: the avatar, 'Mon compte', the address and the org (centered on phones). */
export function AccountHero({
  me,
  org,
}: {
  me: Account | null | undefined
  org?: string
}) {
  const { t } = useI18n()
  return (
    <header
      data-testid="account-header"
      className="mb-4 flex flex-col items-center gap-1.5 text-center md:flex-row md:gap-4 md:text-start"
    >
      {me && (
        <Avatar
          testId="account-header-avatar"
          name={me.display_name}
          self
          size={72}
          className="md:size-16"
        />
      )}
      <div data-testid="account-header-text" className="min-w-0">
        <h1
          data-testid="account-header-title"
          className="font-display text-title-1-m md:text-title-1"
        >
          {t('account.title')}
        </h1>
        {me && (
          <p
            data-testid="account-header-description"
            className="mt-0.5 break-words text-body-sm text-fg-muted md:text-body"
          >
            <bdi data-testid="account-header-email">{me.email}</bdi>
            {org && ` · ${org}`}
          </p>
        )}
      </div>
    </header>
  )
}

export interface AccountNavItem {
  id: string
  label: MessageKey
  icon: IconName
}

/** The section anchors (desktop only; the phone artboard is one scroll of cards). */
export function AccountNav({ items }: { items: AccountNavItem[] }) {
  const { t } = useI18n()
  const [active, setActive] = useState(items[0]?.id)
  return (
    <nav
      data-testid="account-nav"
      aria-label={t('account.nav.label')}
      className="sticky top-4 hidden w-60 shrink-0 flex-col gap-0.5 rounded-3xl border border-border bg-surface p-2.5 md:flex"
    >
      {items.map((it) => (
        <a
          key={it.id}
          data-testid={`account-nav-${it.id}`}
          href={`#${it.id}`}
          aria-current={active === it.id ? 'true' : undefined}
          onClick={() => setActive(it.id)}
          className={cn(
            "flex min-h-10 items-center gap-2.5 rounded-xl px-3 text-body",
            active === it.id
              ? 'bg-accent-subtle font-semibold text-accent-fg-strong'
              : 'text-fg hover:bg-surface-subtle',
          )}
        >
          <Icon testId={`account-nav-${it.id}-icon`} name={it.icon} size={16} />
          {t(it.label)}
        </a>
      ))}
    </nav>
  )
}

/** The head of a section: the title and its line. */
export function SectionHead({
  testId,
  title,
  hint,
}: {
  testId: string
  title: string
  hint?: string
}) {
  return (
    <div data-testid={`${testId}-head`} className="mb-4">
      <h2 data-testid={`${testId}-title`} className={ACCOUNT_CARD_TITLE}>
        {title}
      </h2>
      {hint && (
        <p
          data-testid={`${testId}-hint`}
          className="mt-1 text-body-sm text-fg-muted"
        >
          {hint}
        </p>
      )}
    </div>
  )
}

/** The professor's name, the language, the zone. The platform admin has a language only. */
export function ProfileSection({ me }: { me: Account }) {
  const { t, locale, setLocale } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const zone = useTimeZone()
  const professor = me.kind === 'professor'
  const [name, setName] = useState(me.display_name)
  const [nameAr, setNameAr] = useState(me.display_name_ar ?? '')
  const [invalid, setInvalid] = useState(false)
  const trimmed = name.trim()
  const save = useMutation({
    mutationFn: () => saveProfessorNames({ display_name: trimmed, display_name_ar: nameAr.trim() }),
    onSuccess: (account) => {
      qc.setQueryData(meQuery.queryKey, account)
      setName(account.display_name)
      setNameAr(account.display_name_ar ?? '')
      toast.push({ kind: 'success', message: t('account.profile.saved') })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (trimmed === '') return setInvalid(true)
    setInvalid(false)
    if (!save.isPending) save.mutate()
  }
  return (
    <section
      data-testid="account-profile"
      aria-labelledby="account-profile-title"
      className={ACCOUNT_CARD}
    >
      <SectionHead
        testId="account-profile"
        title={t('account.profile.title')}
        hint={t('account.profile.hint')}
      />
      <div
        data-testid="account-profile-fields"
        className="flex flex-wrap gap-3.5"
      >
        {professor && (
          <form
            data-testid="account-profile-name-form"
            noValidate
            onSubmit={submit}
            onChange={() => save.error && save.reset()}
            className="flex min-w-0 flex-[1_1_260px] flex-wrap items-end gap-2"
          >
            <div data-testid="account-profile-name-wrap" className="min-w-40 basis-full">
              <Input
                testId="account-profile-name"
                label={t('account.profile.name')}
                autoComplete="name"
                maxLength={100}
                error={invalid ? t('account.profile.nameRequired') : undefined}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
            </div>
            <div data-testid="account-profile-name-ar-wrap" className="min-w-40 basis-full">
              <Input
                testId="account-profile-name-ar"
                label={t('account.profile.nameAr')}
                hint={t('account.profile.nameArHint')}
                lang="ar"
                dir="rtl"
                maxLength={100}
                value={nameAr}
                onChange={(e) => setNameAr(e.target.value)}
              />
            </div>
            <Button
              testId="account-profile-name-save"
              type="submit"
              variant="secondary"
              loading={save.isPending}
              disabled={trimmed === me.display_name && nameAr.trim() === (me.display_name_ar ?? '')}
              className="max-md:min-h-11"
            >
              {t('account.profile.save')}
            </Button>
            {save.error && (
              <div
                data-testid="account-profile-name-error-wrap"
                className="basis-full"
              >
                <FormError
                  testId="account-profile-name-error"
                  message={t(errorMessageKey(save.error))}
                />
              </div>
            )}
          </form>
        )}
        <div
          data-testid="account-profile-language"
          className="flex-[1_1_200px]"
        >
          <p
            data-testid="account-profile-language-label"
            className="mb-1.5 text-body-sm font-semibold"
          >
            {t('account.profile.language')}
          </p>
          <SegmentedControl
            testId="account-profile-locale"
            label={t('language.group')}
            fill
            value={locale}
            onChange={(v) => setLocale(v as (typeof LOCALES)[number])}
            options={LOCALES.map((l) => ({
              value: l,
              label: t(l === 'ar' ? 'language.ar' : 'language.fr'),
              lang: l,
            }))}
          />
        </div>
        {me.kind !== 'platform_admin' && (
          <div
            data-testid="account-profile-zone-field"
            className="flex-[1_1_200px]"
          >
            <p
              data-testid="account-profile-zone-label"
              className="mb-1.5 text-body-sm font-semibold"
            >
              {t('account.profile.zone')}
            </p>
            <p
              data-testid="account-profile-zone"
              className="flex h-10.5 items-center rounded-xl border border-border bg-surface-subtle px-3 text-body-sm text-fg-muted"
            >
              {zone ? (
                <>
                  <bdi data-testid="account-profile-zone-value">{zone}</bdi>
                  {' · '}
                  {t('account.profile.zoneOrg')}
                </>
              ) : (
                '—'
              )}
            </p>
          </div>
        )}
      </div>
    </section>
  )
}

/** "Au moins 10 caractères · 6 / 10", under the new password field. */
export function PasswordStrength({
  length,
  min,
}: {
  length: number
  min: number
}) {
  const { t } = useI18n()
  const done = length >= min
  return (
    <div
      data-testid="account-password-strength"
      className="mt-2.5 flex items-center gap-2"
    >
      <ProgressBar
        testId="account-password-strength-bar"
        label={t('account.password.strengthLabel')}
        valueText={t('account.password.strengthValue', {
          n: Math.min(length, min),
          min,
        })}
        value={Math.min(100, (length / min) * 100)}
        tone={done ? 'success' : 'warning-bright'}
        className="w-30 shrink-0"
      />
      <span
        data-testid="account-password-strength-text"
        className="text-caption text-fg-muted"
      >
        {t('account.password.rule', { min }).replace(/.$/, '')} · {Math.min(length, min)} / {min}
      </span>
    </div>
  )
}

export interface PhoneRow extends AccountNavItem {
  /** The 12px muted line under the label (the current value). */
  summary?: string
}

/** MAccount: the phone's list of cards with rows; each row opens its section (a sub-view with a back header). */
export function PhoneAccountList({ groups, onOpen, onSignOut }: { groups: { id: string; title: MessageKey; rows: PhoneRow[] }[]; onOpen: (id: string) => void; onSignOut: () => void }) {
  const { t } = useI18n()
  const row = 'flex min-h-15 w-full items-center gap-3 border-t border-divider text-start text-fg'
  return (
    <div data-testid="account-phone-list" className="flex flex-col gap-3">
      {groups.map((g) => (
        <section key={g.id} data-testid={`account-phone-group-${g.id}`} aria-labelledby={`account-phone-group-${g.id}-title`} className="rounded-2xl border border-border bg-surface px-4 py-3.5">
          <h2 data-testid={`account-phone-group-${g.id}-title`} id={`account-phone-group-${g.id}-title`} className="mb-1.5 text-heading text-fg">
            {t(g.title)}
          </h2>
          {g.rows.map((r) => (
            <button key={r.id} type="button" data-testid={`account-phone-row-${r.id}`} className={row} onClick={() => onOpen(r.id)}>
              <span data-testid={`account-phone-row-${r.id}-icon`} className="flex size-9 shrink-0 items-center justify-center rounded-xl bg-surface-muted">
                <Icon testId={`account-phone-row-${r.id}-glyph`} name={r.icon} size={17} />
              </span>
              <span data-testid={`account-phone-row-${r.id}-text`} className="min-w-0 flex-1">
                <span data-testid={`account-phone-row-${r.id}-label`} className="block text-body font-semibold">
                  {t(r.label)}
                </span>
                {r.summary && (
                  <span data-testid={`account-phone-row-${r.id}-summary`} className="block truncate text-caption text-fg-muted">
                    {r.summary}
                  </span>
                )}
              </span>
              <Icon testId={`account-phone-row-${r.id}-chevron`} name="chevronRight" size={16} mirror className="text-fg-muted" />
            </button>
          ))}
        </section>
      ))}
      <Button testId="account-phone-signout" variant="danger-outline" size="lg" className="w-full min-h-11" onClick={onSignOut}>
        {t('session.logout')}
      </Button>
    </div>
  )
}
