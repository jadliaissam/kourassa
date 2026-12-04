// A page item opened in the chapter (UX6-T03): its title and its Markdown,
// with the student preview under it (the lazy editor, stacked), saved by
// itself after a pause. A reader without the edit role gets the rendered page.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { aiKeysQuery } from '../app/ai-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { useToast } from '../ui/toast-context'
import { SkeletonText } from '../ui/Skeleton'
import { useCourseAccess } from '../workspace/course-access'
import { ITEM_ERRORS, itemQuery, PAGE_MAX, updateItem, uploadCourseFile, type Item } from '../workspace/items-api'
import { readingMinutes } from '../workspace/reading-time'
import { useAutosave } from '../workspace/use-autosave'

const MarkdownEditor = lazy(() => import('../markdown/MarkdownEditor'))
const Markdown = lazy(() => import('../markdown/Markdown'))
const GeneratePageDialog = lazy(() => import('./GeneratePageDialog'))

export function CoursePageEditor({ courseId, item }: { courseId: string; item: Item }) {
  const { t } = useI18n()
  const { canEdit } = useCourseAccess(courseId)
  const page = useQuery(itemQuery(courseId, item.id))
  const id = `item-${item.id}`
  if (page.isPending) return <SkeletonText testId={`${id}-loading`} lines={5} />
  if (page.isError) return <FormError testId={`${id}-error`} message={t(errorMessageKey(page.error, ITEM_ERRORS))} />
  if (!canEdit)
    return (
      <article data-testid={`${id}-readonly`} className="rounded-xl bg-canvas p-4">
        <Suspense fallback={<SkeletonText testId={`${id}-readonly-loading`} lines={6} />}>
          <Markdown testId={`${id}-rendered`} source={page.data.body_md ?? ''} />
        </Suspense>
      </article>
    )
  return <PageBody courseId={courseId} item={page.data} />
}

function PageBody({ courseId, item }: { courseId: string; item: Item }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { owner } = useCourseAccess(courseId)
  const toast = useToast()
  const id = `item-${item.id}`
  // The AI button: the course's owner only (the server answers 404 to a collaborator), never in an impersonation.
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const [aiOpen, setAiOpen] = useState(false)
  const [flash, setFlash] = useState(false)
  const flashTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(flashTimer.current), [])
  const [title, setTitle] = useState(item.title)
  const [body, setBody] = useState(item.body_md ?? '')
  const [saved] = useState({ title: item.title, body })
  const empty = !body.trim()
  // AI off (503) or a failing read: no button, as the other AI screens.
  const keys = useQuery({
    ...aiKeysQuery({ kind: 'own' }),
    enabled: owner && !impersonating && empty,
  })
  const aiReady = owner && !impersonating && keys.isSuccess
  const pasteGenerated = useCallback(
    (markdown: string) => {
      setBody(markdown)
      setAiOpen(false)
      setFlash(true)
      clearTimeout(flashTimer.current)
      flashTimer.current = setTimeout(() => setFlash(false), 1500)
      toast.push({
        message: t('pageAi.done'),
        kind: 'success',
        action: { label: t('pageAi.undo'), onClick: () => setBody('') },
      })
    },
    [toast, t],
  )
  // An empty title is not saved (the server refuses it): the draft waits.
  const draft = { title: title.trim() ? title : saved.title, body }
  const auto = useAutosave(draft, saved, async (v) => {
    await updateItem(qc, courseId, item, { title: v.title, body_md: v.body })
  })
  const status =
    auto.status === 'saved' ? (auto.savedAt ? t('courseContent.autosave.savedAt', { time: fmt.time(auto.savedAt) }) : t('courseContent.autosave.idle')) : t(`courseContent.autosave.${auto.status}`)
  return (
    <div data-testid={`${id}-page`} onBlur={auto.flush} className="flex flex-col gap-3">
      <Input testId={`${id}-page-title`} label={t('items.pageTitle')} value={title} maxLength={200} required onChange={(e) => setTitle(e.target.value)} />
      {empty && aiReady && (
        <div data-testid={`${id}-ai-prompt`} className="flex flex-wrap items-center gap-4 rounded-2xl border-[1.5px] border-dashed border-accent bg-accent-subtle p-4">
          <span data-testid={`${id}-ai-prompt-icon`} aria-hidden="true" className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-surface text-accent">
            <Icon testId={`${id}-ai-prompt-glyph`} name="sparkles" size={22} />
          </span>
          <div data-testid={`${id}-ai-prompt-text`} className="flex min-w-0 flex-1 basis-64 flex-col gap-0.5">
            <p data-testid={`${id}-ai-prompt-title`} className="text-body font-semibold">
              {t('section.aiEmptyTitle')}
            </p>
            <p data-testid={`${id}-ai-prompt-hint`} className="text-body-sm text-fg-muted">
              {t('section.aiEmptyHint')}
            </p>
          </div>
          <Button testId={`${id}-ai-generate`} icon="sparkles" onClick={() => setAiOpen(true)}>
            {t('section.aiGenerate')}
          </Button>
        </div>
      )}
      {aiOpen && (
        <Suspense fallback={null}>
          <GeneratePageDialog courseId={courseId} itemId={item.id} pageTitle={title} ownProviders={keys.data?.map((k) => k.provider) ?? []} onDone={pasteGenerated} onClose={() => setAiOpen(false)} />
        </Suspense>
      )}
      <div data-testid={`${id}-body-wrap`} className={flash ? 'rounded-xl ring-2 ring-accent transition-shadow motion-reduce:transition-none' : 'rounded-xl ring-2 ring-transparent transition-shadow motion-reduce:transition-none'}>
        <Suspense fallback={<SkeletonText testId={`${id}-editor-loading`} lines={8} />}>
          <MarkdownEditor
            testId={`${id}-body`}
            label={t('items.body')}
            value={body}
            maxLength={PAGE_MAX}
            layout="stacked"
            onChange={setBody}
            onImage={owner ? async (file) => (await uploadCourseFile(courseId, file, true)).url : undefined}
            imageError={(err) => t(errorMessageKey(err, ITEM_ERRORS))}
          />
        </Suspense>
      </div>
      <div data-testid={`${id}-status-row`} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 text-caption text-fg-muted">
        <span data-testid={`${id}-autosave`} data-status={auto.status} role="status" className="flex flex-wrap items-center gap-2">
          {status}
          {auto.status === 'error' && (
            <Button testId={`${id}-autosave-retry`} variant="ghost" size="sm" onClick={auto.flush}>
              {t('courseContent.autosave.retry')}
            </Button>
          )}
        </span>
        <span data-testid={`${id}-reading`}>{t('courseContent.reading', { minutes: readingMinutes(body) })}</span>
      </div>
      {auto.status === 'error' && <FormError testId={`${id}-autosave-error`} message={t(errorMessageKey(auto.error, ITEM_ERRORS))} />}
    </div>
  )
}
