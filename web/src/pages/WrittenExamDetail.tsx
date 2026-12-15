// One written exam, the professor's side (WE-T01): its date, points and
// publication; each active student of the class is a card with their mark
// (the gradebook's cell, typed in the exam's points and saved as it is left)
// and the scans of their copy, added from the phone's camera or as a file.
// The publication, the changes and the deletion are the gradebook's. Writes
// are hidden when the class is read only.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type ChangeEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { formatBytes } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { IconButton } from '../ui/IconButton'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Skeleton } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { FinalSwitch } from '../workspace/FinalSwitch'
import { GRADEBOOK_ERRORS, deleteColumn, entryOf, gradebookQuery, publishGrades, setGrade, unpublishGrades, type BookCell, type BookStudent } from '../workspace/gradebook-api'
import { WRITTEN_EXAM_COPIES_MAX, WRITTEN_EXAM_ERRORS, addCopy, removeCopy, writtenExamQuery, writtenExamsKey, type WrittenExam, type WrittenExamCopy } from '../workspace/written-exams-api'
import { examDay } from './written-exam-shared'

interface Props {
  classId: string
  examId: string
  readOnly: boolean
  onBack: () => void
  onEdit: (e: WrittenExam) => void
}

const points = (v: number) => (Math.round(v * 100) / 100).toString()

export function WrittenExamDetail({ classId, examId, readOnly, onBack, onEdit }: Props) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const exam = useQuery(writtenExamQuery(classId, examId))
  const book = useQuery(gradebookQuery(classId))
  const [confirming, setConfirming] = useState<'delete' | 'withdraw' | null>(null)
  const e = exam.data
  const del = useMutation({
    mutationFn: () => deleteColumn(qc, classId, examId),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: writtenExamsKey(classId) })
      toast.push({ kind: 'success', message: t('writtenExams.deleted') })
      onBack()
    },
  })
  const publish = useMutation({
    mutationFn: async (on: boolean) => {
      if (on) await publishGrades(qc, classId, [examId])
      else await unpublishGrades(qc, classId, [examId])
      await qc.invalidateQueries({ queryKey: writtenExamsKey(classId) })
      return on
    },
    onSuccess: (on) => {
      setConfirming(null)
      toast.push({ kind: 'success', message: t(on ? 'writtenExams.publishedToast' : 'writtenExams.withdrawnToast') })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, GRADEBOOK_ERRORS)) }),
  })
  const back = (
    <button type="button" data-testid="written-exam-back" onClick={onBack} className="inline-flex min-h-11 items-center gap-1.5 self-start text-body-sm font-medium text-accent">
      <Icon testId="written-exam-back-icon" name="chevronLeft" className="size-4 rtl:-scale-x-100" />
      {t('writtenExams.back')}
    </button>
  )
  if (exam.isPending)
    return (
      <div data-testid="written-exam-pending" className="flex min-w-0 flex-col gap-4">
        {back}
        <Skeleton testId="written-exam-loading" className="h-40 rounded-2xl" />
      </div>
    )
  if (exam.isError)
    return (
      <div data-testid="written-exam-failed" className="flex min-w-0 flex-col gap-4">
        {back}
        <FormError testId="written-exam-error" message={t(errorMessageKey(exam.error, WRITTEN_EXAM_ERRORS))} />
      </div>
    )
  const col = book.data?.columns.findIndex((c) => c.id === examId) ?? -1
  const students = book.data?.students ?? []
  const copies = e!.copies ?? []
  const published = e!.published_at !== null
  return (
    <div data-testid="written-exam" className="flex min-w-0 flex-col gap-4">
      {back}
      <div data-testid="written-exam-head" className="flex flex-wrap items-start justify-between gap-3">
        <div data-testid="written-exam-head-text" className="min-w-0 flex-1 basis-64">
          <div data-testid="written-exam-title-row" className="flex flex-wrap items-center gap-2">
            <h2 data-testid="written-exam-title" dir="auto" className="break-words text-title-root md:text-title-1">
              {e!.title}
            </h2>
            <Badge testId="written-exam-state" tone={published ? 'success' : 'neutral'}>
              {t(published ? 'writtenExams.marksState.published' : 'writtenExams.marksState.draft')}
            </Badge>
          </div>
          <p data-testid="written-exam-when" className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-body-sm text-fg-muted tabular-nums">
            <span data-testid="written-exam-date" className="inline-flex items-center gap-1.5">
              <Icon testId="written-exam-when-icon" name="calendar" className="size-4" />
              {examDay(t, fmt, e!)}
            </span>
            <span data-testid="written-exam-points">{t('writtenExams.points', { points: fmt.number(e!.max_points) })}</span>
          </p>
          <p data-testid="written-exam-hint" className="mt-2 text-body-sm text-fg-secondary">
            {t(published ? 'writtenExams.publishedHint' : 'writtenExams.draftHint')}
          </p>
          <FinalSwitch
            testId="written-exam-final"
            classId={classId}
            columnId={examId}
            readOnly={readOnly}
            onChanged={() => void qc.invalidateQueries({ queryKey: writtenExamsKey(classId) })}
            className="mt-2 max-w-md"
          />
        </div>
        {!readOnly && (
          <div data-testid="written-exam-actions" className="flex flex-wrap gap-2 max-md:w-full">
            {published ? (
              <Button testId="written-exam-withdraw" variant="secondary" icon="eyeOff" className="max-md:flex-1" onClick={() => setConfirming('withdraw')}>
                {t('writtenExams.withdraw')}
              </Button>
            ) : (
              <Button testId="written-exam-publish" icon="send" className="max-md:flex-1" loading={publish.isPending} disabled={e!.marked === 0} onClick={() => publish.mutate(true)}>
                {t('writtenExams.publish')}
              </Button>
            )}
            <Button testId="written-exam-edit" variant="secondary" icon="pencil" className="max-md:flex-1" onClick={() => onEdit(e!)}>
              {t('common.edit')}
            </Button>
            <Button testId="written-exam-delete" variant="danger-outline" icon="trash" className="max-md:flex-1" onClick={() => setConfirming('delete')}>
              {t('common.delete')}
            </Button>
          </div>
        )}
      </div>
      {readOnly && (
        <p data-testid="written-exam-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('writtenExams.readOnly')}
        </p>
      )}
      <Card testId="written-exam-students" as="section" aria-labelledby="written-exam-students-title" className="flex flex-col gap-3">
        <div data-testid="written-exam-students-head" className="flex flex-wrap items-center justify-between gap-2">
          <h3 id="written-exam-students-title" data-testid="written-exam-students-title" className="text-title-3">
            {t('writtenExams.students.title', { count: students.length })}
          </h3>
          <span data-testid="written-exam-students-summary" className="text-body-sm text-fg-muted tabular-nums">
            {t('writtenExams.students.summary', { marked: fmt.number(e!.marked), total: fmt.number(students.length), copies: fmt.number(e!.students_with_copies) })}
          </span>
        </div>
        {book.isPending ? (
          <Skeleton testId="written-exam-students-loading" className="h-32 rounded-xl" />
        ) : book.isError ? (
          <FormError testId="written-exam-students-error" message={t(errorMessageKey(book.error, GRADEBOOK_ERRORS))} />
        ) : students.length === 0 ? (
          <p data-testid="written-exam-students-empty" className="text-body-sm text-fg-muted">
            {t('writtenExams.students.empty')}
          </p>
        ) : (
          <ul data-testid="written-exam-students-list" className="flex flex-col divide-y divide-border">
            {students.map((s) => (
              <StudentRow
                key={s.member_id}
                classId={classId}
                exam={e!}
                student={s}
                cell={col >= 0 ? s.cells[col] : undefined}
                copies={copies.filter((c) => c.member_id === s.member_id)}
                readOnly={readOnly}
              />
            ))}
          </ul>
        )}
      </Card>
      <ConfirmModal
        testId="written-exam-delete-confirm"
        open={confirming === 'delete'}
        title={t('writtenExams.deleteTitle', { title: e!.title })}
        body={t('writtenExams.deleteBody')}
        confirmLabel={t('common.delete')}
        pending={del.isPending}
        error={del.isError ? t(errorMessageKey(del.error, GRADEBOOK_ERRORS)) : undefined}
        onConfirm={() => del.mutate()}
        onClose={() => setConfirming(null)}
      />
      <ConfirmModal
        testId="written-exam-withdraw-confirm"
        open={confirming === 'withdraw'}
        title={t('gradebook.publish.withdrawTitle', { title: e!.title })}
        body={t('gradebook.publish.withdrawBody')}
        confirmLabel={t('writtenExams.withdraw')}
        pending={publish.isPending}
        onConfirm={() => publish.mutate(false)}
        onClose={() => setConfirming(null)}
      />
    </div>
  )
}

interface RowProps {
  classId: string
  exam: WrittenExam
  student: BookStudent
  cell: BookCell | undefined
  copies: WrittenExamCopy[]
  readOnly: boolean
}

function StudentRow({ classId, exam, student, cell, copies, readOnly }: RowProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const photo = useRef<HTMLInputElement>(null)
  const file = useRef<HTMLInputElement>(null)
  const id = `written-exam-student-${student.member_id}`
  const saved = cell?.points !== undefined ? points(cell.points) : ''
  // The mark as typed; null: the saved one.
  const [typed, setTyped] = useState<string | null>(null)
  const text = typed ?? saved
  const entry = entryOf(text, exam.max_points)
  const mark = useMutation({
    mutationFn: (value: number | null) => setGrade(qc, classId, exam.id, student.member_id, value),
    onSuccess: () => {
      setTyped(null)
      void qc.invalidateQueries({ queryKey: writtenExamsKey(classId) })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, GRADEBOOK_ERRORS)) }),
  })
  const add = useMutation({
    mutationFn: (f: File) => addCopy(qc, classId, exam.id, student.member_id, f),
    onSuccess: () => toast.push({ kind: 'success', message: t('writtenExams.copies.added') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, WRITTEN_EXAM_ERRORS)) }),
  })
  const remove = useMutation({
    mutationFn: (copyId: string) => removeCopy(qc, classId, exam.id, copyId),
    onSuccess: () => toast.push({ kind: 'success', message: t('writtenExams.copies.removed') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, WRITTEN_EXAM_ERRORS)) }),
  })
  const commit = () => {
    if (typed === null || text === saved || entry === undefined || mark.isPending) return
    mark.mutate(entry)
  }
  const full = copies.length >= WRITTEN_EXAM_COPIES_MAX
  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    const list = Array.from(e.target.files ?? [])
    e.target.value = ''
    // One scan after the other: each answer replaces the exam.
    void list.slice(0, WRITTEN_EXAM_COPIES_MAX - copies.length).reduce((p, f) => p.then(() => add.mutateAsync(f).then(() => undefined, () => undefined)), Promise.resolve())
  }
  return (
    <li data-testid={id} className="flex flex-col gap-2.5 py-3">
      <div data-testid={`${id}-head`} className="flex flex-wrap items-end gap-3">
        <span data-testid={`${id}-who`} className="flex min-w-0 flex-1 basis-48 items-center gap-2.5 self-center">
          <Avatar testId={`${id}-avatar`} name={student.name} toneKey={student.member_id} size={32} />
          <span data-testid={`${id}-name`} dir="auto" className="min-w-0 break-words text-body font-medium">
            {student.name}
          </span>
          {cell?.overridden && (
            <Badge testId={`${id}-overridden`} tone="warning">
              {t('writtenExams.overridden')}
            </Badge>
          )}
        </span>
        <div data-testid={`${id}-mark-slot`} className="w-32 shrink-0">
          <Input
            testId={`${id}-mark`}
            label={t('writtenExams.mark', { max: points(exam.max_points) })}
            inputMode="decimal"
            dir="ltr"
            value={text}
            disabled={readOnly || mark.isPending}
            error={entry === undefined ? t('writtenExams.markError', { max: points(exam.max_points) }) : undefined}
            onChange={(ev) => setTyped(ev.target.value)}
            onBlur={commit}
            onKeyDown={(ev) => {
              if (ev.key === 'Enter') {
                ev.preventDefault()
                commit()
              }
            }}
          />
        </div>
      </div>
      {copies.length > 0 && (
        <ul data-testid={`${id}-copies`} aria-label={t('writtenExams.copies.of', { name: student.name })} className="flex flex-col gap-1 ps-10">
          {copies.map((c, i) => (
            <li key={c.id} data-testid={`${id}-copy-${c.id}`} className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <Icon testId={`${id}-copy-${c.id}-icon`} name={c.mime.startsWith('image/') ? 'image' : 'file'} className="size-4 shrink-0 text-fg-muted" />
              <a
                data-testid={`${id}-copy-${c.id}-open`}
                href={c.url}
                target="_blank"
                rel="noopener"
                aria-label={t('writtenExams.copies.open', { n: i + 1, name: student.name })}
                className="inline-flex min-h-11 min-w-0 flex-1 basis-40 items-center break-all text-body-sm font-medium text-accent hover:underline"
              >
                {t('writtenExams.copies.page', { n: i + 1 })}
              </a>
              <span data-testid={`${id}-copy-${c.id}-meta`} className="text-caption text-fg-muted">
                {[formatBytes(fmt, c.size), fmt.date(c.created_at)].join(' · ')}
              </span>
              {!readOnly && (
                <IconButton testId={`${id}-copy-${c.id}-remove`} label={t('writtenExams.copies.remove', { n: i + 1, name: student.name })} icon="trash" tone="danger" disabled={remove.isPending} onClick={() => remove.mutate(c.id)} />
              )}
            </li>
          ))}
        </ul>
      )}
      {!readOnly && (
        <div data-testid={`${id}-add`} className="flex flex-wrap gap-2 ps-10">
          <input ref={photo} type="file" accept="image/*" capture="environment" data-testid={`${id}-photo-input`} className="sr-only" tabIndex={-1} aria-label={t('writtenExams.copies.photo')} onChange={pick} />
          <input ref={file} type="file" accept="image/*,application/pdf,.pdf" multiple data-testid={`${id}-file-input`} className="sr-only" tabIndex={-1} aria-label={t('writtenExams.copies.file')} onChange={pick} />
          <Button testId={`${id}-photo`} size="sm" variant="secondary" icon="image" disabled={full} loading={add.isPending} onClick={() => photo.current?.click()}>
            {t('writtenExams.copies.photo')}
          </Button>
          <Button testId={`${id}-file`} size="sm" variant="ghost" icon="upload" disabled={full || add.isPending} onClick={() => file.current?.click()}>
            {t('writtenExams.copies.file')}
          </Button>
        </div>
      )}
    </li>
  )
}
