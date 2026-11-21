import type { ReactNode } from 'react'
import { SignedInShell } from '../app/SignedInShell'
import { useI18n } from '../i18n/i18n-context'

export type AdminSection = 'home' | 'orgs' | 'professors' | 'audit' | 'feedback'

/** SignedInShell with the admin console's navigation. */
export function AdminShell({ active, children }: { active: AdminSection; children: ReactNode }) {
  const { t } = useI18n()
  return (
    <SignedInShell
      testId="admin-shell"
      nav={[
        { id: 'home', label: t('nav.adminHome'), href: '/admin', icon: 'dashboard' },
        { id: 'orgs', label: t('nav.orgs'), href: '/admin/orgs', icon: 'building' },
        { id: 'professors', label: t('nav.professors'), href: '/admin/professors', icon: 'me' },
        { id: 'audit', label: t('nav.audit'), href: '/admin/audit', icon: 'inbox' },
        { id: 'feedback', label: t('nav.feedback'), href: '/admin/feedback', icon: 'message' },
      ]}
      activeId={active}
    >
      {children}
    </SignedInShell>
  )
}
