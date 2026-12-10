// What the bell shows for each notification kind (M7-T01b): the icon, the
// sentence's message key and where the item leads. Spec:
// docs/specs/notifications.md.
import type { Account } from '../auth/session'
import type { MessageKey } from '../i18n/messages'
import type { IconName } from '../ui/Icon'
import type { Notification } from './notifications-api'

declare module '@tanstack/history' {
  interface HistoryState {
    /** The bell item that led here (NotificationBell), so a second open of the same link is a navigation too. */
    bell?: string
  }
}

/** Where an item leads; null: nowhere (it is only marked read). */
type Target =
  | { to: '/home/grades'; hash: string }
  | { to: '/home/classes/$classId'; params: { classId: string }; hash?: string }
  | { to: '/home/classes/$classId/labs/$labId'; params: { classId: string; labId: string } }
  | { to: '/home/projects/$projectId'; params: { projectId: string } }
  | { to: '/home/phd/$phdId'; params: { phdId: string } }
  | { to: '/workspace/$orgId/classes/$classId'; params: { orgId: string; classId: string }; search?: { tab: 'discussion'; chat: 'reports' } | { tab: 'presentations' } | { tab: 'surveys' } }
  | { to: '/workspace/$orgId/surveys/$surveyId'; params: { orgId: string; surveyId: string } }
  | { to: '/workspace/$orgId/classes/$classId/students/$memberId'; params: { orgId: string; classId: string; memberId: string } }
  | { to: '/workspace/$orgId/projects/$projectId'; params: { orgId: string; projectId: string } }
  | { to: '/workspace/$orgId/phd/$phdId'; params: { orgId: string; phdId: string } }

export interface Shown {
  icon: IconName
  key: MessageKey
  /** The thing's title for the sentence's {item} (a quiz, lab, section, assignment); '' when none. */
  item: string
  target: Target | null
  /** Numbers for the sentence (the absence alerts' {count} and {limit}). */
  numbers?: { count: number; limit?: number }
  /** An instant for the sentence's {date} (a cancelled session's start). */
  date?: string
  /** The class member the sentence names ({student}), looked up at display time (absence.limit_reached). */
  member?: string
}

const BADGE_KEYS: Record<string, MessageKey | undefined> = {
  first_checkin: 'notifications.kind.badge.first_checkin',
  steady_5: 'notifications.kind.badge.steady_5',
  quiz_ace: 'notifications.kind.badge.quiz_ace',
  on_time_3: 'notifications.kind.badge.on_time_3',
  reader: 'notifications.kind.badge.reader',
  participant: 'notifications.kind.badge.participant',
}

export const str = (v: unknown) => (typeof v === 'string' ? v : '')
const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0)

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
  // The class page at one of its tabs, by the anchor (docs/specs/web-app.md, "Student class page tabs").
  const classAt = (hash: string): Target | null => (classPage ? { ...classPage, hash } : null)
  const labPage = (): Target | null =>
    student && classId && str(p.lab) ? { to: '/home/classes/$classId/labs/$labId', params: { classId, labId: str(p.lab) } } : classAt('labs')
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
      return { icon: 'play', key: 'notifications.kind.quizOpened', item: str(p.quiz_title), target: classAt('quizzes') }
    case 'quiz.extension':
      return { icon: 'clock', key: 'notifications.kind.quizExtension', item: str(p.quiz_title), target: classAt('quizzes') }
    case 'lab.opened':
      return { icon: 'play', key: 'notifications.kind.labOpened', item: str(p.lab_title), target: labPage() }
    case 'lab.extension':
      return { icon: 'clock', key: 'notifications.kind.labExtension', item: str(p.lab_title), target: labPage() }
    case 'lab.feedback':
      return { icon: 'message', key: 'notifications.kind.labFeedback', item: str(p.lab_title), target: labPage() }
    case 'content.released':
      // A bulk release of several sections (UX6-T01s) names none: "Nouveaux contenus (3) en L3".
      if (!str(p.section_title) && num(p.sections) > 1) {
        return { icon: 'classes', key: 'notifications.kind.contentReleasedMany', item: '', target: classAt('materials'), numbers: { count: num(p.sections) } }
      }
      return { icon: 'classes', key: 'notifications.kind.contentReleased', item: str(p.section_title), target: classAt('materials') }
    case 'announcement.published':
      // The class page at its announcements (M7-T02b).
      return {
        icon: 'message',
        key: 'notifications.kind.announcementPublished',
        item: str(p.announcement_title),
        target: student && classId ? { to: '/home/classes/$classId', params: { classId }, hash: 'announcements' } : null,
      }
    case 'assignment.extension':
      return { icon: 'clock', key: 'notifications.kind.assignmentExtension', item: str(p.assignment_title), target: classAt('assignments') }
    // The absence alerts (M7-T07): the student's class page at its
    // attendance; the professor's, that student's page in the class.
    case 'absence.warning':
    case 'absence.limit':
      return {
        icon: 'calendar',
        key: n.kind === 'absence.warning' ? 'notifications.kind.absenceWarning' : 'notifications.kind.absenceLimit',
        item: '',
        numbers: { count: num(p.count), limit: num(p.limit) },
        target: student && classId ? { to: '/home/classes/$classId', params: { classId }, hash: 'attendance' } : null,
      }
    case 'absence.limit_reached': {
      const member = str(p.member)
      const orgId = account.kind === 'professor' ? account.active_org_id : null
      return {
        icon: 'calendar',
        key: 'notifications.kind.absenceLimitReached',
        item: '',
        numbers: { count: num(p.count), limit: num(p.limit) },
        member: member || undefined,
        target:
          orgId && classId
            ? member
              ? { to: '/workspace/$orgId/classes/$classId/students/$memberId', params: { orgId, classId, memberId: member } }
              : { to: '/workspace/$orgId/classes/$classId', params: { orgId, classId } }
            : null,
      }
    }
    case 'attendance.session_cancelled':
      // A session cancelled (H-T01s; bell only). The reason is never sent to students.
      return { icon: 'calendar', key: 'notifications.kind.sessionCancelled', item: '', date: str(p.starts_at) || undefined, target: classAt('attendance') }
    case 'badge.earned': {
      // A badge earned (M11-T02a; bell only, never emailed): the student's class page. The badge's name is in the sentence's own key.
      const known = BADGE_KEYS[str(p.badge)]
      return { icon: 'award', key: known ?? 'notifications.kind.badgeEarned', item: '', target: classPage }
    }
    case 'student.reminder':
      // A reminder from the class's professor (UX4-T05s; bell only, never emailed): the student's class page. Ids and the class title only, no text.
      return { icon: 'bell', key: 'notifications.kind.studentReminder', item: '', target: classPage }
    case 'project.milestone_created':
    case 'project.milestone_due': {
      const projectId = str(p.project)
      return {
        icon: n.kind === 'project.milestone_created' ? 'flag' : 'clock',
        key: n.kind === 'project.milestone_created' ? 'notifications.kind.projectMilestoneCreated' : 'notifications.kind.projectMilestoneDue',
        item: str(p.milestone_title),
        target: student && projectId ? { to: '/home/projects/$projectId', params: { projectId } } : null,
      }
    }
    case 'project.meeting_scheduled':
    case 'project.meeting_updated': {
      const projectId = str(p.project)
      return {
        icon: 'calendar',
        key: n.kind === 'project.meeting_scheduled' ? 'notifications.kind.projectMeetingScheduled' : 'notifications.kind.projectMeetingUpdated',
        item: str(p.meeting_title),
        target: student && projectId ? { to: '/home/projects/$projectId', params: { projectId } } : null,
      }
    }
    case 'project.report_submitted': {
      const projectId = str(p.project)
      const rev = num(p.rev)
      return {
        icon: 'fileText',
        key: 'notifications.kind.projectReportSubmitted',
        item: rev > 0 ? `v${rev}` : '',
        target:
          account.kind === 'professor' && projectId && account.active_org_id
            ? { to: '/workspace/$orgId/projects/$projectId', params: { orgId: account.active_org_id, projectId } }
            : null,
      }
    }
    case 'project.report_feedback': {
      const projectId = str(p.project)
      const rev = num(p.rev)
      return {
        icon: 'message',
        key: 'notifications.kind.projectReportFeedback',
        item: rev > 0 ? `v${rev}` : '',
        target: student && projectId ? { to: '/home/projects/$projectId', params: { projectId } } : null,
      }
    }
    case 'phd.comment': {
      const phdId = str(p.phd)
      return {
        icon: 'message',
        key: 'notifications.kind.phdComment',
        item: str(p.phd_title),
        target: student && phdId
          ? { to: '/home/phd/$phdId', params: { phdId } }
          : account.kind === 'professor' && phdId && account.active_org_id
            ? { to: '/workspace/$orgId/phd/$phdId', params: { orgId: account.active_org_id, phdId } }
            : null,
      }
    }
    case 'phd.stage': {
      const phdId = str(p.phd)
      const completed = str(p.event) === 'completed'
      return {
        icon: completed ? 'check' : 'flag',
        key: completed ? 'notifications.kind.phdStageCompleted' : 'notifications.kind.phdStageCreated',
        item: str(p.stage_title),
        target: student && phdId
          ? { to: '/home/phd/$phdId', params: { phdId } }
          : account.kind === 'professor' && phdId && account.active_org_id
            ? { to: '/workspace/$orgId/phd/$phdId', params: { orgId: account.active_org_id, phdId } }
            : null,
      }
    }
    case 'phd.report': {
      const phdId = str(p.phd)
      const event = str(p.event)
      return {
        icon: event === 'reviewed' ? 'check' : 'fileText',
        key: event === 'reviewed'
          ? 'notifications.kind.phdReportReviewed'
          : event === 'updated'
            ? 'notifications.kind.phdReportUpdated'
            : 'notifications.kind.phdReportSubmitted',
        item: str(p.year_label),
        target: student && phdId
          ? { to: '/home/phd/$phdId', params: { phdId } }
          : account.kind === 'professor' && phdId && account.active_org_id
            ? { to: '/workspace/$orgId/phd/$phdId', params: { orgId: account.active_org_id, phdId } }
            : null,
      }
    }
    case 'phd.deliverable': {
      const phdId = str(p.phd)
      const changed = str(p.event) === 'status_changed'
      return {
        icon: changed ? 'flag' : 'fileText',
        key: changed ? 'notifications.kind.phdDeliverableStatus' : 'notifications.kind.phdDeliverableCreated',
        item: str(p.deliverable_title),
        target: student && phdId
          ? { to: '/home/phd/$phdId', params: { phdId } }
          : account.kind === 'professor' && phdId && account.active_org_id
            ? { to: '/workspace/$orgId/phd/$phdId', params: { orgId: account.active_org_id, phdId } }
            : null,
      }
    }
    case 'chat.reported':
      // A student reported a message (M8-T04b): the class's "Signalements" in the Discussion tab. No body in the payload.
      return {
        icon: 'flag',
        key: 'notifications.kind.chatReported',
        item: '',
        target:
          account.kind === 'professor' && classId && account.active_org_id
            ? { to: '/workspace/$orgId/classes/$classId', params: { orgId: account.active_org_id, classId }, search: { tab: 'discussion', chat: 'reports' } }
            : null,
      }
    case 'presentation.assigned':
    case 'presentation.unassigned':
    case 'presentation.marks_published':
      // Student side (PR-T01s): the class page at its presentations; an unassignment leads there too.
      return {
        icon: n.kind === 'presentation.marks_published' ? 'grades' : 'users',
        key: n.kind === 'presentation.assigned' ? 'notifications.kind.presentationAssigned' : n.kind === 'presentation.unassigned' ? 'notifications.kind.presentationUnassigned' : 'notifications.kind.presentationMarksPublished',
        item: str(p.presentation_title),
        target: classAt('presentations'),
      }
    case 'presentation.status_changed': {
      // To the class's owner: the student ({member}, an id) set a status; never the motif.
      const member = str(p.member)
      return {
        icon: 'flag',
        key: 'notifications.kind.presentationStatusChanged',
        item: str(p.presentation_title),
        member: member || undefined,
        target:
          account.kind === 'professor' && classId && account.active_org_id
            ? { to: '/workspace/$orgId/classes/$classId', params: { orgId: account.active_org_id, classId }, search: { tab: 'presentations' } }
            : null,
      }
    }
    case 'survey.opened':
      return { icon: 'play', key: 'notifications.kind.surveyOpened', item: str(p.survey_title), target: classAt('surveys') }
    case 'survey.reminder':
      return { icon: 'clock', key: 'notifications.kind.surveyReminder', item: str(p.survey_title), target: classAt('surveys') }
    case 'survey.closed': {
      // The owner's survey reached its closing date. A global one (scope global, no class) leads to its page; a class one, to the class's tab.
      const surveyId = str(p.survey)
      const orgId = account.kind === 'professor' ? account.active_org_id : null
      const global = str(p.scope) === 'global'
      return {
        icon: 'stop',
        key: global ? 'notifications.kind.surveyClosedGlobal' : 'notifications.kind.surveyClosed',
        item: str(p.survey_title),
        target:
          orgId && global && surveyId
            ? { to: '/workspace/$orgId/surveys/$surveyId', params: { orgId, surveyId } }
            : orgId && classId
              ? { to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'surveys' } }
              : null,
      }
    }
    default:
      return { icon: 'inbox', item: '', key: str(n.payload.class_title) ? 'notifications.kind.otherClass' : 'notifications.kind.other', target: null }
  }
}

