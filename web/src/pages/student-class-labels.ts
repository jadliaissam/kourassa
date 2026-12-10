import type { TranslateFn } from '../i18n/translate'
import type { IconName } from '../ui/Icon'
import type { StudentClassTab } from './student-class-tabs'

export const STUDENT_TAB_ICONS: Record<StudentClassTab, IconName> = {
  overview: 'dashboard',
  discussion: 'message',
  course: 'folder',
  quizzes: 'help',
  assignments: 'clipboardCheck',
  labs: 'code',
  presentations: 'monitor',
  surveys: 'clipboardCheck',
  attendance: 'qr',
  grades: 'grades',
}

/** A tab's name: the professor's class tabs', but "Cours" (the syllabus and the materials). */
export function studentTabLabel(t: TranslateFn, id: StudentClassTab): string {
  return id === 'course' ? t('studentClass.tab.course') : t(`class.tab.${id}`)
}

export interface StudentTabBadge {
  text: string
  label: string
}
