// What the bell shows for each notification kind (M7-T01b): the icon, the
// sentence's message key and where the item leads. Spec:
// docs/specs/notifications.md.
import type { Account } from '../auth/session'
import type { MessageKey } from '../i18n/messages'
import type { IconName } from '../ui/Icon'
import type { Notification } from './notifications-api'

/** Where an item leads; null: nowhere (it is only marked read). */
type Target =
  | { to: '/home/grades'; hash: string }
  | { to: '/home/classes/$classId'; params: { classId: string } }
  | { to: '/workspace/$orgId/classes/$classId'; params: { orgId: string; classId: string } }

export interface Shown {
  icon: IconName
  key: MessageKey
  target: Target | null
}

export const str = (v: unknown) => (typeof v === 'string' ? v : '')

/**
 * The sentence, icon and link of a notification. A kind the web does not
 * know (a later producer) gets a generic sentence and no link. Links depend
 * on the account's kind, so a notification never leads a professor into the
 * student app or the reverse.
 */
export function describe(n: Notification, account: Account): Shown {
  const classId = n.class_id ?? str(n.payload.class)
  const student = account.kind === 'student'
  switch (n.kind) {
    case 'grades.published':
      // The class's grades on the Grades tab, never one column (a withdrawn
      // publication leaves the row; the class's grades still exist).
      return { icon: 'grades', key: 'notifications.kind.gradesPublished', target: student && classId ? { to: '/home/grades', hash: `grades-class-${classId}` } : null }
    case 'join.requested':
      return {
        icon: 'userPlus',
        key: 'notifications.kind.joinRequested',
        target:
          account.kind === 'professor' && classId && account.active_org_id
            ? { to: '/workspace/$orgId/classes/$classId', params: { orgId: account.active_org_id, classId } }
            : null,
      }
    case 'join.approved':
      return { icon: 'check', key: 'notifications.kind.joinApproved', target: student && classId ? { to: '/home/classes/$classId', params: { classId } } : null }
    case 'join.rejected':
      return { icon: 'close', key: 'notifications.kind.joinRejected', target: null }
    default:
      return { icon: 'inbox', key: str(n.payload.class_title) ? 'notifications.kind.otherClass' : 'notifications.kind.other', target: null }
  }
}

/** The badge's text: the count, "99+" above 99 (the server counts exactly to 100). */
export function badgeText(unread: number): string {
  return unread > 99 ? '99+' : String(unread)
}

