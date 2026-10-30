import { SignedInShell } from '../app/SignedInShell'
import { Revisions } from '../app/Revisions'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { EmptyState } from '../ui/EmptyState'

/** Platform-admin landing; the orgs list replaces the placeholder in M0-T10. */
export function AdminHomePage() {
  const { t } = useI18n()
  return (
    <SignedInShell testId="admin-shell" nav={[{ id: 'home', label: t('nav.adminHome'), href: '/admin', icon: 'home' }]} activeId="home">
      <PageHeader testId="admin-home-header" title={t('admin.home.title')} description={t('admin.home.description')} />
      <div data-testid="admin-home-card" className="rounded-lg border border-border bg-surface">
        <EmptyState testId="admin-home-empty" title={t('admin.home.emptyTitle')} description={t('admin.home.emptyDescription')} />
      </div>
      <div data-testid="admin-home-revisions" className="mt-6">
        <Revisions testId="admin-home-revision" />
      </div>
    </SignedInShell>
  )
}
