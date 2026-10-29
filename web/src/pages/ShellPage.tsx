import { useQuery } from '@tanstack/react-query'
import { ThemeToggle } from '../ui/ThemeToggle'

// Placeholder copy until the i18n runtime (M0-T07) replaces it.
const THEME_LABELS = { group: 'Thème', light: 'Clair', dark: 'Sombre', system: 'Système' }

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
  const api = useQuery({ queryKey: ['revision', 'api'], queryFn: fetchApiRevision, staleTime: Infinity })
  const apiLabel = api.isPending ? '…' : api.isError ? 'unavailable' : api.data

  return (
    <main
      data-testid="shell-page"
      className="flex min-h-dvh flex-col items-center justify-center gap-3 bg-canvas text-fg"
    >
      <h1 data-testid="shell-wordmark" className="text-4xl font-semibold tracking-tight text-brand">
        Kourassa
      </h1>
      <dl data-testid="shell-revisions" className="grid grid-cols-[auto_1fr] gap-x-2 font-mono text-xs text-fg-muted">
        <dt data-testid="shell-revision-web-label">web</dt>
        <dd data-testid="shell-revision-web" className="break-all">
          {webRevision()}
        </dd>
        <dt data-testid="shell-revision-api-label">api</dt>
        <dd data-testid="shell-revision-api" className="break-all">
          {apiLabel}
        </dd>
      </dl>
      <ThemeToggle testId="shell-theme" labels={THEME_LABELS} />
    </main>
  )
}
