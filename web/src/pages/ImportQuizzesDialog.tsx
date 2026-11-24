// "Import from another class" on the Quizzes tab (M3-T12): pick another of
// the professor's classes in this org, tick its quizzes, import. They come
// as drafts without dates; another course's questions are copied into this
// class's course bank once. Native select and checkboxes: keyboard-accessible
// as they are.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { classesQuery } from '../workspace/classes-api'
import { IMPORT_MAX, importQuizzes, quizzesKey, quizzesQuery } from '../workspace/quizzes-api'

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_source: 'quizzes.import.error.source',
  invalid_items: 'quizzes.import.error.items',
  too_many: 'quizzes.import.error.tooMany',
  file_gone: 'quizzes.import.error.fileGone',
  not_found: 'quizzes.import.error.gone',
  class_read_only: 'class.error.readOnly',
}

const ID = 'quizzes-import'

export function ImportQuizzesDialog({ classId, open, onClose }: { classId: string; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [source, setSource] = useState('')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const classes = useInfiniteQuery({ ...classesQuery, enabled: open })
  // Every page: the select offers all the professor's other classes. A page
  // that fails stops the reading (the error is shown), it is not asked again.
  const { hasNextPage, isFetchingNextPage, isError: classesFailed, fetchNextPage } = classes
  useEffect(() => {
    if (open && hasNextPage && !isFetchingNextPage && !classesFailed) void fetchNextPage()
  }, [open, hasNextPage, isFetchingNextPage, classesFailed, fetchNextPage])
  const others = (classes.data?.pages.flatMap((p) => p.classes) ?? []).filter((c) => c.id !== classId)
  const quizzes = useQuery({ ...quizzesQuery(source), enabled: open && source !== '' })
  const list = quizzes.data?.quizzes ?? []
  // The ticked quizzes still in the list: one that went meanwhile is not sent (nor counted).
  const chosen = list.filter((q) => picked.has(q.id)).map((q) => q.id)
  const run = useMutation({
    mutationFn: () => importQuizzes(qc, classId, source, chosen),
    onSuccess: ({ copied }) => {
      const done = t('quizzes.import.done', { count: copied.quizzes })
      // The count, then what needs the professor's eye: draws copied (M10-T01b), draws left short, questions left out.
      const notes = [
        copied.pools > 0 ? t('quizzes.import.pools', { count: copied.pools }) : '',
        copied.pools_short > 0 ? t('quizzes.import.poolsShort', { count: copied.pools_short }) : '',
        copied.items_left_out > 0 ? t('quizzes.import.leftOut', { count: copied.items_left_out }) : '',
      ].filter(Boolean)
      toast.push({ kind: 'success', message: [done, ...notes].join(' ') })
      close()
    },
    // Either list may have changed meanwhile: show both as they are.
    onError: () => {
      void qc.invalidateQueries({ queryKey: quizzesKey(classId) })
      void qc.invalidateQueries({ queryKey: quizzesKey(source) })
    },
  })
  function close() {
    setSource('')
    setPicked(new Set())
    run.reset()
    onClose()
  }
  const toggle = (id: string) =>
    setPicked((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  const tooMany = chosen.length > IMPORT_MAX
  return (
    <Modal
      testId={ID}
      open={open}
      onClose={close}
      busy={run.isPending}
      title={t('quizzes.import.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${ID}-cancel`} variant="ghost" disabled={run.isPending} onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${ID}-submit`} disabled={chosen.length === 0 || tooMany} loading={run.isPending} onClick={() => run.mutate()}>
            {t('quizzes.import.submit')}
          </Button>
        </>
      }
    >
      <div data-testid={`${ID}-content`} className="flex flex-col gap-4">
        <p data-testid={`${ID}-hint`} className="text-sm text-fg-muted">
          {t('quizzes.import.hint')}
        </p>
        {classes.isError ? (
          <FormError testId={`${ID}-classes-error`} message={t(errorMessageKey(classes.error))} />
        ) : classes.isPending || hasNextPage ? (
          <SkeletonText testId={`${ID}-classes-loading`} lines={1} />
        ) : others.length === 0 ? (
          <p data-testid={`${ID}-no-classes`} className="text-sm text-fg-muted">
            {t('quizzes.import.noClasses')}
          </p>
        ) : (
          <Select
            testId={`${ID}-source`}
            label={t('quizzes.import.source')}
            placeholder={t('quizzes.import.sourcePlaceholder')}
            value={source}
            disabled={run.isPending}
            options={others.map((c) => ({ value: c.id, label: `${c.title} · ${c.course_title} · ${c.semester_label}` }))}
            onChange={(e) => {
              setSource(e.target.value)
              setPicked(new Set())
              run.reset()
            }}
          />
        )}
        {source !== '' &&
          (quizzes.isPending ? (
            <SkeletonText testId={`${ID}-quizzes-loading`} lines={3} />
          ) : quizzes.isError ? (
            <FormError testId={`${ID}-quizzes-error`} message={t(errorMessageKey(quizzes.error))} />
          ) : list.length === 0 ? (
            <p data-testid={`${ID}-empty`} className="text-sm text-fg-muted">
              {t('quizzes.import.empty')}
            </p>
          ) : (
            <fieldset data-testid={`${ID}-quizzes`} className="flex flex-col gap-2" disabled={run.isPending}>
              <legend data-testid={`${ID}-legend`} className="mb-2 text-sm font-medium">
                {t('quizzes.import.pick')}
              </legend>
              <ul data-testid={`${ID}-list`} className="flex flex-col gap-2">
                {list.map((q) => (
                  <li key={q.id} data-testid={`${ID}-q-${q.id}-row`}>
                    <Checkbox
                      testId={`${ID}-q-${q.id}`}
                      label={q.title}
                      hint={`${t(`quizzes.state.${q.state}`)} · ${t('quizzes.questionsCount', { count: q.questions })}`}
                      checked={picked.has(q.id)}
                      onChange={() => toggle(q.id)}
                      dir="auto"
                    />
                  </li>
                ))}
              </ul>
            </fieldset>
          ))}
        {tooMany && (
          <p data-testid={`${ID}-too-many`} role="alert" className="text-sm text-danger-fg">
            {t('quizzes.import.pickedTooMany', { count: chosen.length })}
          </p>
        )}
        {run.isError && <FormError testId={`${ID}-error`} message={t(errorMessageKey(run.error, ERRORS))} />}
      </div>
    </Modal>
  )
}
