// The class's "Examens écrits" tab, the professor's side (WE-T01): the
// class's written exams with their date, points, copies and marks state; a
// new one is created in a dialog and opens in its detail (WrittenExamDetail),
// where each student's mark is typed and the scans of their copy are added
// (a phone photo or a file). A written exam is a column of the gradebook: its
// marks count in the averages like a lab's or an assignment's. Read only on
// an archived class and under impersonation.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { zonedDayStart } from '../i18n/format'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Skeleton } from '../ui/Skeleton'
import { wallClock } from '../workspace/attendance-api'
import { gradebookQuery, pointsOf, updateColumn } from '../workspace/gradebook-api'
import { WRITTEN_EXAM_ERRORS, WRITTEN_EXAM_TITLE_MAX, createWrittenExam, writtenExamsQuery, type WrittenExam, type WrittenExamInput } from '../workspace/written-exams-api'
import { WrittenExamDetail } from './WrittenExamDetail'
import { examDay } from './written-exam-shared'

export function WrittenExamsTab({ classId, readOnly: archived }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const list = useQuery(writtenExamsQuery(classId))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const [openId, setOpenId] = useState<string | null>(null)
  const [form, setForm] = useState<'new' | WrittenExam | null>(null)
  const items = list.data
  return (
    <section data-testid="written-exams" aria-label={t('class.tab.exams')} aria-busy={list.isFetching} className="flex flex-col gap-4">
      {openId ? (
        <WrittenExamDetail classId={classId} examId={openId} readOnly={readOnly} onBack={() => setOpenId(null)} onEdit={(e) => setForm(e)} />
      ) : (
        <>
          <div data-testid="written-exams-heading" className="flex flex-wrap items-end justify-between gap-3">
            <div data-testid="written-exams-heading-text" className="min-w-0">
              <h2 data-testid="written-exams-title" className="text-title-root md:text-title-1">
                {t('writtenExams.title')}
              </h2>
              {items && items.length > 0 && (
                <p data-testid="written-exams-summary" className="text-body-sm text-fg-muted md:text-body">
                  {t('writtenExams.summary', { count: items.length })}
                </p>
              )}
            </div>
            {!readOnly && (
              <Button testId="written-exams-new" variant="dark" className="max-md:w-full" size="lg" icon="plus" onClick={() => setForm('new')}>
                {t('writtenExams.new')}
              </Button>
            )}
          </div>
          {readOnly && (
            <p data-testid="written-exams-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
              {t('writtenExams.readOnly')}
            </p>
          )}
          {list.isPending ? (
            <div data-testid="written-exams-loading" aria-hidden="true" className="flex flex-col gap-3">
              {[0, 1, 2].map((i) => (
                <Skeleton key={i} testId={`written-exams-loading-row-${i}`} className="h-24 rounded-2xl" />
              ))}
            </div>
          ) : list.isError ? (
            <div data-testid="written-exams-failed" className="flex flex-wrap items-center gap-3">
              <FormError testId="written-exams-error" message={t(errorMessageKey(list.error, WRITTEN_EXAM_ERRORS))} />
              <Button testId="written-exams-retry" size="sm" variant="secondary" onClick={() => void list.refetch()}>
                {t('writtenExams.retry')}
              </Button>
            </div>
          ) : items!.length === 0 ? (
            <EmptyState
              testId="written-exams-empty"
              icon="fileText"
              title={t('writtenExams.empty')}
              description={readOnly ? undefined : t('writtenExams.emptyHint')}
              action={
                readOnly ? undefined : (
                  <Button testId="written-exams-empty-new" icon="plus" onClick={() => setForm('new')}>
                    {t('writtenExams.new')}
                  </Button>
                )
              }
            />
          ) : (
            <ul data-testid="written-exams-list" aria-label={t('writtenExams.listLabel')} className="flex flex-col gap-3">
              {items!.map((e) => (
                <ExamRow key={e.id} e={e} onOpen={() => setOpenId(e.id)} />
              ))}
            </ul>
          )}
        </>
      )}
      {!readOnly && form !== null && (
        <WrittenExamForm
          key={form === 'new' ? 'new' : form.id}
          classId={classId}
          editing={form === 'new' ? null : form}
          onClose={() => setForm(null)}
          onSaved={(id) => {
            setForm(null)
            setOpenId(id)
          }}
        />
      )}
    </section>
  )
}

function ExamRow({ e, onOpen }: { e: WrittenExam; onOpen: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `written-exams-e-${e.id}`
  const marks = e.published_at ? 'published' : e.marked > 0 ? 'draft' : 'none'
  return (
    <li data-testid={id} className="list-none">
      <Card testId={`${id}-card`} variant="section" className="relative flex flex-col gap-2.5 hover:border-border-strong">
        <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
          <button type="button" data-testid={`${id}-open`} onClick={onOpen} dir="auto" className="min-h-11 min-w-0 break-words text-start text-body font-semibold hover:text-accent after:absolute after:inset-0">
            {e.title}
          </button>
          <Badge testId={`${id}-marks`} tone={marks === 'published' ? 'success' : 'neutral'}>
            {t(`writtenExams.marksState.${marks}`)}
          </Badge>
        </div>
        <p data-testid={`${id}-when`} className="flex items-center gap-1.5 text-caption text-fg-muted tabular-nums">
          <Icon testId={`${id}-when-icon`} name="calendar" className="size-3.5" />
          {examDay(t, fmt, e)}
        </p>
        <div data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-body-sm text-fg-secondary">
          <span data-testid={`${id}-points`} className="tabular-nums">
            {t('writtenExams.points', { points: fmt.number(e.max_points) })}
          </span>
          <span data-testid={`${id}-marked`} className="inline-flex items-center gap-1.5">
            <Icon testId={`${id}-marked-icon`} name="grades" className="size-3.5" />
            {t('writtenExams.markedCount', { count: e.marked })}
          </span>
          <span data-testid={`${id}-copies`} className="inline-flex items-center gap-1.5 text-fg-muted">
            <Icon testId={`${id}-copies-icon`} name="paperclip" className="size-3.5" />
            {t('writtenExams.copiesCount', { count: e.students_with_copies })}
          </span>
        </div>
      </Card>
    </li>
  )
}

/** The create and edit dialog: title, category, points and the exam's day (in the institution's zone). */
function WrittenExamForm({ classId, editing, onClose, onSaved }: { classId: string; editing: WrittenExam | null; onClose: () => void; onSaved: (id: string) => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const tz = useTimeZone()
  const book = useQuery(gradebookQuery(classId))
  const categories = book.data?.categories ?? []
  const [title, setTitle] = useState(editing?.title ?? '')
  const [categoryId, setCategory] = useState(editing?.category_id ?? '')
  const [points, setPoints] = useState(String(editing?.max_points ?? 20))
  // The day as typed; untouched (null), an edited one's day is read in the org's zone once it is known.
  const [typed, setTyped] = useState<string | null>(null)
  const day = typed ?? (editing?.date && tz !== null ? wallClock(editing.date, tz).slice(0, 10) : '')
  const [tried, setTried] = useState(false)
  const max = pointsOf(points)
  const date = day === '' || tz === null ? null : (zonedDayStart(day, tz) ?? undefined)
  const ready = tz !== null && title.trim() !== '' && max !== null && date !== undefined
  const save = useMutation({
    mutationFn: async () => {
      const input: WrittenExamInput = { title: title.trim(), category_id: categoryId || null, max_points: max!, date: date ? date.toISOString() : null }
      if (!editing) return (await createWrittenExam(qc, classId, input)).id
      await updateColumn(qc, classId, editing.id, { title: input.title, category_id: input.category_id, max_points: input.max_points, closes_at: input.date })
      await qc.invalidateQueries({ queryKey: ['classes', 'written-exams', classId] })
      return editing.id
    },
    onSuccess: onSaved,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (ready && !save.isPending) save.mutate()
  }
  return (
    <Dialog
      testId="written-exams-form"
      open
      onClose={onClose}
      busy={save.isPending}
      size="lg"
      icon="fileText"
      title={editing ? t('writtenExams.form.editTitle') : t('writtenExams.form.createTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="written-exams-form-cancel" variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="written-exams-form-submit" type="submit" form="written-exams-form-fields" disabled={tz === null} loading={save.isPending}>
            {editing ? t('common.save') : t('writtenExams.form.create')}
          </Button>
        </>
      }
    >
      <form id="written-exams-form-fields" data-testid="written-exams-form-fields" noValidate onSubmit={submit} className="flex flex-col gap-3.5">
        <Input
          testId="written-exams-form-name"
          label={t('writtenExams.form.title')}
          placeholder={t('writtenExams.form.titlePlaceholder')}
          dir="auto"
          value={title}
          maxLength={WRITTEN_EXAM_TITLE_MAX}
          error={tried && !title.trim() ? t('writtenExams.error.title') : undefined}
          onChange={(e) => setTitle(e.target.value)}
        />
        <div data-testid="written-exams-form-grid" className="grid gap-3.5 sm:grid-cols-2">
          <Select
            testId="written-exams-form-category"
            label={t('quizzes.field.category')}
            hint={categoryId === '' ? t('gradebook.column.noCategoryHint') : undefined}
            value={categoryId}
            options={[{ value: '', label: t('quizzes.field.categoryUnset') }, ...categories.map((c) => ({ value: c.id, label: c.name }))]}
            onChange={(e) => setCategory(e.target.value)}
          />
          <Input testId="written-exams-form-points" label={t('writtenExams.form.points')} inputMode="decimal" dir="ltr" value={points} maxLength={8} error={tried && max === null ? t('writtenExams.error.points') : undefined} onChange={(e) => setPoints(e.target.value)} />
        </div>
        {tz === null ? (
          <Skeleton testId="written-exams-form-zone-loading" className="h-16 rounded-xl" />
        ) : (
          <Input testId="written-exams-form-date" type="date" label={t('writtenExams.form.date', { zone: tz })} hint={t('writtenExams.form.dateHint')} value={day} error={tried && date === undefined ? t('writtenExams.error.date') : undefined} onChange={(e) => setTyped(e.target.value)} />
        )}
        {save.isError && (
          <div data-testid="written-exams-form-failed">
            <FormError testId="written-exams-form-error" message={t(errorMessageKey(save.error, WRITTEN_EXAM_ERRORS))} />
          </div>
        )}
      </form>
    </Dialog>
  )
}
