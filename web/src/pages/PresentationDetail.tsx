// One presentation, the professor's side (PR-T02): its details, group,
// status (any status, a motif for a cancellation or an excuse, a reset, the
// uploads' reopening), mark categories and marks (PresentationMarks), the
// gradebook column they feed (PresentationGradebook) and files. Writes are hidden when the class is read only.
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { formatBytes } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Checkbox } from '../ui/Checkbox'
import { Dialog } from '../ui/Dialog'
import { IconButton } from '../ui/IconButton'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { Skeleton } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { membersQuery } from '../workspace/class-members-api'
import {
  MOTIF_STATUSES,
  PRESENTATION_ASSIGNEES_MAX,
  PRESENTATION_ERRORS,
  PRESENTATION_MOTIF_MAX,
  PRESENTATION_RESOURCES_MAX,
  PRESENTATION_STATUSES,
  addResource,
  deletePresentation,
  removeResource,
  setAssignees,
  setStatus,
  setUploadsReopened,
  type Presentation,
  type PresentationStatus,
} from '../workspace/presentations-api'
import { PresentationGradebook } from './PresentationGradebook'
import { PresentationMarks } from './PresentationMarks'
import { STATUS_TONE, whenText } from './presentation-shared'

interface Props {
  classId: string
  p: Presentation
  readOnly: boolean
  onBack: () => void
  onEdit: () => void
}

export function PresentationDetail({ classId, p, readOnly, onBack, onEdit }: Props) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [confirming, setConfirming] = useState(false)
  const del = useMutation({
    mutationFn: () => deletePresentation(qc, classId, p.id),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('presentations.deleted') })
      onBack()
    },
  })
  return (
    <div data-testid="presentation" className="flex min-w-0 flex-col gap-4">
      <button type="button" data-testid="presentation-back" onClick={onBack} className="inline-flex min-h-11 items-center gap-1.5 self-start text-body-sm font-medium text-accent">
        <Icon testId="presentation-back-icon" name="chevronLeft" className="size-4 rtl:-scale-x-100" />
        {t('presentations.back')}
      </button>
      <div data-testid="presentation-head" className="flex flex-wrap items-start justify-between gap-3">
        <div data-testid="presentation-head-text" className="min-w-0 flex-1 basis-64">
          <h2 data-testid="presentation-title" dir="auto" className="break-words text-title-root md:text-title-1">
            {p.title}
          </h2>
          <p data-testid="presentation-when" className="mt-1 flex items-center gap-1.5 text-body-sm text-fg-muted tabular-nums">
            <Icon testId="presentation-when-icon" name="calendar" className="size-4" />
            {whenText(t, fmt, p)}
          </p>
          {p.description && (
            <p data-testid="presentation-description" dir="auto" className="mt-2 whitespace-pre-line break-words text-body text-fg-secondary">
              {p.description}
            </p>
          )}
        </div>
        {!readOnly && (
          <div data-testid="presentation-actions" className="flex flex-wrap gap-2 max-md:w-full">
            <Button testId="presentation-edit" variant="secondary" icon="pencil" className="max-md:flex-1" onClick={onEdit}>
              {t('common.edit')}
            </Button>
            <Button testId="presentation-delete" variant="danger-outline" icon="trash" className="max-md:flex-1" onClick={() => setConfirming(true)}>
              {t('common.delete')}
            </Button>
          </div>
        )}
      </div>
      {readOnly && (
        <p data-testid="presentation-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('presentations.readOnly')}
        </p>
      )}
      <GroupCard classId={classId} p={p} readOnly={readOnly} />
      <StatusCard classId={classId} p={p} readOnly={readOnly} />
      <PresentationMarks classId={classId} p={p} readOnly={readOnly} />
      <PresentationGradebook classId={classId} p={p} readOnly={readOnly} />
      <ResourcesCard classId={classId} p={p} readOnly={readOnly} />
      <ConfirmModal
        testId="presentation-delete-confirm"
        open={confirming}
        title={t('presentations.deleteTitle')}
        body={t('presentations.deleteBody', { title: p.title })}
        confirmLabel={t('common.delete')}
        pending={del.isPending}
        error={del.isError ? t(errorMessageKey(del.error, PRESENTATION_ERRORS)) : undefined}
        onConfirm={() => del.mutate()}
        onClose={() => setConfirming(false)}
      />
    </div>
  )
}

function GroupCard({ classId, p, readOnly }: { classId: string; p: Presentation; readOnly: boolean }) {
  const { t } = useI18n()
  const [picking, setPicking] = useState(false)
  return (
    <Card testId="presentation-group" as="section" aria-labelledby="presentation-group-title" className="flex flex-col gap-3">
      <div data-testid="presentation-group-head" className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="presentation-group-title" data-testid="presentation-group-title" className="text-title-3">
          {t('presentations.group.title', { count: p.assignees.length })}
        </h3>
        {!readOnly && (
          <Button testId="presentation-group-edit" size="sm" variant="secondary" icon="users" onClick={() => setPicking(true)}>
            {t('presentations.group.edit')}
          </Button>
        )}
      </div>
      {p.assignees.length === 0 ? (
        <p data-testid="presentation-group-empty" className="text-body-sm text-fg-muted">
          {t('presentations.group.empty')}
        </p>
      ) : (
        <ul data-testid="presentation-group-list" className="flex flex-wrap gap-2">
          {p.assignees.map((a) => (
            <li key={a.member_id} data-testid={`presentation-group-${a.member_id}`} className="inline-flex min-h-9 items-center gap-2 rounded-pill border border-border bg-surface py-1 ps-1 pe-3 text-body-sm">
              <Avatar testId={`presentation-group-${a.member_id}-avatar`} name={a.name} toneKey={a.member_id} size={26} />
              <span data-testid={`presentation-group-${a.member_id}-name`} dir="auto">
                {a.name}
              </span>
              {a.status && a.status !== 'active' && (
                <Badge testId={`presentation-group-${a.member_id}-removed`} tone="warning">
                  {t('presentations.group.removed')}
                </Badge>
              )}
            </li>
          ))}
        </ul>
      )}
      {picking && <AssigneesDialog classId={classId} p={p} onClose={() => setPicking(false)} />}
    </Card>
  )
}

/** The group's picker: the class's active students (a removed member already in the group stays listed). */
function AssigneesDialog({ classId, p, onClose }: { classId: string; p: Presentation; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const members = useInfiniteQuery(membersQuery(classId, 'all'))
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = members
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage()
  }, [hasNextPage, isFetchingNextPage, fetchNextPage])
  const [chosen, setChosen] = useState(() => new Set(p.assignees.map((a) => a.member_id)))
  const loaded = members.data !== undefined && !hasNextPage
  const active = (members.data?.pages ?? []).flatMap((pg) => pg.members).filter((m) => m.status === 'active')
  const stale = p.assignees.filter((a) => !active.some((m) => m.id === a.member_id))
  const rows = [...active.map((m) => ({ id: m.id, name: m.display_name })), ...stale.map((a) => ({ id: a.member_id, name: a.name }))]
  const save = useMutation({ mutationFn: () => setAssignees(qc, classId, p.id, rows.filter((r) => chosen.has(r.id)).map((r) => r.id)), onSuccess: onClose })
  const full = chosen.size >= PRESENTATION_ASSIGNEES_MAX
  const toggle = (id: string) =>
    setChosen((c) => {
      const next = new Set(c)
      if (!next.delete(id)) next.add(id)
      return next
    })
  return (
    <Dialog
      testId="presentation-assign"
      open
      onClose={onClose}
      busy={save.isPending}
      size="md"
      icon="users"
      title={t('presentations.assign.title')}
      description={t('presentations.assign.hint', { max: PRESENTATION_ASSIGNEES_MAX })}
      closeLabel={t('common.close')}
      footerNote={t('presentations.assign.count', { count: chosen.size, max: PRESENTATION_ASSIGNEES_MAX })}
      footer={
        <>
          <Button testId="presentation-assign-cancel" variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="presentation-assign-save" disabled={!loaded} loading={save.isPending} onClick={() => save.mutate()}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      {members.isError ? (
        <FormError testId="presentation-assign-load-error" message={t(errorMessageKey(members.error))} />
      ) : !loaded ? (
        <div data-testid="presentation-assign-loading" aria-hidden="true" className="flex flex-col gap-2">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} testId={`presentation-assign-loading-${i}`} className="h-10 rounded-lg" />
          ))}
        </div>
      ) : rows.length === 0 ? (
        <p data-testid="presentation-assign-empty" className="text-body-sm text-fg-muted">
          {t('presentations.assign.empty')}
        </p>
      ) : (
        <ul data-testid="presentation-assign-list" className="flex max-h-[50dvh] flex-col overflow-y-auto">
          {rows.map((r) => (
            <li key={r.id} data-testid={`presentation-assign-item-${r.id}`} className="border-b border-border py-1 last:border-b-0">
              <Checkbox testId={`presentation-assign-${r.id}`} label={r.name} checked={chosen.has(r.id)} disabled={!chosen.has(r.id) && full} onChange={() => toggle(r.id)} />
            </li>
          ))}
        </ul>
      )}
      {save.isError && (
        <div data-testid="presentation-assign-failed" className="mt-3">
          <FormError testId="presentation-assign-error" message={t(errorMessageKey(save.error, PRESENTATION_ERRORS))} />
        </div>
      )}
    </Dialog>
  )
}

function StatusCard({ classId, p, readOnly }: { classId: string; p: Presentation; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [next, setNext] = useState<PresentationStatus>(p.status)
  const [asking, setAsking] = useState<PresentationStatus | null>(null)
  const change = useMutation({
    mutationFn: (v: { status: PresentationStatus; motif: string | null }) => setStatus(qc, classId, p.id, v.status, v.motif),
    onSuccess: (x) => {
      setAsking(null)
      setNext(x.status)
      toast.push({ kind: 'success', message: t('presentations.status.saved') })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, PRESENTATION_ERRORS)) }),
  })
  const uploads = useMutation({
    mutationFn: (reopened: boolean) => setUploadsReopened(qc, classId, p.id, reopened),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, PRESENTATION_ERRORS)) }),
  })
  const apply = () => {
    if (MOTIF_STATUSES.includes(next)) setAsking(next)
    else change.mutate({ status: next, motif: null })
  }
  // The uploads close with a closing status; the professor may reopen them.
  const closing = p.status === 'done' || p.status === 'cancelled' || p.status === 'excused'
  return (
    <Card testId="presentation-status" as="section" aria-labelledby="presentation-status-title" className="flex flex-col gap-3">
      <div data-testid="presentation-status-head" className="flex flex-wrap items-center gap-2">
        <h3 id="presentation-status-title" data-testid="presentation-status-title" className="text-title-3">
          {t('presentations.status.title')}
        </h3>
        <Badge testId="presentation-status-badge" tone={STATUS_TONE[p.status]}>
          {t(`presentations.status.${p.status}`)}
        </Badge>
        <Badge testId="presentation-uploads-badge" tone={p.uploads_open ? 'success' : 'neutral'}>
          {p.uploads_open ? t('presentations.uploads.open') : t('presentations.uploads.closed')}
        </Badge>
      </div>
      {p.motif && (
        <p data-testid="presentation-status-motif" dir="auto" className="break-words text-body-sm text-fg-secondary">
          {t('presentations.status.motifShown', { motif: p.motif })}
        </p>
      )}
      {!readOnly && (
        <div data-testid="presentation-status-controls" className="flex flex-wrap items-end gap-3">
          <div data-testid="presentation-status-select-slot" className="min-w-0 flex-1 basis-56">
            <Select
              testId="presentation-status-select"
              label={t('presentations.status.label')}
              value={next}
              options={PRESENTATION_STATUSES.map((s) => ({ value: s, label: t(`presentations.status.${s}`) }))}
              onChange={(e) => setNext(e.target.value as PresentationStatus)}
            />
          </div>
          <Button testId="presentation-status-apply" disabled={next === p.status && !MOTIF_STATUSES.includes(next)} loading={change.isPending && asking === null} onClick={apply}>
            {t('presentations.status.apply')}
          </Button>
          {p.status !== 'in_progress' && (
            <Button testId="presentation-status-reset" variant="secondary" icon="rotateCcw" loading={change.isPending && asking === null} onClick={() => change.mutate({ status: 'in_progress', motif: null })}>
              {t('presentations.status.reset')}
            </Button>
          )}
        </div>
      )}
      {!readOnly && (closing || p.uploads_reopened) && (
        <div data-testid="presentation-uploads-row" className="flex flex-wrap items-center gap-3">
          <Button testId="presentation-uploads-toggle" variant="secondary" size="sm" icon={p.uploads_reopened ? 'lock' : 'unlock'} loading={uploads.isPending} onClick={() => uploads.mutate(!p.uploads_reopened)}>
            {p.uploads_reopened ? t('presentations.uploads.close') : t('presentations.uploads.reopen')}
          </Button>
          <p data-testid="presentation-uploads-hint" className="min-w-0 flex-1 basis-56 text-caption text-fg-muted">
            {t('presentations.uploads.hint')}
          </p>
        </div>
      )}
      {asking !== null && <MotifDialog status={asking} pending={change.isPending} error={change.isError ? t(errorMessageKey(change.error, PRESENTATION_ERRORS)) : undefined} onSubmit={(m) => change.mutate({ status: asking, motif: m })} onClose={() => setAsking(null)} />}
    </Card>
  )
}

/** The motif a cancellation or an excuse needs (1 to 500 characters). */
export function MotifDialog({ status, pending, error, onSubmit, onClose }: { status: PresentationStatus; pending: boolean; error?: string; onSubmit: (motif: string) => void; onClose: () => void }) {
  const { t } = useI18n()
  const [motif, setMotif] = useState('')
  const ok = motif.trim() !== ''
  return (
    <Dialog
      testId="presentation-motif"
      open
      onClose={onClose}
      busy={pending}
      size="md"
      title={t('presentations.motif.title', { status: t(`presentations.status.${status}`) })}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="presentation-motif-cancel" variant="ghost" disabled={pending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="presentation-motif-submit" disabled={!ok} loading={pending} onClick={() => onSubmit(motif.trim())}>
            {t('presentations.status.apply')}
          </Button>
        </>
      }
    >
      <Textarea testId="presentation-motif-text" label={t('presentations.motif.label')} hint={t('presentations.motif.hint')} dir="auto" rows={3} maxLength={PRESENTATION_MOTIF_MAX} counter value={motif} onChange={(e) => setMotif(e.target.value)} />
      {error && (
        <div data-testid="presentation-motif-failed" className="mt-3">
          <FormError testId="presentation-motif-error" message={error} />
        </div>
      )}
    </Dialog>
  )
}

function ResourcesCard({ classId, p, readOnly }: { classId: string; p: Presentation; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const input = useRef<HTMLInputElement>(null)
  const add = useMutation({
    mutationFn: (file: File) => addResource(qc, classId, p.id, file),
    onSuccess: () => toast.push({ kind: 'success', message: t('presentations.resources.added') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, PRESENTATION_ERRORS)) }),
  })
  const remove = useMutation({
    mutationFn: (id: string) => removeResource(qc, classId, p.id, id),
    onSuccess: () => toast.push({ kind: 'success', message: t('presentations.resources.removed') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, PRESENTATION_ERRORS)) }),
  })
  const full = p.resources.length >= PRESENTATION_RESOURCES_MAX
  return (
    <Card testId="presentation-resources" as="section" aria-labelledby="presentation-resources-title" className="flex flex-col gap-3">
      <div data-testid="presentation-resources-head" className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="presentation-resources-title" data-testid="presentation-resources-title" className="text-title-3">
          {t('presentations.resources.title', { count: p.resources.length })}
        </h3>
        {!readOnly && (
          <>
            <input
              ref={input}
              type="file"
              data-testid="presentation-resources-input"
              className="sr-only"
              tabIndex={-1}
              aria-label={t('presentations.resources.add')}
              onChange={(e) => {
                const f = e.target.files?.[0]
                e.target.value = ''
                if (f) add.mutate(f)
              }}
            />
            <Button testId="presentation-resources-add" size="sm" variant="secondary" icon="upload" disabled={full} loading={add.isPending} onClick={() => input.current?.click()}>
              {t('presentations.resources.add')}
            </Button>
          </>
        )}
      </div>
      {p.resources.length === 0 ? (
        <p data-testid="presentation-resources-empty" className="text-body-sm text-fg-muted">
          {t('presentations.resources.empty')}
        </p>
      ) : (
        <ul data-testid="presentation-resources-list" className="flex flex-col divide-y divide-border">
          {p.resources.map((r) => (
            <li key={r.id} data-testid={`presentation-resource-${r.id}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
              <Icon testId={`presentation-resource-${r.id}-icon`} name="file" className="size-4 shrink-0 text-fg-muted" />
              <a data-testid={`presentation-resource-${r.id}-download`} href={r.url} download={r.name} dir="auto" aria-label={t('presentations.resources.download', { name: r.name })} className="inline-flex min-h-11 min-w-0 flex-1 basis-48 items-center break-all text-body-sm font-medium text-accent hover:underline">
                {r.name}
              </a>
              <span data-testid={`presentation-resource-${r.id}-meta`} dir="auto" className="text-caption text-fg-muted">
                {[r.by_professor ? t('presentations.resources.byProfessor') : r.uploaded_by, formatBytes(fmt, r.size), fmt.date(r.created_at)].join(' · ')}
              </span>
              {!readOnly && (
                <IconButton testId={`presentation-resource-${r.id}-remove`} label={t('presentations.resources.remove', { name: r.name })} icon="trash" tone="danger" disabled={remove.isPending} onClick={() => remove.mutate(r.id)} />
              )}
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}
