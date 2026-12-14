import { useQuery } from '@tanstack/react-query'
import { useI18n } from '../i18n/i18n-context'
import { cn } from '../ui/cn'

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

/** Web and API build shas, so a failed deploy of either is visible. Parts: `-web`, `-api`. */
export function Revisions({ testId, className }: { testId: string; className?: string }) {
  const { t } = useI18n()
  const api = useQuery({ queryKey: ['revision', 'api'], queryFn: fetchApiRevision, staleTime: Infinity })
  const apiLabel = api.isPending ? '…' : api.isError ? t('revision.unavailable') : api.data

  return (
    // Build shas are technical text: always left to right.
    <dl data-testid={testId} dir="ltr" className={cn('grid grid-cols-[auto_1fr] gap-x-2 font-mono text-xs text-fg-muted', className)}>
      <dt data-testid={`${testId}-web-label`}>web</dt>
      <dd data-testid={`${testId}-web`} className="break-all">
        {webRevision()}
      </dd>
      <dt data-testid={`${testId}-api-label`}>api</dt>
      <dd data-testid={`${testId}-api`} className="break-all">
        {apiLabel}
      </dd>
    </dl>
  )
}
