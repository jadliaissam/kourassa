// A student's "Exposés" tab (PR-T03; docs/specs/presentations.md): the
// presentations assigned to them with their date, room, group and status; a
// detail with the description, the status they may set (a motif for a
// cancellation or an excuse), the files (added and removed while the uploads
// are open; only their own can go) and, once the professor publishes them,
// their own marks. Read only on an archived class and under impersonation.
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { MY_PRESENTATION_ERRORS, addMyResource, removeMyResource, setMyStatus } from '../auth/student-presentations-api'
import { meQuery } from '../auth/session'
import { formatBytes } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Select } from '../ui/Select'
import { Skeleton } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { MOTIF_STATUSES, PRESENTATION_RESOURCES_MAX, PRESENTATION_STATUSES, points, type Presentation, type PresentationStatus } from '../workspace/presentations-api'
import { MotifDialog } from './PresentationDetail'
import { STATUS_TONE, whenText } from './presentation-shared'

/** The page reads the list with the rest of its content (the tab's presence follows it) and hands it here. */
export function StudentPresentationsTab({ classId, data: list, readOnly: archived }: { classId: string; data: UseQueryResult<Presentation[]>; readOnly: boolean }) {
  const { t } = useI18n()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const [openId, setOpenId] = useState<string | null>(null)
  const items = list.data
  const open = items?.find((p) => p.id === openId)
  return (
    <section data-testid="student-presentations" aria-label={t('class.tab.presentations')} aria-busy={list.isFetching} className="flex min-w-0 flex-col gap-4">
      {open ? (
        <Detail classId={classId} p={open} readOnly={readOnly} onBack={() => setOpenId(null)} />
      ) : (
        <>
          <h2 data-testid="student-presentations-title" className="text-title-root md:text-title-1">
            {t('presentations.title')}
          </h2>
          {list.isPending ? (
            <div data-testid="student-presentations-loading" aria-hidden="true" className="flex flex-col gap-3">
              {[0, 1, 2].map((i) => (
                <Skeleton key={i} testId={`student-presentations-loading-${i}`} className="h-24 rounded-xl" />
              ))}
            </div>
          ) : list.isError ? (
            <div data-testid="student-presentations-failed" className="flex flex-wrap items-center gap-3">
              <FormError testId="student-presentations-error" message={t(errorMessageKey(list.error, MY_PRESENTATION_ERRORS))} />
              <Button testId="student-presentations-retry" size="sm" variant="secondary" onClick={() => void list.refetch()}>
                {t('presentations.retry')}
              </Button>
            </div>
          ) : items!.length === 0 ? (
            <EmptyState testId="student-presentations-empty" icon="monitor" title={t('presentations.empty')} description={t('studentPresentations.emptyHint')} />
          ) : (
            <ul data-testid="student-presentations-list" aria-label={t('studentPresentations.listLabel')} className="flex flex-col gap-3">
              {items!.map((p) => (
                <Row key={p.id} p={p} onOpen={() => setOpenId(p.id)} />
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  )
}

function Row({ p, onOpen }: { p: Presentation; onOpen: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `student-presentation-${p.id}`
  return (
    <li data-testid={id} className="min-w-0">
      <Card testId={`${id}-card`} className="flex flex-col gap-2">
        <div data-testid={`${id}-head`} className="flex flex-wrap items-start justify-between gap-2">
          <button type="button" data-testid={`${id}-open`} dir="auto" onClick={onOpen} className="min-h-11 min-w-0 flex-1 basis-48 break-words text-start text-title-3 text-fg hover:underline">
            {p.title}
          </button>
          <Badge testId={`${id}-status`} tone={STATUS_TONE[p.status]}>
            {t(`presentations.status.${p.status}`)}
          </Badge>
        </div>
        <p data-testid={`${id}-when`} className="flex items-center gap-1.5 text-caption text-fg-muted tabular-nums">
          <Icon testId={`${id}-when-icon`} name="calendar" className="size-3.5" />
          {whenText(t, fmt, p)}
        </p>
        <p data-testid={`${id}-names`} dir="auto" className="break-words text-body-sm text-fg-secondary">
          {p.assignees.map((a) => a.name).join(', ')}
        </p>
        {p.marks_published_at && p.totals.length > 0 && (
          <Badge testId={`${id}-total`} tone="success">
            {t('presentations.marks.total', { total: totalText(p), max: points(p.max_total) })}
          </Badge>
        )}
      </Card>
    </li>
  )
}

/** The student's own total, text; "-" when nothing is marked yet. */
const totalText = (p: Presentation) => {
  const mine = p.totals.find((x) => x.member_id === p.assignees.find((a) => a.me)?.member_id) ?? p.totals[0]
  return mine?.total == null ? '-' : points(mine.total)
}

function Detail({ classId, p, readOnly, onBack }: { classId: string; p: Presentation; readOnly: boolean; onBack: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <div data-testid="student-presentation" className="flex min-w-0 flex-col gap-4">
      <button type="button" data-testid="student-presentation-back" onClick={onBack} className="inline-flex min-h-11 items-center gap-1.5 self-start text-body-sm font-medium text-accent">
        <Icon testId="student-presentation-back-icon" name="chevronLeft" className="size-4 rtl:-scale-x-100" />
        {t('presentations.back')}
      </button>
      <div data-testid="student-presentation-head" className="min-w-0">
        <h2 data-testid="student-presentation-title" dir="auto" className="break-words text-title-root md:text-title-1">
          {p.title}
        </h2>
        <p data-testid="student-presentation-when" className="mt-1 flex items-center gap-1.5 text-body-sm text-fg-muted tabular-nums">
          <Icon testId="student-presentation-when-icon" name="calendar" className="size-4" />
          {whenText(t, fmt, p)}
        </p>
        {p.description && (
          <p data-testid="student-presentation-description" dir="auto" className="mt-2 whitespace-pre-line break-words text-body text-fg-secondary">
            {p.description}
          </p>
        )}
      </div>
      {readOnly && (
        <p data-testid="student-presentation-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('presentations.readOnly')}
        </p>
      )}
      <Card testId="student-presentation-group" as="section" aria-labelledby="student-presentation-group-title" className="flex flex-col gap-3">
        <h3 id="student-presentation-group-title" data-testid="student-presentation-group-title" className="text-title-3">
          {t('presentations.group.title', { count: p.assignees.length })}
        </h3>
        <ul data-testid="student-presentation-group-list" className="flex flex-wrap gap-2">
          {p.assignees.map((a) => (
            <li key={a.member_id} data-testid={`student-presentation-group-${a.member_id}`} className="inline-flex min-h-9 items-center gap-2 rounded-pill border border-border bg-surface py-1 ps-1 pe-3 text-body-sm">
              <Avatar testId={`student-presentation-group-${a.member_id}-avatar`} name={a.name} toneKey={a.member_id} size={26} />
              <span data-testid={`student-presentation-group-${a.member_id}-name`} dir="auto">
                {a.name}
              </span>
              {a.me && (
                <Badge testId={`student-presentation-group-${a.member_id}-me`} tone="accent">
                  {t('studentPresentations.me')}
                </Badge>
              )}
            </li>
          ))}
        </ul>
      </Card>
      <StatusCard classId={classId} p={p} readOnly={readOnly} />
      <Marks p={p} />
      <Resources classId={classId} p={p} readOnly={readOnly} />
    </div>
  )
}

function StatusCard({ classId, p, readOnly }: { classId: string; p: Presentation; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [next, setNext] = useState<PresentationStatus>(p.status)
  const [asking, setAsking] = useState<PresentationStatus | null>(null)
  const change = useMutation({
    mutationFn: (v: { status: PresentationStatus; motif: string | null }) => setMyStatus(qc, classId, p.id, v.status, v.motif),
    onSuccess: (x) => {
      setAsking(null)
      setNext(x.status)
      toast.push({ kind: 'success', message: t('presentations.status.saved') })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, MY_PRESENTATION_ERRORS)) }),
  })
  const apply = () => (MOTIF_STATUSES.includes(next) ? setAsking(next) : change.mutate({ status: next, motif: null }))
  return (
    <Card testId="student-presentation-status" as="section" aria-labelledby="student-presentation-status-title" className="flex flex-col gap-3">
      <div data-testid="student-presentation-status-head" className="flex flex-wrap items-center gap-2">
        <h3 id="student-presentation-status-title" data-testid="student-presentation-status-title" className="text-title-3">
          {t('presentations.status.title')}
        </h3>
        <Badge testId="student-presentation-status-badge" tone={STATUS_TONE[p.status]}>
          {t(`presentations.status.${p.status}`)}
        </Badge>
      </div>
      {p.motif && (
        <p data-testid="student-presentation-status-motif" dir="auto" className="break-words text-body-sm text-fg-secondary">
          {t('presentations.status.motifShown', { motif: p.motif })}
        </p>
      )}
      {!readOnly && (
        <div data-testid="student-presentation-status-controls" className="flex flex-wrap items-end gap-3">
          <div data-testid="student-presentation-status-select-slot" className="min-w-0 flex-1 basis-56">
            <Select
              testId="student-presentation-status-select"
              label={t('presentations.status.label')}
              hint={t('studentPresentations.statusHint')}
              value={next}
              options={PRESENTATION_STATUSES.map((s) => ({ value: s, label: t(`presentations.status.${s}`) }))}
              onChange={(e) => setNext(e.target.value as PresentationStatus)}
            />
          </div>
          <Button testId="student-presentation-status-apply" className="max-md:w-full" disabled={next === p.status && !MOTIF_STATUSES.includes(next)} loading={change.isPending && asking === null} onClick={apply}>
            {t('presentations.status.apply')}
          </Button>
        </div>
      )}
      {asking !== null && (
        <MotifDialog
          status={asking}
          pending={change.isPending}
          error={change.isError ? t(errorMessageKey(change.error, MY_PRESENTATION_ERRORS)) : undefined}
          onSubmit={(m) => change.mutate({ status: asking, motif: m })}
          onClose={() => setAsking(null)}
        />
      )}
    </Card>
  )
}

/** The student's own marks: nothing until the professor publishes them. */
function Marks({ p }: { p: Presentation }) {
  const { t } = useI18n()
  if (!p.marks_published_at) {
    return (
      <Card testId="student-presentation-marks" as="section" aria-labelledby="student-presentation-marks-title" className="flex flex-col gap-2">
        <h3 id="student-presentation-marks-title" data-testid="student-presentation-marks-hidden-title" className="text-title-3">
          {t('presentations.marks.title')}
        </h3>
        <p data-testid="student-presentation-marks-hidden" className="text-body-sm text-fg-muted">
          {t('studentPresentations.marksHidden')}
        </p>
      </Card>
    )
  }
  const mine = p.assignees.find((a) => a.me)?.member_id
  const value = (categoryId: string) => p.marks.find((m) => m.category_id === categoryId && (mine === undefined || m.member_id === mine))?.value
  return (
    <Card testId="student-presentation-marks" as="section" aria-labelledby="student-presentation-marks-title" className="flex flex-col gap-3">
      <div data-testid="student-presentation-marks-head" className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="student-presentation-marks-title" data-testid="student-presentation-marks-title" className="text-title-3">
          {t('presentations.marks.title')}
        </h3>
        <Badge testId="student-presentation-marks-total" tone="success">
          {t('presentations.marks.total', { total: totalText(p), max: points(p.max_total) })}
        </Badge>
      </div>
      <ul data-testid="student-presentation-marks-list" className="flex flex-col divide-y divide-border">
        {p.categories.map((c) => {
          const v = value(c.id)
          return (
            <li key={c.id} data-testid={`student-presentation-mark-${c.id}`} className="flex min-h-11 flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2 text-body-sm">
              <span data-testid={`student-presentation-mark-${c.id}-name`} dir="auto" className="min-w-0 break-words">
                {c.name}
              </span>
              <span data-testid={`student-presentation-mark-${c.id}-value`} className="tabular-nums">
                {v === undefined ? '-' : points(v)} / {points(c.max_points)}
              </span>
            </li>
          )
        })}
      </ul>
    </Card>
  )
}

function Resources({ classId, p, readOnly }: { classId: string; p: Presentation; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const input = useRef<HTMLInputElement>(null)
  const add = useMutation({
    mutationFn: (file: File) => addMyResource(qc, classId, p.id, file),
    onSuccess: () => toast.push({ kind: 'success', message: t('presentations.resources.added') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, MY_PRESENTATION_ERRORS)) }),
  })
  const remove = useMutation({
    mutationFn: (id: string) => removeMyResource(qc, classId, p.id, id),
    onSuccess: () => toast.push({ kind: 'success', message: t('presentations.resources.removed') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, MY_PRESENTATION_ERRORS)) }),
  })
  const closed = !p.uploads_open
  return (
    <Card testId="student-presentation-resources" as="section" aria-labelledby="student-presentation-resources-title" className="flex flex-col gap-3">
      <div data-testid="student-presentation-resources-head" className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="student-presentation-resources-title" data-testid="student-presentation-resources-title" className="text-title-3">
          {t('presentations.resources.title', { count: p.resources.length })}
        </h3>
        {!readOnly && !closed && (
          <>
            <input
              ref={input}
              type="file"
              data-testid="student-presentation-resources-input"
              className="sr-only"
              tabIndex={-1}
              aria-label={t('presentations.resources.add')}
              onChange={(e) => {
                const f = e.target.files?.[0]
                e.target.value = ''
                if (f) add.mutate(f)
              }}
            />
            <Button testId="student-presentation-resources-add" size="sm" variant="secondary" icon="upload" disabled={p.resources.length >= PRESENTATION_RESOURCES_MAX} loading={add.isPending} onClick={() => input.current?.click()}>
              {t('presentations.resources.add')}
            </Button>
          </>
        )}
      </div>
      {closed && (
        <p data-testid="student-presentation-uploads-closed" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('studentPresentations.uploadsClosed')}
        </p>
      )}
      {p.resources.length === 0 ? (
        <p data-testid="student-presentation-resources-empty" className="text-body-sm text-fg-muted">
          {t('presentations.resources.empty')}
        </p>
      ) : (
        <ul data-testid="student-presentation-resources-list" className="flex flex-col divide-y divide-border">
          {p.resources.map((r) => (
            <li key={r.id} data-testid={`student-presentation-resource-${r.id}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
              <Icon testId={`student-presentation-resource-${r.id}-icon`} name="file" className="size-4 shrink-0 text-fg-muted" />
              <a data-testid={`student-presentation-resource-${r.id}-download`} href={r.url} download={r.name} dir="auto" aria-label={t('presentations.resources.download', { name: r.name })} className="inline-flex min-h-11 min-w-0 flex-1 basis-48 items-center break-all text-body-sm font-medium text-accent hover:underline">
                {r.name}
              </a>
              <span data-testid={`student-presentation-resource-${r.id}-meta`} dir="auto" className="text-caption text-fg-muted">
                {[r.by_professor ? t('presentations.resources.byProfessor') : r.mine ? t('studentPresentations.me') : r.uploaded_by, formatBytes(fmt, r.size), fmt.date(r.created_at)].join(' · ')}
              </span>
              {!readOnly && !closed && r.mine && (
                <IconButton testId={`student-presentation-resource-${r.id}-remove`} label={t('presentations.resources.remove', { name: r.name })} icon="trash" tone="danger" disabled={remove.isPending} onClick={() => remove.mutate(r.id)} />
              )}
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}
