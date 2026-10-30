import { SignedInShell } from '../app/SignedInShell'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { EmptyState } from '../ui/EmptyState'

/** Professor and student landing until their workspaces exist (M0-T13, M1). */
export function HomePage() {
  const { t } = useI18n()
  return (
    <SignedInShell testId="home-shell" nav={[{ id: 'home', label: t('nav.home'), href: '/home', icon: 'home' }]} activeId="home">
      <PageHeader testId="home-header" title={t('home.title')} />
      <div data-testid="home-card" className="rounded-lg border border-border bg-surface">
        <EmptyState testId="home-empty" title={t('home.emptyTitle')} description={t('home.emptyDescription')} />
      </div>
    </SignedInShell>
  )
}
