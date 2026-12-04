// The student materials reader (M2-T07): the released sections and chapters
// of the class's course as an expandable list on the class page, and a reader
// for one page or video. Files open in the phone's viewer (a new tab), links
// in a new tab. Each item can be marked done. Live: content.released,
// content.hidden and content.updated refetch the list and the open item
// (student-materials-api.ts).
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { lazy, Suspense } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { ClassTimeZone } from '../app/ClassTimeZone'
import { StudentShell } from '../app/StudentShell'
import { myClassQuery } from '../auth/student-classes-api'
import { myItemQuery, setItemDone, type StudentItem, type StudentSection } from '../auth/student-materials-api'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { PageHeader } from '../layouts/PageHeader'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { cn } from '../ui/cn'
import { Icon, type IconName } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { VideoEmbed } from '../ui/VideoEmbed'

// The Markdown renderer is a lazy chunk (never in the app shell).
const Markdown = lazy(() => import('../markdown/Markdown'))

const ERRORS: Partial<Record<string, MessageKey>> = { class_read_only: 'class.error.readOnly' }

const KIND_ICON: Record<StudentItem['kind'], IconName> = { page: 'fileText', file: 'file', video: 'video', link: 'link' }

const count = (s: StudentSection): [number, number] =>
  [s, ...(s.chapters ?? [])].reduce<[number, number]>(([d, n], x) => [d + x.items.filter((i) => i.done).length, n + x.items.length], [0, 0])

/** The Materials card of the student's class page; the page runs the query (myMaterialsQuery). */
export function MaterialsCard({ classId, data, readOnly }: { classId: string; data: UseQueryResult<StudentSection[]>; readOnly: boolean }) {
  const { t } = useI18n()
  return (
    <Card testId="student-materials" as="section" aria-labelledby="student-materials-title" padding="none" className="mb-4">
      <h2 data-testid="student-materials-title" id="student-materials-title" className="px-4 py-3 text-heading text-fg md:px-4.5">
        {t('studentClass.section.materials')}
      </h2>
      <div data-testid="student-materials-body" className="border-t border-divider p-4 md:p-4.5">
        {data.isPending ? (
          <SkeletonText testId="student-materials-loading" lines={3} />
        ) : data.isError ? (
          <FormError testId="student-materials-error" message={t(errorMessageKey(data.error))} />
        ) : data.data.length === 0 ? (
          <EmptyState testId="student-materials-empty" icon="fileText" title={t('reader.empty')} />
        ) : (
          <ol data-testid="student-materials-sections" className="flex flex-col gap-3">
            {data.data.map((s, i) => {
              const [done, total] = count(s)
              return (
                <li key={s.id} data-testid={`student-materials-section-${s.id}`}>
                  <details
                    data-testid={`student-materials-section-${s.id}-details`}
                    className="group rounded-xl border border-border bg-surface-subtle"
                    open={i === data.data.length - 1}
                  >
                    <summary
                      data-testid={`student-materials-section-${s.id}-summary`}
                      className="flex cursor-pointer list-none items-center gap-2 px-3 py-3 [&::-webkit-details-marker]:hidden"
                    >
                      <Icon
                        testId={`student-materials-section-${s.id}-chevron`}
                        name="chevronDown"
                        className="size-4 shrink-0 text-fg-muted transition-transform motion-safe:group-open:rotate-180 motion-reduce:transition-none"
                      />
                      <span data-testid={`student-materials-section-${s.id}-title`} dir="auto" className="min-w-0 flex-1 font-medium">
                        {s.title}
                      </span>
                      {total > 0 && (
                        <span data-testid={`student-materials-section-${s.id}-progress`} className="shrink-0 text-xs text-fg-muted tabular-nums">
                          {t('reader.progress', { done, total })}
                        </span>
                      )}
                    </summary>
                    <div data-testid={`student-materials-section-${s.id}-content`} className="flex flex-col gap-3 border-t border-divider px-3 py-3">
                      <ItemList testId={`student-materials-items-${s.id}`} classId={classId} items={s.items} readOnly={readOnly} />
                      {(s.chapters ?? []).map((c) => (
                        <div key={c.id} data-testid={`student-materials-chapter-${c.id}`} className="flex flex-col gap-2 border-s-2 border-border ps-3">
                          <h3 data-testid={`student-materials-chapter-${c.id}-title`} dir="auto" className="text-sm font-semibold">
                            {c.title}
                          </h3>
                          <ItemList testId={`student-materials-items-${c.id}`} classId={classId} items={c.items} readOnly={readOnly} />
                        </div>
                      ))}
                      {total === 0 && (s.chapters ?? []).length === 0 && (
                        <p data-testid={`student-materials-section-${s.id}-empty`} className="text-sm text-fg-muted">
                          {t('items.empty')}
                        </p>
                      )}
                    </div>
                  </details>
                </li>
              )
            })}
          </ol>
        )}
      </div>
    </Card>
  )
}

function ItemList({ testId, classId, items, readOnly }: { testId: string; classId: string; items: StudentItem[]; readOnly: boolean }) {
  if (items.length === 0) return null
  return (
    <ul data-testid={testId} className="flex flex-col gap-1">
      {items.map((item) => (
        <ItemRow key={item.id} classId={classId} item={item} readOnly={readOnly} />
      ))}
    </ul>
  )
}

function ItemRow({ classId, item, readOnly }: { classId: string; item: StudentItem; readOnly: boolean }) {
  const { t } = useI18n()
  const id = `student-item-${item.id}`
  const label = (
    <>
      <Icon testId={`${id}-kind`} name={KIND_ICON[item.kind]} className="size-4 shrink-0 text-fg-muted" />
      <span data-testid={`${id}-title`} dir="auto" className={cn('min-w-0 flex-1 truncate', item.done && 'text-fg-muted')}>
        {item.title}
      </span>
    </>
  )
  const linkClass =
    'flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-lg px-2 transition-colors hover:bg-surface-subtle focus-visible:outline-2 focus-visible:outline-accent motion-reduce:transition-none'
  return (
    <li data-testid={id} className="flex flex-wrap items-center gap-1">
      {item.kind === 'page' || item.kind === 'video' ? (
        <Link data-testid={`${id}-open`} to="/home/classes/$classId/items/$itemId" params={{ classId, itemId: item.id }} className={linkClass}>
          {label}
        </Link>
      ) : (
        <a
          data-testid={`${id}-open`}
          href={item.kind === 'file' ? (item.file?.url ?? '#') : (item.url ?? '#')}
          target="_blank"
          rel="noopener noreferrer"
          className={linkClass}
        >
          {label}
          {item.kind === 'file' && item.file && (
            <span data-testid={`${id}-size`} className="shrink-0 text-xs text-fg-muted">
              {t('items.sizeKb', { size: Math.max(1, Math.round(item.file.size / 1024)) })}
            </span>
          )}
        </a>
      )}
      <DoneToggle classId={classId} item={item} readOnly={readOnly} testId={`${id}-done`} compact />
      {item.unlocks && <UnlocksHint testId={`${id}-unlocks`} />}
    </li>
  )
}

/** M10-T06b: this item is a prerequisite. Never says what it opens (a hidden section reveals nothing). */
function UnlocksHint({ testId }: { testId: string }) {
  const { t } = useI18n()
  return (
    <p data-testid={testId} className="basis-full px-2 text-xs text-fg-muted">
      {t('reader.unlocks')}
    </p>
  )
}

/** Done / not done; the list and the reader share it. */
function DoneToggle({
  classId,
  item,
  readOnly,
  testId,
  compact = false,
}: {
  classId: string
  item: StudentItem
  readOnly: boolean
  testId: string
  compact?: boolean
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const save = useMutation({ mutationFn: (done: boolean) => setItemDone(qc, classId, item.id, done) })
  const name = item.done ? t('reader.undo') : t('reader.markDone')
  const toggle = compact ? (
    <button
      type="button"
      data-testid={testId}
      aria-pressed={item.done}
      aria-label={item.done ? t('reader.undoItem', { title: item.title }) : t('reader.markDoneItem', { title: item.title })}
      title={name}
      disabled={readOnly || save.isPending}
      onClick={() => save.mutate(!item.done)}
      className={cn(
        'grid size-11 shrink-0 place-items-center rounded-full disabled:opacity-50',
        'focus-visible:outline-2 focus-visible:outline-accent',
        item.done ? 'text-success-fg' : 'text-fg-muted hover:text-fg',
      )}
    >
      <span
        data-testid={`${testId}-box`}
        className={cn('grid size-6 place-items-center rounded-full border-2', item.done ? 'border-success-fg bg-success-subtle' : 'border-border')}
      >
        {item.done && <Icon testId={`${testId}-icon`} name="check" className="size-4" />}
      </span>
    </button>
  ) : (
    <Button
      testId={testId}
      variant={item.done ? 'secondary' : 'primary'}
      aria-pressed={item.done}
      disabled={readOnly}
      loading={save.isPending}
      onClick={() => save.mutate(!item.done)}
    >
      {item.done && <Icon testId={`${testId}-icon`} name="check" className="size-4" />}
      {item.done ? t('reader.done') : t('reader.markDone')}
    </Button>
  )
  return (
    <>
      {toggle}
      {save.isError && !compact && <FormError testId={`${testId}-error`} message={t(errorMessageKey(save.error, ERRORS))} />}
    </>
  )
}

/** One released page (rendered) or video (inline), with "Mark as done". */
export function StudentItemPage() {
  // The class's dates in its org's zone (M7-T09), the shell's included.
  const { classId } = useParams({ from: '/home/classes/$classId/items/$itemId' })
  return (
    <ClassTimeZone classId={classId}>
      <StudentItemPageIn />
    </ClassTimeZone>
  )
}

function StudentItemPageIn() {
  const { t } = useI18n()
  const { classId, itemId } = useParams({ from: '/home/classes/$classId/items/$itemId' })
  const cls = useQuery(myClassQuery(classId))
  const item = useQuery(myItemQuery(classId, itemId))
  return (
    <StudentShell testId="student-item-shell" activeId="classes">
      <div data-testid="student-item-top" className="mb-2">
        <Link
          data-testid="student-item-back"
          to="/home/classes/$classId"
          params={{ classId }}
          search={{ tab: 'course' }}
          className="inline-flex items-center gap-1 text-sm text-fg-muted hover:text-fg"
        >
          <Icon testId="student-item-back-icon" name="arrowBack" className="size-4 rtl:-scale-x-100" />
          {cls.data?.title ?? t('nav.classes')}
        </Link>
      </div>
      {item.isPending ? (
        <SkeletonText testId="student-item-loading" lines={6} />
      ) : item.isError ? (
        isApiError(item.error) && item.error.status === 404 ? (
          <PageHeader testId="student-item-missing" title={t('items.missing')} />
        ) : (
          <FormError testId="student-item-error" message={t(errorMessageKey(item.error))} />
        )
      ) : (
        <article data-testid="student-item" className="flex flex-col gap-4">
          <PageHeader testId="student-item-header" title={item.data.title} description={item.data.section} />
          {item.data.kind === 'video' && item.data.url ? (
            <VideoEmbed testId="student-item-video" src={item.data.url} title={item.data.title} className="max-w-3xl" />
          ) : item.data.kind === 'page' ? (
            <Card testId="student-item-body" className="sm:p-6">
              <Suspense fallback={<SkeletonText testId="student-item-body-loading" lines={6} />}>
                <Markdown testId="student-item-content" source={item.data.body_md ?? ''} />
              </Suspense>
            </Card>
          ) : null}
          <div data-testid="student-item-actions" className="flex flex-col items-start gap-2">
            <DoneToggle classId={classId} item={item.data} readOnly={cls.data?.read_only ?? false} testId="student-item-done" />
            {item.data.unlocks && <UnlocksHint testId="student-item-unlocks" />}
          </div>
        </article>
      )}
    </StudentShell>
  )
}
