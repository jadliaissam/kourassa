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
  ['quiz.opened', { quiz: 'q1', quiz_title: 'Quiz 1' }, 'Le quiz « Quiz 1 » est ouvert en L3 Info', 'الاختبار «Quiz 1» مفتوح في L3 Info', classPage],
  ['quiz.extension', { quiz: 'q1', quiz_title: 'Quiz 1', minutes: 10 }, 'Temps supplémentaire pour le quiz « Quiz 1 » en L3 Info', 'وقت إضافي للاختبار «Quiz 1» في L3 Info', classPage],
  ['lab.opened', { lab: 'l1', lab_title: 'TP 2' }, 'Le TP « TP 2 » est ouvert en L3 Info', 'العمل التطبيقي «TP 2» مفتوح في L3 Info', labPage],
  ['lab.extension', { lab: 'l1', lab_title: 'TP 2', until: '2026-11-20T10:00:00Z' }, 'Le TP « TP 2 » est rouvert pour vous en L3 Info', 'أُعيد فتح العمل التطبيقي «TP 2» لك في L3 Info', labPage],
  ['lab.feedback', { lab: 'l1', lab_title: 'TP 2', exercise: 'e1', exercise_title: 'Ex 1' }, 'Nouveau retour sur le TP « TP 2 » en L3 Info', 'ملاحظة جديدة على العمل التطبيقي «TP 2» في L3 Info', labPage],
  ['content.released', { section: 's1', section_title: 'Chapitre 3' }, 'Nouveau contenu « Chapitre 3 » en L3 Info', 'محتوى جديد «Chapitre 3» في L3 Info', classPage],
  ['assignment.extension', { assignment: 'a1', assignment_title: 'Devoir 1', until: '2026-11-20T10:00:00Z' }, 'Délai prolongé pour le devoir « Devoir 1 » en L3 Info', 'تمديد أجل الواجب «Devoir 1» في L3 Info', classPage],
  // M7-T02b: the class page at its announcements.
  ['announcement.published', { announcement: 'a1', announcement_title: 'Partiel reporté' }, 'Nouvelle annonce « Partiel reporté » en L3 Info', 'إعلان جديد «Partiel reporté» في L3 Info', { ...classPage, hash: 'announcements' }],
])('%s: sentence, link', (kind, payload, fr, ar, target) => {
  const x = n(kind, payload)
  const shown = shownOf(x, STUDENT)
  const params = { class: 'L3 Info', item: shown.item }
  expect(translate('fr', shown.key, params)).toBe(fr)
  expect(translate('ar', shown.key, params)).toBe(ar)
  expect(shown.target).toEqual(target)
  expect(shownOf(x, PROFESSOR).target).toBeNull()
})

test('a lab notification without its lab id leads to the class', () => {
  expect(shownOf(n('lab.opened', { lab_title: 'TP 2' }), STUDENT).target).toEqual(classPage)
})
