// "Copy from another course" on the course outline (M2-T09): pick one of the
// professor's other courses, tick its sections and chapters, copy. A ticked
// section takes its chapters; a chapter ticked alone becomes a section.
// Native checkboxes and a select: keyboard-accessible as they are.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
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
import { coursesQuery } from '../workspace/courses-api'
import { copySections, sectionsKey, sectionsQuery, type Section } from '../workspace/sections-api'

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_source: 'copy.error.source',
  invalid_selection: 'copy.error.selection',
  too_large: 'copy.error.tooLarge',
  too_many: 'copy.error.tooMany',
  file_gone: 'copy.error.fileGone',
}

/** The most sections and chapters one copy creates (the server's MaxCopySections). */
export const COPY_MAX = 100

const ID = 'copy-sections'

export function CopySectionsDialog({ courseId, open, onClose }: { courseId: string; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [source, setSource] = useState('')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const courses = useInfiniteQuery({ ...coursesQuery, enabled: open })
  const others = (courses.data?.pages.flatMap((p) => p.courses) ?? []).filter((c) => c.id !== courseId)
  const outline = useQuery({ ...sectionsQuery(source), enabled: open && source !== '' })
  const close = () => {
    setSource('')
    setPicked(new Set())
    copy.reset()
    onClose()
  }
  const copy = useMutation({
    mutationFn: () => copySections(qc, courseId, source, [...picked]),
    onSuccess: (c) => {
      toast.push({ kind: 'success', message: t('copy.done', { count: c.sections + c.chapters }) })
      close()
    },
    // Either outline may have changed meanwhile: show both as they are.
    onError: () => {
      void qc.invalidateQueries({ queryKey: sectionsKey(courseId) })
      void qc.invalidateQueries({ queryKey: sectionsKey(source) })
    },
  })
  const toggle = (s: Section) =>
    setPicked((prev) => {
      const next = new Set(prev)
      if (next.has(s.id)) next.delete(s.id)
      else {
        next.add(s.id)
        // A section takes its chapters: they need not be listed too.
        s.chapters?.forEach((c) => next.delete(c.id))
      }
      return next
    })
  const sections = outline.data ?? []
  // What the copy would create: a picked section with its chapters, a chapter alone.
  const planned = sections.reduce(
    (n, s) => n + (picked.has(s.id) ? 1 + (s.chapters?.length ?? 0) : (s.chapters?.filter((c) => picked.has(c.id)).length ?? 0)),
    0,
  )
  const tooMany = planned > COPY_MAX
  return (
    <Modal
      testId={ID}
      open={open}
      onClose={close}
      busy={copy.isPending}
      title={t('copy.title')}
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
          {t('copy.hint')}
        </p>
        {courses.isPending ? (
          <SkeletonText testId={`${ID}-courses-loading`} lines={1} />
        ) : courses.isError ? (
          <FormError testId={`${ID}-courses-error`} message={t(errorMessageKey(courses.error))} />
        ) : others.length === 0 ? (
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
              options={others.map((c) => ({ value: c.id, label: c.title }))}
              onChange={(e) => {
                setSource(e.target.value)
                setPicked(new Set())
                copy.reset()
              }}
            />
            {courses.hasNextPage && (
              <Button
                testId={`${ID}-more-courses`}
                variant="ghost"
                size="sm"
                className="self-start"
                loading={courses.isFetchingNextPage}
                onClick={() => void courses.fetchNextPage()}
              >
                {t('copy.moreCourses')}
              </Button>
            )}
          </div>
        )}
        {source !== '' &&
          (outline.isPending ? (
            <SkeletonText testId={`${ID}-outline-loading`} lines={3} />
          ) : outline.isError ? (
            <FormError testId={`${ID}-outline-error`} message={t(errorMessageKey(outline.error))} />
          ) : sections.length === 0 ? (
            <p data-testid={`${ID}-empty`} className="text-sm text-fg-muted">
              {t('copy.empty')}
            </p>
          ) : (
            <fieldset data-testid={`${ID}-tree`} className="flex flex-col gap-2">
              <legend data-testid={`${ID}-legend`} className="mb-2 text-sm font-medium">
                {t('copy.pick')}
              </legend>
              <ul data-testid={`${ID}-sections`} className="flex flex-col gap-2">
                {sections.map((s) => {
                  const whole = picked.has(s.id)
                  return (
                    <li key={s.id} data-testid={`${ID}-section-${s.id}-row`} className="flex flex-col gap-1.5">
                      <Checkbox
                        testId={`${ID}-section-${s.id}`}
                        label={s.title}
                        hint={t('copy.counts', { count: s.items })}
                        checked={whole}
                        onChange={() => toggle(s)}
                        dir="auto"
                      />
                      {(s.chapters?.length ?? 0) > 0 && (
                        <ul data-testid={`${ID}-chapters-${s.id}`} className="flex flex-col gap-1.5 border-s-2 border-border ps-4">
                          {s.chapters!.map((c) => (
                            <li key={c.id} data-testid={`${ID}-chapter-${c.id}-row`}>
                              <Checkbox
                                testId={`${ID}-chapter-${c.id}`}
                                label={c.title}
                                hint={whole ? t('copy.withSection') : t('copy.counts', { count: c.items })}
                                checked={whole || picked.has(c.id)}
                                disabled={whole}
                                onChange={() => toggle(c)}
                                dir="auto"
                              />
                            </li>
                          ))}
                        </ul>
                      )}
                    </li>
                  )
                })}
              </ul>
            </fieldset>
          ))}
        {tooMany && (
          <p data-testid={`${ID}-too-many`} role="alert" className="text-sm text-danger-fg">
            {t('copy.error.pickedTooMany', { count: planned })}
          </p>
        )}
        {copy.isError && <FormError testId={`${ID}-error`} message={t(errorMessageKey(copy.error, ERRORS))} />}
      </div>
    </Modal>
  )
}
