// A class's written exams, the professor's side (WE-T01). A written exam is a
// manual column of the gradebook: its marks are the gradebook's cells
// (setGrade), its publication the gradebook's (publishGrades), its changes
// and its deletion the gradebook's column routes (updateColumn,
// deleteColumn). This module lists the exams, creates one and keeps the
// scans of the students' copies (a phone photo or a file).
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { uploadFile } from '../api/files'
import { resizeImage } from '../api/resize-image'
import type { MessageKey } from '../i18n/messages'
import { gradebookKey } from './gradebook-api'

export interface WrittenExamCopy {
  id: string
  member_id: string
  name: string
  mime: string
  size: number
  created_at: string
  /** The download route: a redirect to a signed URL. */
  url: string
}

export interface WrittenExam {
  /** The gradebook column's id. */
  id: string
  class_id: string
  title: string
  category_id: string | null
  max_points: number
  /** An instant: the start of the exam's day in the institution's zone; null: none. */
  date: string | null
  published_at: string | null
  excluded: boolean
  copies_count: number
  students_with_copies: number
  marked: number
  created_at: string
  /** Set on one exam's read and on the writes. */
  copies?: WrittenExamCopy[]
}

export interface WrittenExamInput {
  title: string
  category_id: string | null
  max_points: number
  date: string | null
}

/** The server's limits. */
export const WRITTEN_EXAM_TITLE_MAX = 200
export const WRITTEN_EXAM_COPIES_MAX = 30
export const WRITTEN_EXAM_POINTS_MAX = 1000
/** A photo is shrunk to this many pixels on its long side before upload. */
export const SCAN_MAX_PIXELS = 2400

const root = (classId: string) => `/app/classes/${encodeURIComponent(classId)}/written-exams`
const one = (classId: string, id: string) => `${root(classId)}/${encodeURIComponent(id)}`

export const writtenExamsKey = (classId: string) => ['classes', 'written-exams', classId] as const
export const writtenExamKey = (classId: string, id: string) => ['classes', 'written-exams', classId, id] as const

export const writtenExamsQuery = (classId: string) =>
  queryOptions({
    queryKey: writtenExamsKey(classId),
    queryFn: async ({ signal }) => (await api.get<{ exams: WrittenExam[] }>(root(classId), { signal })).exams,
  })

export const writtenExamQuery = (classId: string, id: string) =>
  queryOptions({
    queryKey: writtenExamKey(classId, id),
    queryFn: async ({ signal }) => (await api.get<{ exam: WrittenExam }>(one(classId, id), { signal })).exam,
  })

/** Keeps a write's answer and reads the list and the gradebook again. */
function stored(qc: QueryClient, classId: string, e: WrittenExam): WrittenExam {
  qc.setQueryData(writtenExamKey(classId, e.id), e)
  void qc.invalidateQueries({ queryKey: writtenExamsKey(classId), exact: true })
  void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
  return e
}

export async function createWrittenExam(qc: QueryClient, classId: string, input: WrittenExamInput) {
  const { exam } = await api.post<{ exam: WrittenExam }>(root(classId), input)
  return stored(qc, classId, exam)
}

/** Shrinks a photo, then signs, uploads and attaches the scan to one student's copy. */
export async function addCopy(qc: QueryClient, classId: string, id: string, memberId: string, file: File) {
  const ready = file.type.startsWith('image/') ? await resizeImage(file, SCAN_MAX_PIXELS) : file
  const f = await uploadFile({ purpose: 'written_exam_copy', file: ready })
  const { exam } = await api.post<{ exam: WrittenExam }>(`${one(classId, id)}/copies`, { member_id: memberId, file_id: f.id })
  return stored(qc, classId, exam)
}

export async function removeCopy(qc: QueryClient, classId: string, id: string, copyId: string) {
  await api.delete(`${one(classId, id)}/copies/${encodeURIComponent(copyId)}`)
  await Promise.all([
    qc.invalidateQueries({ queryKey: writtenExamKey(classId, id) }),
    qc.invalidateQueries({ queryKey: writtenExamsKey(classId), exact: true }),
  ])
}

/** The messages of the codes the server answers. */
export const WRITTEN_EXAM_ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_title: 'writtenExams.error.title',
  invalid_max_points: 'writtenExams.error.points',
  invalid_closes_at: 'writtenExams.error.date',
  invalid_category: 'writtenExams.error.category',
  too_many: 'writtenExams.error.tooMany',
  invalid_member: 'writtenExams.error.member',
  invalid_file_id: 'writtenExams.error.file',
  upload_missing: 'writtenExams.error.file',
  upload_mismatch: 'writtenExams.error.file',
  too_many_copies: 'writtenExams.error.tooManyCopies',
  class_read_only: 'writtenExams.error.readOnly',
  file_too_large: 'items.error.fileTooLarge',
  type_not_allowed: 'items.error.fileType',
  not_found: 'writtenExams.error.gone',
}
