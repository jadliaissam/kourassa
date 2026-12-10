import { PROFESSOR } from '../test/fakeApi'
import type { Account } from '../auth/session'
import { translate } from '../i18n/translate'
import { describe as shownOf } from './notification-kinds'
import type { Notification } from './notifications-api'

// The M7-T01c kinds: the sentence (fr/ar, with the thing's title), the icon
// and the student's link; a professor never gets a student link.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', active_org_id: 'org-a' }
const n = (kind: string, payload: Record<string, unknown>): Notification => ({
  id: 'n1',
  kind,
  class_id: 'k1',
  payload: { class: 'k1', class_title: 'L3 Info', ...payload },
  created_at: '2026-11-15T10:00:00Z',
  read_at: null,
})
const classPage = { to: '/home/classes/$classId', params: { classId: 'k1' } }
const labPage = { to: '/home/classes/$classId/labs/$labId', params: { classId: 'k1', labId: 'l1' } }

test.each([
  ['quiz.opened', { quiz: 'q1', quiz_title: 'Quiz 1' }, 'Le quiz « Quiz 1 » est ouvert en L3 Info', 'الاختبار «Quiz 1» مفتوح في L3 Info', { ...classPage, hash: 'quizzes' }],
  ['quiz.extension', { quiz: 'q1', quiz_title: 'Quiz 1', minutes: 10 }, 'Temps supplémentaire pour le quiz « Quiz 1 » en L3 Info', 'وقت إضافي للاختبار «Quiz 1» في L3 Info', { ...classPage, hash: 'quizzes' }],
  ['lab.opened', { lab: 'l1', lab_title: 'TP 2' }, 'Le TP « TP 2 » est ouvert en L3 Info', 'العمل التطبيقي «TP 2» مفتوح في L3 Info', labPage],
  ['lab.extension', { lab: 'l1', lab_title: 'TP 2', until: '2026-11-20T10:00:00Z' }, 'Le TP « TP 2 » est rouvert pour vous en L3 Info', 'أُعيد فتح العمل التطبيقي «TP 2» لك في L3 Info', labPage],
  ['lab.feedback', { lab: 'l1', lab_title: 'TP 2', exercise: 'e1', exercise_title: 'Ex 1' }, 'Nouveau retour sur le TP « TP 2 » en L3 Info', 'ملاحظة جديدة على العمل التطبيقي «TP 2» في L3 Info', labPage],
  ['content.released', { section: 's1', section_title: 'Chapitre 3' }, 'Nouveau contenu « Chapitre 3 » en L3 Info', 'محتوى جديد «Chapitre 3» في L3 Info', { ...classPage, hash: 'materials' }],
  ['assignment.extension', { assignment: 'a1', assignment_title: 'Devoir 1', until: '2026-11-20T10:00:00Z' }, 'Délai prolongé pour le devoir « Devoir 1 » en L3 Info', 'تمديد أجل الواجب «Devoir 1» في L3 Info', { ...classPage, hash: 'assignments' }],
  // M7-T02b: the class page at its announcements.
  ['announcement.published', { announcement: 'a1', announcement_title: 'Partiel reporté' }, 'Nouvelle annonce « Partiel reporté » en L3 Info', 'إعلان جديد «Partiel reporté» في L3 Info', { ...classPage, hash: 'announcements' }],
  // PR-T02: the presentations' kinds (bell only).
  ['presentation.assigned', { presentation: 'p1', presentation_title: 'Réseaux' }, 'Vous êtes assigné à l’exposé « Réseaux » en L3 Info', 'أُسند إليك العرض «Réseaux» في L3 Info', { ...classPage, hash: 'presentations' }],
  ['presentation.unassigned', { presentation: 'p1', presentation_title: 'Réseaux' }, 'Vous n’êtes plus assigné à l’exposé « Réseaux » en L3 Info', 'لم تعد مُسندًا إلى العرض «Réseaux» في L3 Info', { ...classPage, hash: 'presentations' }],
  ['presentation.marks_published', { presentation: 'p1', presentation_title: 'Réseaux' }, 'Vos notes de l’exposé « Réseaux » sont publiées en L3 Info', 'نُشرت نقط العرض «Réseaux» في L3 Info', { ...classPage, hash: 'presentations' }],
])('%s: sentence, link', (kind, payload, fr, ar, target) => {
  const x = n(kind, payload)
  const shown = shownOf(x, STUDENT)
  const params = { class: 'L3 Info', item: shown.item }
  expect(translate('fr', shown.key, params)).toBe(fr)
  expect(translate('ar', shown.key, params)).toBe(ar)
  expect(shown.target).toEqual(target)
  expect(shownOf(x, PROFESSOR).target).toBeNull()
})

// UX6-T01s: a bulk release of several sections names none (no empty quotes).
test('content.released with several sections: a title-less sentence with the count, the same link', () => {
  const shown = shownOf(n('content.released', { sections: 3 }), STUDENT)
  const params = { class: 'L3 Info', item: shown.item, ...shown.numbers }
  expect(translate('fr', shown.key, params)).toBe('Nouveaux contenus (3) en L3 Info')
  expect(translate('ar', shown.key, params)).toBe('محتويات جديدة (3) في L3 Info')
  expect(translate('fr', shown.key, params)).not.toContain('«')
  expect(shown.target).toEqual({ ...classPage, hash: 'materials' })
  expect(shownOf(n('content.released', { sections: 3 }), PROFESSOR).target).toBeNull()
  // One section, or a title, keeps the single sentence.
  expect(shownOf(n('content.released', { sections: 1, section_title: 'Chapitre 3' }), STUDENT).key).toBe('notifications.kind.contentReleased')
})

test('a lab notification without its lab id leads to the class’s labs', () => {
  expect(shownOf(n('lab.opened', { lab_title: 'TP 2' }), STUDENT).target).toEqual({ ...classPage, hash: 'labs' })
})

// M7-T07: the absence alerts. The student's lead to the class page at its
// attendance; the professor's to that student's page in the active org.
test('absence.warning and absence.limit: count, limit, the attendance section', () => {
  for (const kind of ['absence.warning', 'absence.limit']) {
    const x = n(kind, { count: 3, limit: 4 })
    const shown = shownOf(x, STUDENT)
    expect(shown.numbers).toEqual({ count: 3, limit: 4 })
    expect(shown.target).toEqual({ ...classPage, hash: 'attendance' })
    expect(shownOf(x, PROFESSOR).target).toBeNull()
  }
  const params = { class: 'L3 Info', count: 1, limit: 2 }
  expect(translate('fr', shownOf(n('absence.warning', {}), STUDENT).key, params)).toBe('Attention, 1 absence non justifiée en L3 Info : la limite est de 2')
  expect(translate('ar', shownOf(n('absence.warning', {}), STUDENT).key, params)).toBe('تنبيه في L3 Info: عدد الغيابات غير المبررة: 1 (الحد: 2)')
  expect(translate('fr', shownOf(n('absence.limit', {}), STUDENT).key, { ...params, count: 1, limit: 1 })).toBe(
    'Limite d’absences atteinte en L3 Info : 1 absence non justifiée (limite : 1)',
  )
  // A malformed payload still renders (no plural throw).
  expect(shownOf(n('absence.limit', { count: 'x' }), STUDENT).numbers).toEqual({ count: 0, limit: 0 })
})

test('absence.limit_reached: the member to name, the student page in the active org', () => {
  const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
  const shown = shownOf(n('absence.limit_reached', { member: 'm1', count: 4, limit: 4 }), PROF)
  expect(shown.member).toBe('m1')
  expect(shown.target).toEqual({ to: '/workspace/$orgId/classes/$classId/students/$memberId', params: { orgId: 'org-a', classId: 'k1', memberId: 'm1' } })
  expect(translate('fr', shown.key, { class: 'L3 Info', student: 'Yassine', count: 4, limit: 4 })).toBe(
    'Yassine a atteint la limite d’absences en L3 Info : 4 absences non justifiées (limite : 4)',
  )
  // Without a member id: the class.
  expect(shownOf(n('absence.limit_reached', { count: 4, limit: 4 }), PROF).target).toEqual({ to: '/workspace/$orgId/classes/$classId', params: { orgId: 'org-a', classId: 'k1' } })
  // A student never gets a professor link.
  expect(shownOf(n('absence.limit_reached', { member: 'm1' }), STUDENT).target).toBeNull()
})

test('chat.reported (M8-T04b): the professor’s class at its "Signalements"; no link for a student', () => {
  const x = n('chat.reported', { channel: 'ch1', message: 'm1', report: 'r1' })
  const prof: Account = { ...PROFESSOR, active_org_id: 'org-a' }
  const shown = shownOf(x, prof)
  expect(shown.icon).toBe('flag')
  expect(translate('fr', shown.key, { class: 'L3 Info', item: '' })).toBe('Un message a été signalé dans la discussion de L3 Info')
  expect(translate('ar', shown.key, { class: 'L3 Info', item: '' })).toBe('أُبلغ عن رسالة في نقاش L3 Info')
  expect(shown.target).toEqual({ to: '/workspace/$orgId/classes/$classId', params: { orgId: 'org-a', classId: 'k1' }, search: { tab: 'discussion', chat: 'reports' } })
  expect(shownOf(x, STUDENT).target).toBeNull()
})

// M11-T02a: a badge earned; bell only, the student's class page.
test.each([
  ['first_checkin', 'Badge « Première présence » obtenu en L3 Info', 'نلت شارة «أول حضور» في L3 Info'],
  ['steady_5', 'Badge « Assidu » obtenu en L3 Info', 'نلت شارة «مواظب» في L3 Info'],
  ['quiz_ace', 'Badge « As du quiz » obtenu en L3 Info', 'نلت شارة «بطل الاختبارات» في L3 Info'],
  ['on_time_3', 'Badge « Toujours à l’heure » obtenu en L3 Info', 'نلت شارة «دائم الالتزام بالمواعيد» في L3 Info'],
  ['reader', 'Badge « Lecteur » obtenu en L3 Info', 'نلت شارة «قارئ» في L3 Info'],
  ['participant', 'Badge « Participant » obtenu en L3 Info', 'نلت شارة «مشارك» في L3 Info'],
])('badge.earned %s: fr and ar sentence with the class, the class page for a student, nowhere for a professor', (badge, fr, ar) => {
  const x = n('badge.earned', { badge })
  const shown = shownOf(x, STUDENT)
  const params = { class: 'L3 Info', item: shown.item }
  expect(shown.icon).toBe('award')
  expect(translate('fr', shown.key, params)).toBe(fr)
  expect(translate('ar', shown.key, params)).toBe(ar)
  expect(shown.target).toEqual(classPage)
  expect(shownOf(x, PROFESSOR).target).toBeNull()
})

test('badge.earned: an unknown or missing badge reads generically, still linking to the class', () => {
  const params = { class: 'L3 Info', item: '' }
  for (const payload of [{ badge: 'later' }, {}]) {
    const shown = shownOf(n('badge.earned', payload), STUDENT)
    expect(translate('fr', shown.key, params)).toBe('Nouveau badge obtenu en L3 Info')
    expect(translate('ar', shown.key, params)).toBe('شارة جديدة في L3 Info')
    expect(shown.target).toEqual(classPage)
  }
})

// UX4-T05s/T06: a reminder from the professor; bell only, the student's class page.
test('student.reminder: fr and ar sentence with the class, the class page for a student, nowhere for a professor', () => {
  const x = n('student.reminder', {})
  const shown = shownOf(x, STUDENT)
  expect(shown.icon).toBe('bell')
  expect(translate('fr', shown.key, { class: 'L3 Info', item: '' })).toBe('Rappel de votre professeur en L3 Info')
  expect(translate('ar', shown.key, { class: 'L3 Info', item: '' })).toBe('تذكير من أستاذك في L3 Info')
  expect(shown.target).toEqual(classPage)
  expect(shownOf(x, { ...PROFESSOR, active_org_id: 'org-a' }).target).toBeNull()
})

// M12-T02b: project milestone bell notifications lead the student to the project page.
test.each([
  [
    'project.milestone_created',
    'flag',
    { project: 'p1', project_title: 'PFE Vision', milestone: 'm1', milestone_title: 'Cahier des charges' },
    'Nouveau jalon « Cahier des charges » dans PFE Vision',
    'معلم جديد «Cahier des charges» في PFE Vision',
  ],
  [
    'project.milestone_due',
    'clock',
    { project: 'p1', project_title: 'PFE Vision', milestone: 'm1', milestone_title: 'Cahier des charges', due_at: '2026-12-01T18:00:00Z' },
    'Échéance mise à jour pour le jalon « Cahier des charges » dans PFE Vision',
    'تم تحديث موعد المعلم «Cahier des charges» في PFE Vision',
  ],
])('%s: fr and ar sentence, project link for student, null for professor', (kind, icon, payload, fr, ar) => {
  const x: Notification = {
    id: 'n-ms',
    kind,
    class_id: null,
    payload,
    created_at: '2026-11-20T10:00:00Z',
    read_at: null,
  }
  const shown = shownOf(x, STUDENT)
  expect(shown.icon).toBe(icon)
  expect(translate('fr', shown.key, { project: 'PFE Vision', item: shown.item })).toBe(fr)
  expect(translate('ar', shown.key, { project: 'PFE Vision', item: shown.item })).toBe(ar)
  expect(shown.target).toEqual({ to: '/home/projects/$projectId', params: { projectId: 'p1' } })
  expect(shownOf(x, { ...PROFESSOR, active_org_id: 'org-a' }).target).toBeNull()
  expect(shownOf({ ...x, payload: { ...payload, project: '' } }, STUDENT).target).toBeNull()
})

// M12-T03b: project meeting bell notifications lead the student to the project page.
test.each([
  [
    'project.meeting_scheduled',
    'calendar',
    { project: 'p1', project_title: 'PFE Vision', meeting: 'mt1', meeting_title: 'Point hebdo', scheduled_at: '2026-12-01T10:00:00Z' },
    'Nouvelle réunion « Point hebdo » dans PFE Vision',
    'اجتماع جديد «Point hebdo» في PFE Vision',
  ],
  [
    'project.meeting_updated',
    'calendar',
    { project: 'p1', project_title: 'PFE Vision', meeting: 'mt1', meeting_title: 'Point hebdo', scheduled_at: '2026-12-02T10:00:00Z', state: 'scheduled' },
    'Réunion « Point hebdo » mise à jour dans PFE Vision',
    'تم تحديث الاجتماع «Point hebdo» في PFE Vision',
  ],
])('%s: fr and ar sentence, project link for student, null for professor', (kind, icon, payload, fr, ar) => {
  const x: Notification = {
    id: 'n-mt',
    kind,
    class_id: null,
    payload,
    created_at: '2026-11-20T10:00:00Z',
    read_at: null,
  }
  const shown = shownOf(x, STUDENT)
  expect(shown.icon).toBe(icon)
  expect(translate('fr', shown.key, { project: 'PFE Vision', item: shown.item })).toBe(fr)
  expect(translate('ar', shown.key, { project: 'PFE Vision', item: shown.item })).toBe(ar)
  expect(shown.target).toEqual({ to: '/home/projects/$projectId', params: { projectId: 'p1' } })
  expect(shownOf(x, { ...PROFESSOR, active_org_id: 'org-a' }).target).toBeNull()
  expect(shownOf({ ...x, payload: { ...payload, project: '' } }, STUDENT).target).toBeNull()
})

// M12-T04b: project report submitted bell notification leads the professor to the project page.
test('project.report_submitted: fr and ar sentence, professor link in active org, null for student', () => {
  const x: Notification = {
    id: 'n-rep',
    kind: 'project.report_submitted',
    class_id: null,
    payload: { project: 'p1', project_title: 'PFE Vision', report: 'r1', rev: 2 },
    created_at: '2026-11-20T10:00:00Z',
    read_at: null,
  }
  const prof: Account = { ...PROFESSOR, active_org_id: 'org-a' }
  const shown = shownOf(x, prof)
  expect(shown.icon).toBe('fileText')
  expect(shown.item).toBe('v2')
  expect(translate('fr', shown.key, { project: 'PFE Vision', item: shown.item })).toBe('Nouveau rapport v2 déposé dans PFE Vision')
  expect(translate('ar', shown.key, { project: 'PFE Vision', item: shown.item })).toBe('تم إيداع تقرير جديد v2 في PFE Vision')
  expect(shown.target).toEqual({ to: '/workspace/$orgId/projects/$projectId', params: { orgId: 'org-a', projectId: 'p1' } })
  expect(shownOf(x, STUDENT).target).toBeNull()
  expect(shownOf(x, { ...PROFESSOR, active_org_id: null }).target).toBeNull()
  expect(shownOf({ ...x, payload: { project: '', project_title: 'PFE Vision', rev: 2 } }, prof).target).toBeNull()
})

// M12-T05b: project report feedback bell notification leads the student to the project page.
test('project.report_feedback: fr and ar sentence, student link, null for professor or missing project', () => {
  const x: Notification = {
    id: 'n-fb',
    kind: 'project.report_feedback',
    class_id: null,
    payload: { project: 'p1', project_title: 'PFE Vision', report: 'r1', rev: 2, status: 'needs_revision' },
    created_at: '2026-11-20T10:00:00Z',
    read_at: null,
  }
  const shown = shownOf(x, STUDENT)
  expect(shown.icon).toBe('message')
  expect(shown.item).toBe('v2')
  expect(translate('fr', shown.key, { project: 'PFE Vision', item: shown.item })).toBe('Nouveau retour sur votre rapport v2 dans PFE Vision')
  expect(translate('ar', shown.key, { project: 'PFE Vision', item: shown.item })).toBe('ملاحظة جديدة على تقريرك v2 في PFE Vision')
  expect(shown.target).toEqual({ to: '/home/projects/$projectId', params: { projectId: 'p1' } })
  expect(shownOf(x, { ...PROFESSOR, active_org_id: 'org-a' }).target).toBeNull()
  expect(shownOf({ ...x, payload: { project: '', project_title: 'PFE Vision', rev: 2 } }, STUDENT).target).toBeNull()
})

// M13-T01b: phd.comment bell notification leads students to /home/phd/$phdId and professors to /workspace/$orgId/phd/$phdId.
test('phd.comment: fr and ar sentence, student and professor links', () => {
  const x: Notification = {
    id: 'n-phd',
    kind: 'phd.comment',
    class_id: null,
    payload: { phd: 'phd-1', phd_title: 'Thèse IA', comment: 'c-1', target_kind: 'record' },
    created_at: '2026-11-25T10:00:00Z',
    read_at: null,
  }
  const shownStudent = shownOf(x, STUDENT)
  expect(shownStudent.icon).toBe('message')
  expect(shownStudent.item).toBe('Thèse IA')
  expect(translate('fr', shownStudent.key, { item: shownStudent.item })).toBe('Nouveau commentaire sur le doctorat « Thèse IA »')
  expect(translate('ar', shownStudent.key, { item: shownStudent.item })).toBe('تعليق جديد على الدكتوراه «Thèse IA»')
  expect(shownStudent.target).toEqual({ to: '/home/phd/$phdId', params: { phdId: 'phd-1' } })

  const prof: Account = { ...PROFESSOR, active_org_id: 'org-a' }
  const shownProf = shownOf(x, prof)
  expect(shownProf.target).toEqual({ to: '/workspace/$orgId/phd/$phdId', params: { orgId: 'org-a', phdId: 'phd-1' } })
  expect(shownOf(x, { ...PROFESSOR, active_org_id: null }).target).toBeNull()
  expect(shownOf({ ...x, payload: { phd: '', phd_title: 'Thèse IA' } }, STUDENT).target).toBeNull()
})

// M13-T02b: the phd.stage bell notification (events: created, completed).
test.each([
  ['phd.stage', { phd: 'phd-1', phd_title: 'Thèse IA', stage: 'st-1', stage_title: 'État de l’art', event: 'created' }, 'flag', 'Nouvelle étape « État de l’art » dans Thèse IA', 'مرحلة جديدة «État de l’art» في Thèse IA'],
  ['phd.stage', { phd: 'phd-1', phd_title: 'Thèse IA', stage: 'st-1', stage_title: 'État de l’art', event: 'completed' }, 'check', 'Étape « État de l’art » terminée dans Thèse IA', 'اكتملت المرحلة «État de l’art» في Thèse IA'],
])('%s: fr and ar sentence, student and professor links', (kind, payload, icon, fr, ar) => {
  const x: Notification = {
    id: 'n-phd-stage',
    kind,
    class_id: null,
    payload,
    created_at: '2026-11-25T10:00:00Z',
    read_at: null,
  }
  const shownStudent = shownOf(x, STUDENT)
  expect(shownStudent.icon).toBe(icon)
  expect(shownStudent.item).toBe('État de l’art')
  expect(translate('fr', shownStudent.key, { phd: 'Thèse IA', item: shownStudent.item })).toBe(fr)
  expect(translate('ar', shownStudent.key, { phd: 'Thèse IA', item: shownStudent.item })).toBe(ar)
  expect(shownStudent.target).toEqual({ to: '/home/phd/$phdId', params: { phdId: 'phd-1' } })

  const prof: Account = { ...PROFESSOR, active_org_id: 'org-a' }
  expect(shownOf(x, prof).target).toEqual({ to: '/workspace/$orgId/phd/$phdId', params: { orgId: 'org-a', phdId: 'phd-1' } })
  expect(shownOf(x, { ...PROFESSOR, active_org_id: null }).target).toBeNull()
  expect(shownOf({ ...x, payload: { ...payload, phd: '' } }, STUDENT).target).toBeNull()
})

// M13-T03b: the phd.report bell notification (events: submitted, updated, reviewed).
test.each([
  ['submitted', 'fileText', 'Nouveau rapport annuel 2025-2026 dans Thèse IA', 'تقرير سنوي جديد 2025-2026 في Thèse IA'],
  ['updated', 'fileText', 'Rapport annuel 2025-2026 mis à jour dans Thèse IA', 'تم تحديث التقرير السنوي 2025-2026 في Thèse IA'],
  ['reviewed', 'check', 'Rapport annuel 2025-2026 évalué dans Thèse IA', 'تم تقييم التقرير السنوي 2025-2026 في Thèse IA'],
])('phd.report %s: fr and ar sentence, student and professor links', (event, icon, fr, ar) => {
  const x: Notification = {
    id: 'n-phd-report',
    kind: 'phd.report',
    class_id: null,
    payload: { phd: 'phd-1', phd_title: 'Thèse IA', report: 'rep-1', year_label: '2025-2026', event },
    created_at: '2026-11-26T10:00:00Z',
    read_at: null,
  }
  const shown = shownOf(x, STUDENT)
  expect(shown.icon).toBe(icon)
  expect(translate('fr', shown.key, { phd: 'Thèse IA', item: shown.item })).toBe(fr)
  expect(translate('ar', shown.key, { phd: 'Thèse IA', item: shown.item })).toBe(ar)
  expect(shown.target).toEqual({ to: '/home/phd/$phdId', params: { phdId: 'phd-1' } })
  expect(shownOf(x, { ...PROFESSOR, active_org_id: 'org-a' }).target).toEqual({
    to: '/workspace/$orgId/phd/$phdId',
    params: { orgId: 'org-a', phdId: 'phd-1' },
  })
})

// H-T03: a cancelled session, with its start (formatted by the bell) and never a reason.
test('attendance.session_cancelled: the sentence fr/ar, the start and the class page', () => {
  const x = n('attendance.session_cancelled', { session: 's1', starts_at: '2026-11-27T09:00:00Z' })
  const shown = shownOf(x, STUDENT)
  const params = { class: 'L3 Info', date: '27/11' }
  expect(translate('fr', shown.key, params)).toBe('La séance du 27/11 en L3 Info est annulée')
  expect(translate('ar', shown.key, params)).toBe('أُلغيت حصة 27/11 في L3 Info')
  expect(shown.date).toBe('2026-11-27T09:00:00Z')
  expect(shown.target).toEqual({ ...classPage, hash: 'attendance' })
  expect(shownOf(x, PROFESSOR).target).toBeNull()
})

test('presentation.status_changed: to the professor, the tab of the class, the student named by id', () => {
  const x = n('presentation.status_changed', { presentation: 'p1', presentation_title: 'Réseaux', status: 'done', member: 'm1' })
  const prof: Account = { ...PROFESSOR, active_org_id: 'org-a' }
  const shown = shownOf(x, prof)
  expect(shown.member).toBe('m1')
  expect(shown.target).toEqual({ to: '/workspace/$orgId/classes/$classId', params: { orgId: 'org-a', classId: 'k1' }, search: { tab: 'presentations' } })
  expect(translate('fr', shown.key, { class: 'L3 Info', item: shown.item, student: 'Ada' })).toBe('Ada a changé le statut de l’exposé « Réseaux » en L3 Info')
  expect(shownOf(x, STUDENT).target).toBeNull()
})

test('survey.closed: a global survey leads the professor to its page, no class in the sentence', () => {
  const x: Notification = { id: 'n2', kind: 'survey.closed', class_id: null, payload: { class: null, class_title: null, survey: 'g1', survey_title: 'Usage', scope: 'global', responses: 4 }, created_at: '2026-12-10T10:00:00Z', read_at: null }
  const prof: Account = { ...PROFESSOR, active_org_id: 'org-a' }
  const shown = shownOf(x, prof)
  expect(shown.target).toEqual({ to: '/workspace/$orgId/surveys/$surveyId', params: { orgId: 'org-a', surveyId: 'g1' } })
  expect(translate('fr', shown.key, { item: shown.item })).toBe('Le sondage « Usage » est clos')
  expect(translate('ar', shown.key, { item: shown.item })).toBe('أُغلق الاستبيان «Usage»')
  expect(shownOf(x, STUDENT).target).toBeNull()
})

test('survey.closed: a class poll leads to the class tab', () => {
  const x = n('survey.closed', { survey: 's1', survey_title: 'Fin de cours', scope: 'class' })
  const shown = shownOf(x, { ...PROFESSOR, active_org_id: 'org-a' })
  expect(shown.target).toEqual({ to: '/workspace/$orgId/classes/$classId', params: { orgId: 'org-a', classId: 'k1' }, search: { tab: 'surveys' } })
  expect(translate('fr', shown.key, { class: 'L3 Info', item: shown.item })).toBe('Le poll « Fin de cours » est clos en L3 Info')
})

test.each([
  ['survey.opened', 'Nouveau poll « Fin de cours » en L3 Info', 'استطلاع جديد «Fin de cours» في L3 Info'],
  ['survey.reminder', 'Le poll « Fin de cours » se termine bientôt en L3 Info : il vous reste à y répondre', 'ينتهي الاستطلاع «Fin de cours» قريبا في L3 Info: لم تجب عنه بعد'],
])('%s: the student sentence says poll and leads to the Polls tab', (kind, fr, ar) => {
  const x = n(kind, { survey: 's1', survey_title: 'Fin de cours', closes_at: '2026-12-12T10:00:00Z' })
  const shown = shownOf(x, STUDENT)
  expect(shown.target).toEqual({ ...classPage, hash: 'surveys' })
  expect(translate('fr', shown.key, { class: 'L3 Info', item: shown.item })).toBe(fr)
  expect(translate('ar', shown.key, { class: 'L3 Info', item: shown.item })).toBe(ar)
  expect(shownOf(x, { ...PROFESSOR, active_org_id: 'org-a' }).target).toBeNull()
})
