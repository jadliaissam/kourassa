// The Android app's download (docs/specs/mobile.md "Install prompt"): a card
// on the landing page, and a small footer under every signed-in page until
// the account says it has the app ("Je l'ai déjà", saved on the account so
// no device shows it again).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { androidSettingsQuery, downloadUrl, setAppInstalled } from './android-app'

/** The landing page's card: what the app is, and the download. */
export function AndroidAppCard() {
  const { t } = useI18n()
  const href = downloadUrl(useQuery(androidSettingsQuery).data)
  return (
    <section
      data-testid="landing-android"
      id="android"
      aria-labelledby="landing-android-title"
      className="flex scroll-mt-6 flex-col items-start gap-5 rounded-2xl border border-border bg-surface p-5 sm:flex-row sm:items-center md:p-6"
    >
      <span data-testid="landing-android-icon" aria-hidden="true" className="inline-flex size-12 shrink-0 items-center justify-center rounded-xl bg-brand-subtle text-accent">
        <Icon testId="landing-android-svg" name="download" className="size-6" />
      </span>
      <div data-testid="landing-android-text" className="flex min-w-0 flex-1 flex-col gap-1.5">
        <h2 data-testid="landing-android-title" id="landing-android-title" className="text-xl font-semibold tracking-tight">
          {t('androidApp.title')}
        </h2>
        <p data-testid="landing-android-lead" className="text-fg-muted">
          {t('androidApp.lead')}
        </p>
        <p data-testid="landing-android-note" className="text-sm text-fg-muted">
          {t('androidApp.note')}
        </p>
      </div>
      <a data-testid="landing-android-download" href={href} rel="noopener" className={buttonClasses('primary', 'md')}>
        {t('androidApp.download')}
      </a>
    </section>
  )
}

/**
 * The signed-in pages' small footer: shown until the account says it has the
 * app; never during an impersonation (read-only), never inside the app.
 */
export function AndroidAppFooter({ testId }: { testId: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const me = useQuery(meQuery).data
  const settings = useQuery({ ...androidSettingsQuery, enabled: !!me && !me.app_installed && !me.impersonator_id }).data
  const save = useMutation({ mutationFn: () => setAppInstalled(qc, true) })
  if (!me || me.app_installed || me.impersonator_id) return null
  return (
    <aside
      data-testid={testId}
      aria-label={t('androidApp.title')}
      className={cn('mt-10 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-xl border border-border bg-surface px-4 py-3 text-sm text-fg-muted print:hidden')}
    >
      <Icon testId={`${testId}-icon`} name="download" size={16} className="shrink-0 text-accent" />
      <span data-testid={`${testId}-text`} className="min-w-0 flex-1">
        {t('androidApp.footer')}
      </span>
      <a data-testid={`${testId}-download`} href={downloadUrl(settings)} rel="noopener" className={buttonClasses('secondary', 'sm')}>
        {t('androidApp.download')}
      </a>
      <Button testId={`${testId}-installed`} variant="ghost" size="sm" loading={save.isPending} onClick={() => save.mutate()}>
        {t('androidApp.installed')}
      </Button>
    </aside>
  )
}
