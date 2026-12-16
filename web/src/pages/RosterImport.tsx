import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useRef, useState, type ChangeEvent, type ReactNode } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { AltName } from '../ui/AltName'
import { Badge } from '../ui/Badge'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { cn } from '../ui/cn'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { StatCard, StatGrid } from '../ui/StatCard'
import { Table } from '../ui/Table'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { classQuery } from '../workspace/classes-api'
import {
  commitImport,
  discardImport,
  previewImport,
  ROSTER_MAX_BYTES,
  ROSTER_TYPES,
  rosterQuery,
  startImport,
  type RosterEntry,
  type RosterImport,
  type RosterMapping,
  type RosterPreview,
} from '../workspace/roster-api'

// Loaded when the photo option is opened: most imports are files.
const RosterPhotoRead = lazy(() => import('./RosterPhoto').then((m) => ({ default: m.RosterPhotoRead })))

const IMPORT_ERRORS: Record<string, MessageKey> = {
  file_too_large: 'roster.error.fileTooLarge',
  type_not_allowed: 'roster.error.type',
  files_not_configured: 'files.error.files_not_configured',
  upload_refused: 'files.error.upload_refused',
  upload_missing: 'files.error.upload_missing',
  upload_mismatch: 'files.error.upload_mismatch',
  roster_unreadable: 'roster.error.unreadable',
  roster_encoding: 'roster.error.encoding',
  roster_empty: 'roster.error.empty',
  roster_too_large: 'roster.error.tooLarge',
  invalid_mapping: 'roster.error.mapping',
  import_closed: 'roster.error.closed',
  unknown_groups: 'roster.error.unknownGroups',
  class_read_only: 'class.error.readOnly',
  empty_file_no_removal: 'roster.error.emptyNoRemoval',
  no_overlap: 'roster.error.noOverlap',
  expected_absent_required: 'roster.error.expectedAbsent',
  absent_changed: 'roster.error.absentChanged',
  join_disabled: 'roster.error.joinDisabled',
}

/** The refusals that a fresh preview answers: the class changed since, or the count was not sent. */
const RERUN_CODES = ['absent_changed', 'expected_absent_required']

const importError = (err: unknown) => errorMessageKey(err, IMPORT_ERRORS)

/** The mapping's single-column fields, in form order. */
const FIELDS = ['institutional_id', 'email'] as const
/** The group columns: each one distributes the students into that kind's groups. */
const GROUP_FIELDS = ['cours', 'td', 'tp'] as const

/** Rows listed at once under a heading (the preview holds up to 2 000). */
const LISTED = 50

const column = (headers: string[], i: number) => `${String.fromCharCode(65 + i)} · ${headers[i] || '—'}`

const STEPS = ['file', 'columns', 'check', 'import'] as const
type Step = (typeof STEPS)[number]

/** The four steps of the artboard, the current one marked; the finished ones carry a check. */
function Steps({ current }: { current: Step }) {
  const { t } = useI18n()
  const at = STEPS.indexOf(current)
  return (
    <ol data-testid="roster-import-steps" aria-label={t('roster.steps')} className="flex flex-wrap items-center gap-x-4 gap-y-1.5 pb-1">
      {STEPS.map((id, i) => (
        <li
          key={id}
          data-testid={`roster-import-step-${id}`}
          aria-current={i === at ? 'step' : undefined}
          className={cn('flex items-center gap-2 text-body-sm', i === at ? 'font-semibold text-fg' : 'text-fg-muted')}
        >
          <span
            data-testid={`roster-import-step-${id}-index`}
            aria-hidden="true"
            className={cn(
              'flex size-5.5 items-center justify-center rounded-full text-caption font-semibold',
              i < at ? 'bg-success-subtle text-success-fg' : i === at ? 'bg-brand text-brand-fg' : 'bg-surface-muted text-fg-muted',
            )}
          >
            {i < at ? <Icon testId={`roster-import-step-${id}-done`} name="check" size={12} /> : i + 1}
          </span>
          {t(`roster.step.${id}`)}
          {i < at && (
            <span data-testid={`roster-import-step-${id}-sr`} className="sr-only">
              {t('roster.step.finished')}
            </span>
          )}
        </li>
      ))}
    </ol>
  )
}

/** The import wizard: file, columns, check, import. Closing a draft discards it. */
export function RosterImportModal({
  classId,
  open,
  onClose,
  onOpenMatches,
}: {
  classId: string
  open: boolean
  onClose: () => void
  /** Shows the class's Correspondances (the result step links there when rows looked like existing students). */
  onOpenMatches?: () => void
}) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const isPhone = useIsPhone()
  // Inviting needs the class's joining open; unknown (not loaded yet) counts as open, the server refuses otherwise.
  const joinEnabled = useQuery({ ...classQuery(classId), enabled: open }).data?.join_enabled ?? true
  const [draft, setDraft] = useState<RosterImport | null>(null)
  const [mapping, setMapping] = useState<RosterMapping | null>(null)
  const [preview, setPreview] = useState<RosterPreview | null>(null)
  const [createGroups, setCreateGroups] = useState(false)
  const [inviteNew, setInviteNew] = useState(false)
  const [removeAbsent, setRemoveAbsent] = useState(false)
  const [removeConfirmed, setRemoveConfirmed] = useState(false)
  const mappingRef = useRef<RosterMapping | null>(null)
  const [pickError, setPickError] = useState<MessageKey | null>(null)
  // The file step reads a photo of a printed list instead of a file.
  const [photo, setPhoto] = useState(false)
  // The near matches of the preview that was committed: the result step points to Correspondances.
  const [nearCommitted, setNearCommitted] = useState(0)

  // Bumped on close: an upload that finishes after it is a stale draft.
  const session = useRef(0)
  // The session the photo step opened in: a draft it makes after a close is dropped.
  const photoSession = useRef(0)
  // The opt-ins and the confirmation of new groups belong to one preview.
  const clearPreview = () => {
    setPreview(null)
    setCreateGroups(false)
    setInviteNew(false)
    setRemoveAbsent(false)
    setRemoveConfirmed(false)
    commit.reset()
  }
  const reset = () => {
    setDraft(null)
    setMapping(null)
    setPreview(null)
    setCreateGroups(false)
    setInviteNew(false)
    setRemoveAbsent(false)
    setRemoveConfirmed(false)
    setPickError(null)
    setNearCommitted(0)
    setPhoto(false)
  }
  const close = () => {
    session.current++
    if (draft && !commit.isSuccess) void discardImport(classId, draft.id).catch(() => {})
    reset()
    start.reset()
    check.reset()
    commit.reset()
    onClose()
  }
  /** "Changer": the draft is dropped and the file step is back. */
  const changeFile = () => {
    if (draft) void discardImport(classId, draft.id).catch(() => {})
    reset()
    start.reset()
    check.reset()
    commit.reset()
  }

  const start = useMutation({
    mutationFn: async (file: File) => {
      const started = session.current
      return { draft: await startImport(classId, file), session: started }
    },
    onSuccess: ({ draft: d, session: started }) => adopt(d, started),
  })
  const adopt = (d: RosterImport, started: number) => {
    if (started !== session.current) {
      // Closed while uploading: drop the draft nobody will see.
      void discardImport(classId, d.id).catch(() => {})
      return
    }
    setPhoto(false)
    setDraft(d)
    // The server can send `name: null` when no column looks like a name (a nil list): read it as none.
    setMapping({ ...d.mapping, name: d.mapping.name ?? [], name_ar: d.mapping.name_ar ?? [] })
  }
  const check = useMutation({
    mutationFn: async (m: RosterMapping) => {
      const started = session.current
      return { preview: await previewImport(classId, draft!.id, m), session: started, mapping: m }
    },
    onSuccess: ({ preview: p, session: started, mapping: asked }) => {
      // Closed meanwhile, or the columns changed since: the answer is for something else.
      if (started !== session.current || JSON.stringify(asked) !== JSON.stringify(mappingRef.current)) return
      setPreview(p)
      // A new count of absent people is a new decision.
      setRemoveConfirmed(false)
    },
  })
  useEffect(() => {
    mappingRef.current = mapping
  })
  const canInvite = preview !== null && joinEnabled && preview.summary.invitable > 0
  const removing = removeAbsent && (preview?.summary.absent ?? 0) > 0
  const commit = useMutation({
    mutationFn: () =>
      commitImport(queryClient, classId, draft!.id, mapping!, {
        createGroups,
        inviteNew: inviteNew && canInvite,
        removeAbsent: removing,
        expectedAbsent: preview!.summary.absent,
      }),
    onSuccess: (s) => {
      setNearCommitted(preview?.rows?.filter((r) => r.near_match).length ?? 0)
      toast.push({ kind: 'success', message: t('roster.done', { created: s.created, updated: s.updated, skipped: s.skipped }) })
    },
  })

  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    start.reset()
    const ext = file.name.includes('.') ? file.name.split('.').pop()!.toLowerCase() : ''
    if (!ROSTER_TYPES.includes(ext)) return setPickError('roster.error.type')
    if (file.size === 0) return setPickError('files.error.invalid_size')
    if (file.size > ROSTER_MAX_BYTES) return setPickError('roster.error.fileTooLarge')
    setPickError(null)
    start.mutate(file)
  }

  const step: Step = commit.isSuccess ? 'import' : !draft ? 'file' : !preview ? 'columns' : 'check'
  const setField = (f: keyof RosterMapping, v: string) => {
    clearPreview()
    setMapping((m) => {
      if (!m) return m
      if (f === 'name' || f === 'name_ar') return m
      return { ...m, [f]: v === '' ? null : Number(v) }
    })
  }
  const setName = (field: 'name' | 'name_ar', i: 0 | 1 | 2, v: string) => {
    clearPreview()
    setMapping((m) => {
      if (!m) return m
      const cols = [...m[field]]
      if (v === '') cols.splice(i)
      else cols[i] = Number(v)
      return { ...m, [field]: cols.filter((x) => x !== undefined) }
    })
  }
  const options = (headers: string[]) => headers.map((_, i) => ({ value: String(i), label: column(headers, i) }))
  const canPreview = mapping !== null && mapping.name.length > 0 && (mapping.institutional_id !== null || mapping.email !== null)
  const importable = preview ? preview.counts.new + preview.counts.update : 0
  const needsConfirm = (preview?.unknown_groups?.length ?? 0) > 0
  const errors = preview?.rows?.filter((r) => r.status === 'error') ?? []
  const near = preview?.rows?.filter((r) => r.near_match && r.status !== 'error') ?? []
  const rerun = () => {
    commit.reset()
    setCreateGroups(false)
    check.mutate(mapping!)
  }

  // One message at a time, the latest step's first.
  const failure = commit.error ?? check.error ?? start.error
  const errorKey = pickError ?? (failure ? importError(failure) : null)
  const needsRerun = commit.error !== null && isApiError(commit.error) && RERUN_CODES.includes(commit.error.code)

  const sample = draft?.sample[0] ?? []
  const used = mapping ? new Set([...mapping.name, ...mapping.name_ar, mapping.institutional_id, mapping.email, mapping.cours, mapping.td, mapping.tp].filter((x): x is number => x !== null)).size : 0
  const select = (f: string, label: string, value: number | undefined, onChange: (v: string) => void, extra?: { disabled?: boolean; required?: boolean; exclude?: number[] }) => (
    <Select
      testId={`roster-map-${f.replace('_', '-')}`}
      label={label}
      placeholder={extra?.required ? t('roster.map.choose') : t('roster.map.skip')}
      disabled={extra?.disabled || check.isPending}
      value={value !== undefined ? String(value) : ''}
      onChange={(e) => onChange(e.target.value)}
      hint={value !== undefined && sample[value] ? t('roster.map.example', { value: sample[value] }) : undefined}
      options={options(draft!.headers).filter((o) => !extra?.exclude?.includes(Number(o.value)))}
    />
  )

  let footer: ReactNode
  if (step === 'columns') {
    footer = (
      <Button testId="roster-import-preview" disabled={!canPreview} loading={check.isPending} onClick={() => check.mutate(mapping!)}>
        {t('roster.previewAction')}
      </Button>
    )
  } else if (step === 'check') {
    footer = (
      <>
        <Button testId="roster-import-back" variant="ghost" disabled={commit.isPending} onClick={() => clearPreview()}>
          {t('roster.back')}
        </Button>
        <Button
          testId="roster-import-commit"
          disabled={check.isPending || importable === 0 || (needsConfirm && !createGroups) || (removing && !removeConfirmed)}
          loading={commit.isPending}
          onClick={() => commit.mutate()}
        >
          {t('roster.commit', { count: importable })}
        </Button>
      </>
    )
  } else if (step === 'import') {
    footer = (
      <>
        {nearCommitted > 0 && onOpenMatches && (
          <Button
            testId="roster-import-matches"
            variant="secondary"
            onClick={() => {
              close()
              onOpenMatches()
            }}
          >
            {t('students.view.matches')}
          </Button>
        )}
        <Button testId="roster-import-done" onClick={close}>
          {t('roster.doneClose')}
        </Button>
      </>
    )
  }

  const summary = commit.data
  const body = (
    <div data-testid="roster-import-content" className="flex flex-col gap-4">
      <Steps current={step} />
      {step === 'file' && photo && (
        <Suspense fallback={<SkeletonText testId="roster-photo-loading" lines={2} />}>
          <RosterPhotoRead classId={classId} onDraft={(d) => adopt(d, photoSession.current)} onCancel={() => setPhoto(false)} />
        </Suspense>
      )}
      {step === 'file' && !photo && (
        <>
          <p data-testid="roster-import-hint" className="text-sm text-fg-muted">
            {t('roster.fileHint')}
          </p>
          <label
            data-testid="roster-import-pick"
            className="flex cursor-pointer flex-col items-center gap-1.5 rounded-xl border-2 border-dashed border-border-strong px-4 py-8 text-center focus-within:border-accent hover:bg-surface-subtle"
          >
            <Icon testId="roster-import-pick-icon" name="upload" size={22} />
            <span data-testid="roster-import-pick-title" className="text-body font-medium">
              {t('roster.dropTitle')}
            </span>
            <span data-testid="roster-import-pick-hint" className="text-caption text-fg-muted">
              {t('roster.dropHint')}
            </span>
            <span data-testid="roster-import-pick-label" className="sr-only">
              {t('roster.file')}
            </span>
            <input
              data-testid="roster-import-file"
              type="file"
              accept=".csv,.xlsx"
              disabled={start.isPending}
              onChange={pick}
              className="max-w-full text-sm file:me-3 file:rounded-lg file:border-0 file:bg-surface-muted file:px-3 file:py-1.5"
            />
          </label>
          {start.isPending && <SkeletonText testId="roster-import-reading" lines={2} />}
          <Button testId="roster-import-photo" variant="secondary" icon="image" disabled={start.isPending} onClick={() => {
              photoSession.current = session.current
              setPhoto(true)
            }}>
            {t('roster.photo.open')}
          </Button>
        </>
      )}
      {step === 'columns' && draft && mapping && (
        <>
          <div data-testid="roster-import-file-card" className="flex items-center gap-3 rounded-xl border border-border p-3">
            <Badge testId="roster-import-file-type" tone="brand">
              {draft.file_name.split('.').pop()?.toUpperCase() ?? ''}
            </Badge>
            <div data-testid="roster-import-file-info" className="min-w-0 flex-1">
              <p data-testid="roster-import-file-name" className="truncate text-body font-medium">
                {draft.file_name}
              </p>
              <p data-testid="roster-import-file-meta" className="text-caption text-fg-muted">
                {t('roster.fileMeta', { rows: draft.row_count, columns: draft.headers.length })}
              </p>
            </div>
            <Button testId="roster-import-change" variant="ghost" size="sm" disabled={check.isPending} onClick={changeFile}>
              {t('roster.change')}
            </Button>
          </div>
          <p data-testid="roster-import-summary" className="text-sm text-fg-muted">
            {t('roster.rows', { count: draft.row_count, name: draft.file_name })}
          </p>
          <p data-testid="roster-import-map-title" className="text-body font-semibold">
            {t('roster.map.title', { used, total: draft.headers.length })}
          </p>
          <div data-testid="roster-import-map" className="grid gap-3 md:grid-cols-2">
            {select('name', t('roster.field.name'), mapping.name[0], (v) => setName('name', 0, v), { required: true, exclude: mapping.name_ar })}
            {select('name2', t('roster.field.name2'), mapping.name[1], (v) => setName('name', 1, v), { disabled: mapping.name.length === 0, exclude: mapping.name_ar })}
            {mapping.name.length >= 2 && select('name3', t('roster.field.name3'), mapping.name[2], (v) => setName('name', 2, v), { exclude: mapping.name_ar })}
            {select('name_ar', t('roster.field.nameAr'), mapping.name_ar[0], (v) => setName('name_ar', 0, v), { exclude: mapping.name })}
            {mapping.name_ar.length >= 1 && select('name_ar2', t('roster.field.nameAr2'), mapping.name_ar[1], (v) => setName('name_ar', 1, v), { exclude: mapping.name })}
            {mapping.name_ar.length >= 2 && select('name_ar3', t('roster.field.nameAr3'), mapping.name_ar[2], (v) => setName('name_ar', 2, v), { exclude: mapping.name })}
            <p data-testid="roster-map-name-ar-note" className="text-caption text-fg-muted md:col-span-2">
              {t('roster.map.nameArHint')}
            </p>
            {FIELDS.map((f) => (
              <div key={f} data-testid={`roster-map-cell-${f}`}>
                {select(f, t(`roster.field.${f}`), mapping[f] ?? undefined, (v) => setField(f, v))}
              </div>
            ))}
          </div>
          <div data-testid="roster-import-groups-map" className="flex flex-col gap-2">
            <p data-testid="roster-import-groups-map-title" className="text-body font-semibold">
              {t('roster.map.groupsTitle')}
            </p>
            <p data-testid="roster-import-groups-map-hint" className="text-caption text-fg-muted">
              {t('roster.map.groupsHint')}
            </p>
            <div data-testid="roster-import-groups-map-fields" className="grid gap-3 md:grid-cols-3">
              {GROUP_FIELDS.map((f) => (
                <div key={f} data-testid={`roster-map-cell-${f}`}>
                  {select(f, t(`roster.field.${f}`), mapping[f] ?? undefined, (v) => setField(f, v))}
                </div>
              ))}
            </div>
          </div>
          {!canPreview && (
            <p data-testid="roster-import-need" className="text-sm text-fg-muted">
              {t('roster.needKey')}
            </p>
          )}
        </>
      )}
      {step === 'check' && preview && (
        <>
          <StatGrid testId="roster-import-counts" label={t('roster.tiles')}>
            <StatCard testId="roster-summary-enrolled" label={t('roster.tile.enrolled')} value={String(preview.summary.already_enrolled)} tone="success" note={t('roster.tile.enrolledNote')} />
            <StatCard testId="roster-summary-new" label={t('roster.tile.new')} value={String(preview.summary.new)} tone="accent" note={t('roster.tile.newNote')} />
            <StatCard testId="roster-summary-check" label={t('roster.tile.check')} value={String(preview.summary.to_check)} tone={preview.summary.to_check ? 'warning' : 'default'} note={t('roster.tile.checkNote')} />
            <StatCard testId="roster-summary-absent" label={t('roster.tile.absent')} value={String(preview.summary.absent)} tone={preview.summary.absent ? 'danger' : 'default'} note={t('roster.tile.absentNote')} />
          </StatGrid>
          {near.length > 0 && (
            <div data-testid="roster-import-near" className="flex flex-col gap-1.5">
              <p data-testid="roster-import-near-title" className="text-sm font-medium">
                {t('roster.near.title')} · {near.length}
              </p>
              <p data-testid="roster-import-near-hint" className="text-caption text-fg-muted">
                {t('roster.near.hint')}
              </p>
              <ul data-testid="roster-import-near-list" className="max-h-48 overflow-y-auto rounded-lg border border-border text-sm">
                {near.slice(0, LISTED).map((r) => (
                  <li key={r.line} data-testid={`roster-near-${r.line}`} className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-1.5 last:border-b-0">
                    <span data-testid={`roster-near-text-${r.line}`} className="min-w-0 flex-1">
                      {t('roster.near.line', { line: r.line, name: r.name })}
                      {r.institutional_id && (
                        <span data-testid={`roster-near-id-${r.line}`} dir="ltr" className="ms-2 font-mono text-xs text-fg-muted">
                          {r.institutional_id}
                        </span>
                      )}
                    </span>
                    <Badge testId={`roster-near-flag-${r.line}`} tone="warning">
                      {t('roster.near.flag')}
                    </Badge>
                  </li>
                ))}
              </ul>
              {near.length > LISTED && (
                <p data-testid="roster-import-near-more" className="text-xs text-fg-muted">
                  {t('roster.moreErrors', { count: near.length - LISTED })}
                </p>
              )}
            </div>
          )}
          {errors.length > 0 && (
            <div data-testid="roster-import-errors" className="flex flex-col gap-1">
              <p data-testid="roster-import-errors-title" className="text-sm font-medium">
                {t('roster.errorsTitle')}
              </p>
              <ul data-testid="roster-import-errors-list" className="max-h-48 overflow-y-auto rounded-lg border border-border text-sm">
                {errors.slice(0, LISTED).map((r) => (
                  <li key={r.line} data-testid={`roster-error-${r.line}`} className="border-b border-border px-3 py-1.5 last:border-b-0">
                    {t('roster.errorLine', { line: r.line, errors: r.errors.map((e) => t(`roster.rowError.${e}`)).join(' · ') })}
                  </li>
                ))}
              </ul>
              {errors.length > LISTED && (
                <p data-testid="roster-import-errors-more" className="text-xs text-fg-muted">
                  {t('roster.moreErrors', { count: errors.length - LISTED })}
                </p>
              )}
            </div>
          )}
          {needsConfirm && (
            <div data-testid="roster-import-groups" className="flex flex-col gap-2 rounded-lg border border-border p-3">
              <p data-testid="roster-import-groups-title" className="text-sm font-medium">
                {t('roster.unknownGroups')}
              </p>
              <p data-testid="roster-import-groups-list" className="flex flex-wrap gap-1">
                {(preview.unknown_groups ?? []).map((g) => (
                  <Badge key={`${g.kind}-${g.name}`} testId={`roster-group-${g.kind}-${g.name}`}>
                    {`${t(`students.kind.${g.kind}`)} · ${g.name}${g.students !== undefined ? ` · ${t('roster.groupStudents', { count: g.students })}` : ''}`}
                  </Badge>
                ))}
              </p>
              <Checkbox
                testId="roster-import-create-groups"
                label={t('roster.createGroups')}
                checked={createGroups}
                onChange={(e) => {
                  commit.reset()
                  setCreateGroups(e.target.checked)
                }}
              />
            </div>
          )}
          <div data-testid="roster-import-options" role="group" aria-label={t('roster.options')} className="flex flex-col gap-3 rounded-lg border border-border p-3">
            <Checkbox
              testId="roster-import-invite"
              label={canInvite ? t('roster.invite.label', { count: preview.summary.invitable }) : t('roster.invite.labelNone')}
              hint={
                !joinEnabled
                  ? t('roster.invite.closed')
                  : preview.summary.invitable === 0
                    ? t('roster.invite.none')
                    : preview.summary.invitable < preview.summary.new
                      ? `${t('roster.invite.hint')} ${t('roster.invite.partial', { invitable: preview.summary.invitable, total: preview.summary.new })}`
                      : t('roster.invite.hint')
              }
              disabled={!canInvite}
              checked={inviteNew && canInvite}
              onChange={(e) => {
                commit.reset()
                setInviteNew(e.target.checked)
              }}
            />
            <Checkbox
              testId="roster-import-remove"
              label={t('roster.remove.label')}
              hint={preview.summary.absent === 0 ? t('roster.remove.none') : t('roster.remove.hint')}
              disabled={preview.summary.absent === 0}
              checked={removing}
              onChange={(e) => {
                commit.reset()
                setRemoveAbsent(e.target.checked)
                setRemoveConfirmed(false)
              }}
            />
            {removing && (
              <div data-testid="roster-import-absent" className="flex flex-col gap-2 rounded-lg bg-danger-subtle p-3">
                <p data-testid="roster-import-absent-title" className="text-sm font-medium text-danger-fg">
                  {t('roster.remove.listTitle', { count: preview.summary.absent })}
                </p>
                <ul data-testid="roster-import-absent-list" className="max-h-40 overflow-y-auto rounded-lg border border-border bg-surface text-sm">
                  {(preview.absent ?? []).map((a, i) => (
                    <li key={a.entry_id ?? a.member_id ?? i} data-testid={`roster-absent-${i}`} className="flex flex-wrap gap-x-2 border-b border-border px-3 py-1.5 last:border-b-0">
                      <span data-testid={`roster-absent-name-${i}`}>{a.name}</span>
                      <AltName name={a.alt_name} testId={`roster-absent-alt-name-${i}`} />
                      {a.institutional_id && (
                        <span data-testid={`roster-absent-id-${i}`} dir="ltr" className="font-mono text-xs text-fg-muted">
                          {a.institutional_id}
                        </span>
                      )}
                    </li>
                  ))}
                </ul>
                {preview.summary.absent > (preview.absent ?? []).length && (
                  <p data-testid="roster-import-absent-more" className="text-xs text-fg-muted">
                    {t('roster.moreErrors', { count: preview.summary.absent - (preview.absent ?? []).length })}
                  </p>
                )}
                <p data-testid="roster-import-absent-history" className="text-caption text-fg-muted">
                  {t('roster.remove.history')}
                </p>
                <Checkbox
                  testId="roster-import-remove-confirm"
                  label={t('roster.remove.confirm', { count: preview.summary.absent })}
                  checked={removeConfirmed}
                  onChange={(e) => {
                    commit.reset()
                    setRemoveConfirmed(e.target.checked)
                  }}
                />
              </div>
            )}
          </div>
          <p data-testid="roster-import-nochange" className="text-caption text-fg-muted">
            {t('roster.noChange')}
          </p>
        </>
      )}
      {step === 'import' && summary && (
        <div data-testid="roster-import-result" className="flex flex-col gap-3">
          <p data-testid="roster-import-result-title" className="text-body font-semibold">
            {t('roster.doneTitle')}
          </p>
          <dl data-testid="roster-import-result-list" className="grid grid-cols-[1fr_auto] gap-x-6 gap-y-1.5 rounded-lg border border-border p-3 text-sm">
            {(
              [
                ['created', summary.created, true],
                ['updated', summary.updated, true],
                ['skipped', summary.skipped, true],
                ['groups', summary.groups_created, summary.groups_created > 0],
                ['removed', summary.removed ?? 0, removing],
                ['removedMembers', summary.removed_members ?? 0, removing && (summary.removed_members ?? 0) !== (summary.removed ?? 0)],
                ['invited', summary.invited ?? 0, inviteNew && canInvite],
                ['notInvited', summary.not_invited ?? 0, (summary.not_invited ?? 0) > 0 && inviteNew && canInvite],
              ] as const
            )
              .filter(([, , shown]) => shown)
              .map(([k, n]) => (
                <div key={k} data-testid={`roster-result-row-${k}`} className="contents">
                  <dt data-testid={`roster-result-${k}-label`}>{t(`roster.result.${k}`)}</dt>
                  <dd data-testid={`roster-result-${k}`} className="font-semibold tabular-nums">
                    {n}
                  </dd>
                </div>
              ))}
          </dl>
          {(summary.removed ?? 0) > 0 && (
            <p data-testid="roster-result-history" className="text-caption text-fg-muted">
              {t('roster.result.history')}
            </p>
          )}
          {summary.invite_cap_reached && (
            <p data-testid="roster-result-cap" className="text-caption text-warning-fg">
              {t('roster.result.cap')}
            </p>
          )}
          {nearCommitted > 0 && (
            <p data-testid="roster-result-near" className="text-caption text-fg-muted">
              {t('roster.near.hint')}
            </p>
          )}
        </div>
      )}
      {step !== 'import' && errorKey && (
        <div data-testid="roster-import-failure" className="flex flex-col items-start gap-2">
          <FormError testId="roster-import-error" message={t(errorKey)} />
          {needsRerun && (
            <Button testId="roster-import-rerun" variant="secondary" size="sm" loading={check.isPending} onClick={rerun}>
              {t('roster.rerun')}
            </Button>
          )}
        </div>
      )}
    </div>
  )

  if (isPhone) {
    return (
      <BottomSheet testId="roster-import" open={open} onClose={close} title={t('roster.dialogTitle')} closeLabel={t('common.close')} footer={footer} busy={commit.isPending}>
        {body}
      </BottomSheet>
    )
  }
  return (
    <Dialog
      testId="roster-import"
      open={open}
      onClose={close}
      title={t('roster.dialogTitle')}
      description={t('roster.dialogHint')}
      icon="upload"
      size="xl"
      closeLabel={t('common.close')}
      footer={footer}
      busy={commit.isPending}
    >
      {body}
    </Dialog>
  )
}

/** The class's official list, as imported. */
export function RosterList({ classId }: { classId: string }) {
  const { t } = useI18n()
  const roster = useInfiniteQuery(rosterQuery(classId))
  const rows = roster.data?.pages.flatMap((p) => p.entries) ?? []
  const first = roster.data?.pages[0]
  if (roster.isPending) return <SkeletonText testId="roster-loading" lines={4} />
  if (roster.isError) return <FormError testId="roster-error" message={t(errorMessageKey(roster.error))} />
  return (
    <div data-testid="roster" className="flex flex-col gap-3">
      {first && first.total > 0 && (
        <p data-testid="roster-totals" className="text-sm text-fg-muted">
          {t('roster.totals', { count: first.total, claimed: first.claimed })}
        </p>
      )}
      <Table<RosterEntry>
        testId="roster-table"
        caption={t('roster.title')}
        rows={rows}
        rowKey={(e) => e.id}
        empty={<EmptyState testId="roster-empty" icon="inbox" title={t('roster.empty')} description={t('roster.emptyHint')} />}
        columns={[
          {
            key: 'name',
            header: t('students.name'),
            cell: (e) => (
              <span data-testid={`roster-name-${e.id}`} className="font-medium">
                {e.name}
                <AltName name={e.alt_name} testId={`roster-alt-name-${e.id}`} className="block font-normal" />
              </span>
            ),
          },
          {
            key: 'id',
            header: t('roster.field.institutional_id'),
            cell: (e) => (
              <span data-testid={`roster-id-${e.id}`} dir="ltr" className="font-mono text-xs">
                {e.institutional_id ?? '—'}
              </span>
            ),
          },
          {
            key: 'email',
            header: t('roster.field.email'),
            cell: (e) => (
              <span data-testid={`roster-email-${e.id}`} dir="ltr" className="text-xs text-fg-muted">
                {e.email ?? '—'}
              </span>
            ),
          },
          {
            key: 'groups',
            header: t('students.groups'),
            cell: (e) => (
              <span data-testid={`roster-groups-${e.id}`} className="flex flex-wrap gap-1">
                {e.groups.map((g) => (
                  <Badge key={g.id} testId={`roster-chip-${e.id}-${g.id}`} tone="brand">
                    {g.name}
                  </Badge>
                ))}
              </span>
            ),
          },
          {
            key: 'status',
            header: t('roster.status'),
            cell: (e) => (
              <Badge testId={`roster-status-${e.id}`} tone={e.claimed ? 'success' : 'neutral'}>
                {e.claimed ? t('roster.claimed') : t('roster.unclaimed')}
              </Badge>
            ),
          },
        ]}
      />
      {roster.hasNextPage && (
        <div data-testid="roster-more" className="flex justify-center">
          <Button testId="roster-load-more" variant="secondary" size="sm" loading={roster.isFetchingNextPage} onClick={() => void roster.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
    </div>
  )
}
