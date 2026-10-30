import { useQuery } from '@tanstack/react-query'
import { useI18n } from '../i18n/i18n-context'
import { LanguageToggle } from '../ui/LanguageToggle'
import { ThemeToggle } from '../ui/ThemeToggle'

/** Git sha of this web build, baked in by Vite (`dev` outside an image build). */
function webRevision(): string {
  return import.meta.env.VITE_REVISION || 'dev'
}

/** Deployed API git sha, served by the API at /revision.txt. */
async function fetchApiRevision(): Promise<string> {
  const res = await fetch('/revision.txt', { cache: 'no-store' })
  if (!res.ok) throw new Error(`revision.txt: HTTP ${res.status}`)
  return (await res.text()).trim()
}

export function ShellPage() {
  const { t } = useI18n()
  const api = useQuery({ queryKey: ['revision', 'api'], queryFn: fetchApiRevision, staleTime: Infinity })
  const apiLabel = api.isPending ? '…' : api.isError ? t('shell.revisionUnavailable') : api.data

  return (
    <main
      data-testid="shell-page"
      className="flex min-h-dvh flex-col items-center justify-center gap-3 bg-canvas p-4 text-center text-fg"
    >
      <h1 data-testid="shell-wordmark" className="text-4xl font-semibold tracking-tight text-brand">
        Kourassa
      </h1>
      <p data-testid="shell-tagline" className="text-fg-muted">
        {t('shell.tagline')}
      </p>
      {/* Build shas are technical text: always left to right. */}
      <dl data-testid="shell-revisions" dir="ltr" className="grid grid-cols-[auto_1fr] gap-x-2 font-mono text-xs text-fg-muted">
        <dt data-testid="shell-revision-web-label">web</dt>
        <dd data-testid="shell-revision-web" className="break-all">
          {webRevision()}
        </dd>
        <dt data-testid="shell-revision-api-label">api</dt>
        <dd data-testid="shell-revision-api" className="break-all">
          {apiLabel}
        </dd>
      </dl>
      <div data-testid="shell-switches" className="flex flex-wrap items-center justify-center gap-3">
        <LanguageToggle
          testId="shell-language"
          labels={{ group: t('language.group'), fr: t('language.fr'), ar: t('language.ar') }}
        />
        <ThemeToggle
          testId="shell-theme"
          labels={{
            group: t('theme.group'),
            light: t('theme.light'),
            dark: t('theme.dark'),
            system: t('theme.system'),
          }}
        />
      </div>
    </main>
  )
}
