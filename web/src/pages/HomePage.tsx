import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { SignedInShell } from '../app/SignedInShell'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { EmptyState } from '../ui/EmptyState'

/** Professor and student landing until their workspaces exist (M0-T13, M1). */
export function HomePage() {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  return (
    <SignedInShell testId="home-shell" nav={[{ id: 'home', label: t('nav.home'), href: '/home', icon: 'home' }]} activeId="home">
      <PageHeader testId="home-header" title={t('home.title')} />
      {me?.kind === 'student' && !me.email_verified && (
        <p data-testid="home-verify" role="status" className="mb-4 rounded-lg bg-brand-subtle px-3 py-2 text-sm text-accent">
          {t('student.verifyBanner')}{' '}
          <Link data-testid="home-verify-link" to="/verify-email" className="font-medium underline-offset-2 hover:underline">
            {t('student.verifyNow')}
          </Link>
        </p>
      )}
      <div data-testid="home-card" className="rounded-lg border border-border bg-surface">
        <EmptyState testId="home-empty" title={t('home.emptyTitle')} description={t('home.emptyDescription')} />
      </div>
    </SignedInShell>
  )
}
