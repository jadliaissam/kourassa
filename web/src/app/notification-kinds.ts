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
  | { to: '/home/classes/$classId'; params: { classId: string }; hash?: string }
  | { to: '/home/classes/$classId/labs/$labId'; params: { classId: string; labId: string } }
  | { to: '/workspace/$orgId/classes/$classId'; params: { orgId: string; classId: string } }

export interface Shown {
  icon: IconName
  key: MessageKey
  /** The thing's title for the sentence's {item} (a quiz, lab, section, assignment); '' when none. */
  item: string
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
  const p = n.payload
  // The student's class page, or one of its labs (M7-T01c).
  const classPage: Target | null = student && classId ? { to: '/home/classes/$classId', params: { classId } } : null
  const labPage = (): Target | null =>
    student && classId && str(p.lab) ? { to: '/home/classes/$classId/labs/$labId', params: { classId, labId: str(p.lab) } } : classPage
  switch (n.kind) {
    case 'grades.published':
      // The class's grades on the Grades tab, never one column (a withdrawn
      // publication leaves the row; the class's grades still exist).
      return { icon: 'grades', key: 'notifications.kind.gradesPublished', item: '', target: student && classId ? { to: '/home/grades', hash: `grades-class-${classId}` } : null }
    case 'join.requested':
      return {
        icon: 'userPlus',
        key: 'notifications.kind.joinRequested',
        item: '',
        target:
          account.kind === 'professor' && classId && account.active_org_id
            ? { to: '/workspace/$orgId/classes/$classId', params: { orgId: account.active_org_id, classId } }
            : null,
      }
    case 'join.approved':
      return { icon: 'check', key: 'notifications.kind.joinApproved', item: '', target: student && classId ? { to: '/home/classes/$classId', params: { classId } } : null }
    case 'join.rejected':
      return { icon: 'close', key: 'notifications.kind.joinRejected', item: '', target: null }
    case 'quiz.opened':
      return { icon: 'play', key: 'notifications.kind.quizOpened', item: str(p.quiz_title), target: classPage }
    case 'quiz.extension':
      return { icon: 'clock', key: 'notifications.kind.quizExtension', item: str(p.quiz_title), target: classPage }
    case 'lab.opened':
      return { icon: 'play', key: 'notifications.kind.labOpened', item: str(p.lab_title), target: labPage() }
    case 'lab.extension':
      return { icon: 'clock', key: 'notifications.kind.labExtension', item: str(p.lab_title), target: labPage() }
    case 'lab.feedback':
      return { icon: 'message', key: 'notifications.kind.labFeedback', item: str(p.lab_title), target: labPage() }
    case 'content.released':
      return { icon: 'classes', key: 'notifications.kind.contentReleased', item: str(p.section_title), target: classPage }
    case 'announcement.published':
      // The class page at its announcements (M7-T02b).
      return {
        icon: 'message',
        key: 'notifications.kind.announcementPublished',
        item: str(p.announcement_title),
        target: student && classId ? { to: '/home/classes/$classId', params: { classId }, hash: 'announcements' } : null,
      }
    case 'assignment.extension':
      return { icon: 'clock', key: 'notifications.kind.assignmentExtension', item: str(p.assignment_title), target: classPage }
    default:
      return { icon: 'inbox', item: '', key: str(n.payload.class_title) ? 'notifications.kind.otherClass' : 'notifications.kind.other', target: null }
  }
}

/** The badge's text: the count, "99+" above 99 (the server counts exactly to 100). */
export function badgeText(unread: number): string {
  return unread > 99 ? '99+' : String(unread)
}

