import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { SignedInShell } from '../app/SignedInShell'
import type { NavItem } from '../layouts/AppShell'
import { useI18n } from '../i18n/i18n-context'
import { mcpAlertCountQuery } from './mcp-alert-count'

export type AdminSection = 'home' | 'orgs' | 'professors' | 'mcp' | 'audit' | 'feedback'

/** SignedInShell with the admin console's navigation; the AI connector's entry counts its unread alerts (read every minute). */
export function AdminShell({ active, children }: { active: AdminSection; children: ReactNode }) {
  const { t } = useI18n()
  const unread = useQuery(mcpAlertCountQuery).data ?? 0
  const badge: NavItem['badge'] = unread > 0 ? { text: unread > 99 ? '99+' : String(unread), label: t('mcp.alerts.unreadCount', { count: unread }) } : undefined
  return (
    <SignedInShell
      testId="admin-shell"
      nav={[
        { id: 'home', label: t('nav.adminHome'), href: '/admin', icon: 'dashboard' },
        { id: 'orgs', label: t('nav.orgs'), href: '/admin/orgs', icon: 'building' },
        { id: 'professors', label: t('nav.professors'), href: '/admin/professors', icon: 'me' },
        { id: 'mcp', label: t('nav.mcp'), href: '/admin/mcp', icon: 'sparkles', badge },
        { id: 'audit', label: t('nav.audit'), href: '/admin/audit', icon: 'inbox' },
        { id: 'feedback', label: t('nav.feedback'), href: '/admin/feedback', icon: 'message' },
      ]}
      activeId={active}
    >
      {children}
    </SignedInShell>
  )
}
