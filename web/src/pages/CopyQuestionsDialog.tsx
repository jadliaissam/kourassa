// "Copier depuis un autre cours" on the question bank (M10-T04c2): pick one of
// the professor's other courses, or a course shared with them at `copy` or
// `edit`, tick its active questions, copy them into this bank. Native
// checkboxes and a select: keyboard-accessible as they are.
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { sourceLabel, useCopySources } from '../workspace/copy-sources'
import { bankKey, bankQuery, COPY_QUESTIONS_MAX, copyQuestions, excerptText } from '../workspace/questions-api'

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_source: 'copy.error.source',
  invalid_selection: 'qcopy.error.selection',
  too_large: 'qcopy.error.tooLarge',
  too_many: 'qcopy.error.tooMany',
  file_gone: 'copy.error.fileGone',
  forbidden: 'copy.error.forbidden',
  not_found: 'copy.error.sourceGone',
}

const ID = 'copy-questions'

export function CopyQuestionsDialog({ courseId, open, onClose }: { courseId: string; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [source, setSource] = useState('')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const courses = useCopySources(courseId, open)
  const bank = useInfiniteQuery({ ...bankQuery(source, {}), enabled: open && source !== '' })
  const questions = bank.data?.pages.flatMap((p) => p.questions) ?? []
  const close = () => {
    setSource('')
    setPicked(new Set())
    copy.reset()
    onClose()
  }
  const copy = useMutation({
    mutationFn: () => copyQuestions(qc, courseId, source, [...picked]),
    onSuccess: (c) => {
      const { questions: n } = c.copied
      toast.push({ kind: 'success', message: n > 0 ? t('qcopy.done', { count: n }) : t('qcopy.nothing') })
      if (c.skipped.existing + c.skipped.retired > 0) toast.push({ kind: 'info', message: t('qcopy.skipped', { existing: c.skipped.existing, retired: c.skipped.retired }) })
      close()
    },
    // The source may have changed meanwhile: show it as it is.
    onError: () => void qc.invalidateQueries({ queryKey: bankKey(source) }),
  })
  const toggle = (id: string) =>
    setPicked((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  const tooMany = picked.size > COPY_QUESTIONS_MAX
  return (
    <Modal
      testId={ID}
      open={open}
      onClose={close}
      busy={copy.isPending}
      title={t('qcopy.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${ID}-cancel`} variant="ghost" disabled={copy.isPending} onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${ID}-submit`} disabled={picked.size === 0 || tooMany} loading={copy.isPending} onClick={() => copy.mutate()}>
            {t('copy.submit')}
          </Button>
        </>
      }
    >
      <div data-testid={`${ID}-content`} className="flex flex-col gap-4">
        <p data-testid={`${ID}-hint`} className="text-sm text-fg-muted">
          {t('qcopy.hint')}
        </p>
        {courses.pending ? (
          <SkeletonText testId={`${ID}-courses-loading`} lines={1} />
        ) : courses.error ? (
          <FormError testId={`${ID}-courses-error`} message={t(errorMessageKey(courses.error))} />
        ) : courses.sources.length === 0 ? (
          <p data-testid={`${ID}-no-courses`} className="text-sm text-fg-muted">
            {t('copy.noCourses')}
          </p>
        ) : (
          <div data-testid={`${ID}-source-row`} className="flex flex-col gap-2">
            <Select
              testId={`${ID}-source`}
              label={t('copy.source')}
              placeholder={t('copy.sourcePlaceholder')}
              value={source}
              options={courses.sources.map((c) => ({ value: c.id, label: sourceLabel(c) }))}
              onChange={(e) => {
                setSource(e.target.value)
                setPicked(new Set())
                copy.reset()
              }}
            />
            {courses.hasMore && (
              <Button testId={`${ID}-more-courses`} variant="ghost" size="sm" className="self-start" loading={courses.fetchingMore} onClick={courses.fetchMore}>
                {t('copy.moreCourses')}
              </Button>
            )}
          </div>
        )}
        {source !== '' &&
          (bank.isPending ? (
            <SkeletonText testId={`${ID}-bank-loading`} lines={3} />
          ) : bank.isError ? (
            <FormError testId={`${ID}-bank-error`} message={t(errorMessageKey(bank.error, ERRORS))} />
          ) : questions.length === 0 ? (
            <p data-testid={`${ID}-empty`} className="text-sm text-fg-muted">
              {t('qcopy.empty')}
            </p>
          ) : (
            <fieldset data-testid={`${ID}-list`} className="flex flex-col gap-2">
              <legend data-testid={`${ID}-legend`} className="mb-2 text-sm font-medium">
                {t('qcopy.pick')}
              </legend>
              <ul data-testid={`${ID}-questions`} className="flex flex-col gap-2">
                {questions.map((q) => (
                  <li key={q.id} data-testid={`${ID}-question-${q.id}-row`} className="flex flex-wrap items-center gap-2">
                    <div data-testid={`${ID}-question-${q.id}-check`} className="min-w-0 flex-1">
                      <Checkbox
                        testId={`${ID}-question-${q.id}`}
                        label={excerptText(q.excerpt) || t('questions.untitled')}
                        checked={picked.has(q.id)}
                        onChange={() => toggle(q.id)}
                        dir="auto"
                      />
                    </div>
                    <Badge testId={`${ID}-question-${q.id}-kind`} tone="brand">
                      {t(`questions.kind.${q.kind}`)}
                    </Badge>
                  </li>
                ))}
              </ul>
              {bank.hasNextPage && (
                <Button testId={`${ID}-more-questions`} variant="ghost" size="sm" className="self-start" loading={bank.isFetchingNextPage} onClick={() => void bank.fetchNextPage()}>
                  {t('orgs.loadMore')}
                </Button>
              )}
            </fieldset>
          ))}
        {tooMany && (
          <p data-testid={`${ID}-too-many`} role="alert" className="text-sm text-danger-fg">
            {t('qcopy.error.pickedTooMany', { count: picked.size })}
          </p>
        )}
        {copy.isError && <FormError testId={`${ID}-error`} message={t(errorMessageKey(copy.error, ERRORS))} />}
      </div>
    </Modal>
  )
}
