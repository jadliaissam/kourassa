// The class's Materials tab for the professor (M2-T06): the course's
// sections and chapters, each hidden / visible now / opening on a date (the
// org's time zone). A chapter shows only while its section does; the badge
// says what the students see now. Under each one, its items with how many of
// the class's current students marked each done (M2-T08).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { Badge } from '../ui/Badge'
import { buttonClasses } from '../ui/button-styles'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { wallClock } from '../workspace/attendance-api'
import {
  classProgressQuery,
  materialsKey,
  materialsQuery,
  setRelease,
  type ItemCount,
  type Prerequisite,
  prerequisitesFor,
  type ReleaseInput,
  type MaterialNode,
  type ReleaseMode,
} from '../workspace/materials-api'

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_opens_at: 'materials.error.date',
  class_read_only: 'class.error.readOnly',
  invalid_prerequisite: 'materials.error.invalidPrerequisite',
  prerequisite_not_earlier: 'materials.error.prerequisiteNotEarlier',
  prerequisite_hidden: 'materials.error.prerequisiteHidden',
  prerequisite_in_use: 'materials.error.prerequisiteInUse',
}

export function MaterialsTab({ classId, readOnly }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const { orgId } = useParams({ strict: false }) as { orgId: string }
  const data = useQuery(materialsQuery(classId))
  // The counts are extra: the release settings show without them.
  const progressQuery = useQuery(classProgressQuery(classId))
  const progress = progressQuery.data
  const progressStatus: 'loading' | 'error' | 'ok' = progressQuery.isError ? 'error' : progressQuery.isPending ? 'loading' : 'ok'
  const bySection = useMemo(() => {
    const m = new Map<string, ItemCount[]>()
    for (const it of progress?.items ?? []) {
      const list = m.get(it.section_id)
      if (list) list.push(it)
      else m.set(it.section_id, [it])
    }
    return m
  }, [progress])
  const prerequisites = (id: string) => prerequisitesFor(data.data?.sections ?? [], bySection, id)
  const counts = (id: string) => (progress ? { items: bySection.get(id) ?? [], students: progress.students } : undefined)
  if (data.isPending) return <SkeletonText testId="materials-loading" lines={4} />
  if (data.isError) return <FormError testId="materials-error" message={t(errorMessageKey(data.error))} />
  const { course_id: courseId, sections } = data.data
  return (
    <section data-testid="materials" aria-labelledby="materials-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="materials-heading" className="flex flex-wrap items-start justify-between gap-3">
        <div data-testid="materials-heading-text">
          <h2 data-testid="materials-title" id="materials-title" className="text-base font-semibold">
            {t('materials.title')}
          </h2>
          <p data-testid="materials-hint" className="text-sm text-fg-muted">
            {t('materials.hint')}
          </p>
          {progress && (
            <p data-testid="materials-progress-hint" className="text-xs text-fg-muted">
              {t('materials.progress.hint')}
            </p>
          )}
          {progressQuery.isError && (
            <p data-testid="materials-progress-error" role="status" className="text-xs text-fg-muted">
              {t('materials.progress.error')}
            </p>
          )}
        </div>
        <Link data-testid="materials-edit-course" to="/workspace/$orgId/courses/$courseId" params={{ orgId, courseId }} className={buttonClasses('secondary', 'sm')}>
          {t('materials.editCourse')}
        </Link>
      </div>
      {sections.length === 0 ? (
        <EmptyState testId="materials-empty" icon="grades" title={t('materials.empty')} />
      ) : (
        <ol data-testid="materials-sections" className="flex flex-col gap-3">
          {sections.map((s) => (
            <li key={s.id} data-testid={`materials-section-${s.id}`} className="rounded-xl border border-border bg-canvas p-3">
              <ReleaseRow key={rowKey(s)} classId={classId} node={s} parentVisible parentHidden={false} readOnly={readOnly} progress={counts(s.id)} prerequisites={prerequisites(s.id)} progressStatus={progressStatus} onRetry={() => void progressQuery.refetch()} />
              {(s.chapters?.length ?? 0) > 0 && (
                <ol data-testid={`materials-chapters-${s.id}`} className="mt-2 flex flex-col gap-2 border-s-2 border-border ps-4">
                  {s.chapters!.map((c) => (
                    <li key={c.id} data-testid={`materials-chapter-${c.id}`}>
                      <ReleaseRow key={rowKey(c)} classId={classId} node={c} parentVisible={s.visible} parentHidden={s.release.mode === 'hidden'} readOnly={readOnly} progress={counts(c.id)} prerequisites={prerequisites(c.id)} progressStatus={progressStatus} onRetry={() => void progressQuery.refetch()} />
                    </li>
                  ))}
                </ol>
              )}
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}

// A row starts over from the server's state whenever it changes (a save, a
// refetch, another tab): the select never shows a setting the server lacks.
const rowKey = (n: MaterialNode) => `${n.id}:${n.release.mode}:${n.release.opens_at ?? ''}:${n.release.prerequisite_item_id ?? ''}`

interface ReleaseRowProps {
  classId: string
  node: MaterialNode
  parentVisible: boolean
  /** The parent's own setting is hidden (an after_item or scheduled parent is not). */
  parentHidden: boolean
  readOnly: boolean
  progress?: { items: ItemCount[]; students: number }
  /** Items of earlier sections the release may wait for. */
  prerequisites: Prerequisite[]
  /** The progress read the candidates come from. */
  progressStatus: 'loading' | 'error' | 'ok'
  onRetry: () => void
}

/** One section or chapter: its setting, what the students see now, and its items' done counts. */
function ReleaseRow(props: ReleaseRowProps) {
  // A scheduled date is the org's wall clock: the row waits for its zone (M7-T09).
  return <WithTimeZone testId={`materials-node-${props.node.id}`}>{(timeZone) => <ReleaseRowIn {...props} timeZone={timeZone} />}</WithTimeZone>
}

function ReleaseRowIn({ classId, node, parentVisible, readOnly, progress, prerequisites, progressStatus, onRetry, parentHidden, timeZone }: ReleaseRowProps & { timeZone: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const id = `materials-node-${node.id}`
  const [mode, setMode] = useState<ReleaseMode>(node.release.mode)
  const saved = node.release.opens_at ? wallClock(node.release.opens_at, timeZone) : ''
  // Separate dates: a scheduled date never becomes an after_item "not before".
  const [date, setDate] = useState(node.release.mode === 'after_item' ? '' : saved)
  const [notBefore, setNotBefore] = useState(node.release.mode === 'after_item' ? saved : '')
  const [prereq, setPrereq] = useState(node.release.prerequisite_item_id ?? '')
  const save = useMutation({
    mutationFn: (next: ReleaseInput) => setRelease(qc, classId, node.id, next),
    onError: (_err, next) => {
      // An immediate mode goes back to what the server has (the error says why); a
      // date or item picker stays open so the professor can correct and retry.
      if (next.mode !== 'scheduled' && next.mode !== 'after_item') setMode(node.release.mode)
      void qc.invalidateQueries({ queryKey: materialsKey(classId) })
    },
  })
  const afterItem = node.release.mode === 'after_item'
  const status: { tone: 'success' | 'warning' | 'neutral'; text: string } = node.visible
    ? { tone: 'success', text: t('materials.status.visible') }
    : node.release.mode !== 'hidden' && parentHidden
      ? { tone: 'neutral', text: t('materials.status.parentHidden') }
      : afterItem
      ? { tone: 'warning', text: t('materials.status.afterItem') }
      : node.release.mode === 'scheduled' && node.release.opens_at && parentVisible
        ? { tone: 'warning', text: t('materials.status.opens', { date: fmt.dateTime(node.release.opens_at) }) }
        : node.release.mode !== 'hidden' && !parentVisible
          ? { tone: 'neutral', text: t('materials.status.parentHidden') }
          : { tone: 'neutral', text: t('materials.status.hidden') }
  // The rule as saved: "S'ouvre après « title »", with its "not before" date.
  const rule = afterItem
    ? node.release.opens_at
      ? t('materials.rule.afterItemDate', { title: node.release.prerequisite_title ?? '', date: fmt.dateTime(node.release.opens_at) })
      : t('materials.rule.afterItem', { title: node.release.prerequisite_title ?? '' })
    : null
  const options = prerequisites.map((p) => ({ value: p.id, label: p.title, group: p.group as string | undefined }))
  // The saved prerequisite stays choosable even if its section is not listed now.
  if (node.release.prerequisite_item_id && !options.some((o) => o.value === node.release.prerequisite_item_id)) {
    options.unshift({ value: node.release.prerequisite_item_id, label: node.release.prerequisite_title ?? '', group: undefined })
  }
  return (
    <div data-testid={id} className="flex flex-col gap-2">
      <div data-testid={`${id}-line`} className="flex flex-wrap items-center gap-2">
        <span data-testid={`${id}-title`} dir="auto" className="min-w-0 flex-1 font-medium">
          {node.title}
          <span data-testid={`${id}-items`} className="ms-2 text-xs font-normal text-fg-muted">
            {t('items.toggle', { count: node.items })}
          </span>
        </span>
        <Badge testId={`${id}-status`} tone={status.tone}>
          {status.text}
        </Badge>
      </div>
      {rule && (
        <p data-testid={`${id}-rule`} dir="auto" className="text-sm text-fg-muted">
          {rule}
        </p>
      )}
      <div data-testid={`${id}-controls`} className="grid gap-2 sm:grid-cols-[minmax(0,14rem)_minmax(0,16rem)_minmax(0,16rem)_auto] sm:items-end">
        <Select
          testId={`${id}-mode`}
          label={t('materials.mode')}
          value={mode}
          disabled={readOnly || save.isPending}
          onChange={(e) => {
            const next = e.target.value as ReleaseMode
            setMode(next)
            // Hidden and visible apply at once; a date or an item waits for its value.
            if (next !== 'scheduled' && next !== 'after_item') save.mutate({ mode: next })
          }}
          options={[
            { value: 'hidden', label: t('materials.mode.hidden') },
            { value: 'visible', label: t('materials.mode.visible') },
            { value: 'scheduled', label: t('materials.mode.scheduled') },
            { value: 'after_item', label: t('materials.mode.afterItem') },
          ]}
        />
        {mode === 'scheduled' && (
          <>
            <Input
              testId={`${id}-date`}
              label={t('materials.opensAt', { zone: timeZone })}
              type="datetime-local"
              value={date}
              disabled={readOnly}
              onChange={(e) => setDate(e.target.value)}
            />
            <Button testId={`${id}-save`} size="sm" disabled={readOnly || !date} loading={save.isPending} onClick={() => save.mutate({ mode: 'scheduled', date })}>
              {t('common.save')}
            </Button>
          </>
        )}
        {mode === 'after_item' && (
          <>
            <Select
              testId={`${id}-prerequisite`}
              label={t('materials.prerequisite')}
              value={prereq}
              disabled={readOnly || save.isPending}
              placeholder={t('materials.prerequisite.placeholder')}
              hint={progressStatus === 'loading' ? t('materials.prerequisite.loading') : progressStatus === 'ok' && options.length === 0 ? t('materials.prerequisite.none') : undefined}
              error={progressStatus === 'error' && options.length === 0 ? t('materials.prerequisite.error') : undefined}
              onChange={(e) => setPrereq(e.target.value)}
              options={options}
            />
            {progressStatus === 'error' && (
              <Button testId={`${id}-prerequisite-retry`} size="sm" variant="secondary" onClick={onRetry}>
                {t('materials.prerequisite.retry')}
              </Button>
            )}
            <Input
              testId={`${id}-date`}
              label={t('materials.notBefore', { zone: timeZone })}
              type="datetime-local"
              value={notBefore}
              disabled={readOnly || save.isPending}
              onChange={(e) => setNotBefore(e.target.value)}
            />
            <Button
              testId={`${id}-save`}
              size="sm"
              disabled={readOnly || !prereq}
              loading={save.isPending}
              onClick={() => save.mutate({ mode: 'after_item', prerequisite: prereq, date: notBefore })}
            >
              {t('common.save')}
            </Button>
          </>
        )}
      </div>
      {save.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(save.error, ERRORS))} />}
      {progress && progress.items.length > 0 && (
        <ul data-testid={`${id}-progress`} className="flex flex-col divide-y divide-border rounded-lg border border-border bg-surface text-sm">
          {progress.items.map((it) => (
            <li key={it.id} data-testid={`materials-item-${it.id}`} className="flex items-baseline justify-between gap-3 px-3 py-1.5">
              <span data-testid={`materials-item-${it.id}-title`} dir="auto" className="min-w-0 truncate">
                {it.title}
              </span>
              <span data-testid={`materials-item-${it.id}-done`} className="shrink-0 text-xs text-fg-muted tabular-nums">
                {t('materials.progress.done', { done: it.done, total: progress.students })}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
