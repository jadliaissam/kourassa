import type { ReactNode } from 'react'
import { SignedInShell } from '../app/SignedInShell'
import { useI18n } from '../i18n/i18n-context'

export type AdminSection = 'home' | 'orgs'

/** SignedInShell with the admin console's navigation. */
export function AdminShell({ active, children }: { active: AdminSection; children: ReactNode }) {
  const { t } = useI18n()
  return (
    <SignedInShell
      testId="admin-shell"
      nav={[
        { id: 'home', label: t('nav.adminHome'), href: '/admin', icon: 'home' },
        { id: 'orgs', label: t('nav.orgs'), href: '/admin/orgs', icon: 'building' },
      ]}
      activeId={active}
    >
      {children}
    </SignedInShell>
  )
}
