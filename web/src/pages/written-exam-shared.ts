// What the written exams' list and detail share (WE-T01).
import type { useI18n } from '../i18n/i18n-context'
import type { useFormat } from '../i18n/time-zone'
import type { WrittenExam } from '../workspace/written-exams-api'

/** The exam's day, read in the institution's zone ("Sans date" without one). */
export function examDay(t: ReturnType<typeof useI18n>['t'], fmt: ReturnType<typeof useFormat>, e: Pick<WrittenExam, 'date'>) {
  return e.date ? fmt.date(e.date) : t('writtenExams.noDate')
}
