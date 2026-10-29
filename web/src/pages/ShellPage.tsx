import { useQuery } from '@tanstack/react-query'

/** Deployed git sha, served by the API at /revision.txt. */
async function fetchRevision(): Promise<string> {
  const res = await fetch('/revision.txt', { cache: 'no-store' })
  if (!res.ok) throw new Error(`revision.txt: HTTP ${res.status}`)
  return (await res.text()).trim()
}

export function ShellPage() {
  const revision = useQuery({ queryKey: ['revision'], queryFn: fetchRevision, staleTime: Infinity })
  const label = revision.isPending ? '…' : revision.isError ? 'unavailable' : revision.data

  return (
    <main
      data-testid="shell-page"
      className="flex min-h-dvh flex-col items-center justify-center gap-3 bg-canvas text-fg"
    >
      <h1 data-testid="shell-wordmark" className="text-4xl font-semibold tracking-tight text-brand">
        Kourassa
      </h1>
      <p data-testid="shell-revision" className="font-mono text-sm text-fg-muted">
        revision <span data-testid="shell-revision-value">{label}</span>
      </p>
    </main>
  )
}
