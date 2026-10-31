import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type ChangeEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { EmptyState } from '../ui/EmptyState'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { useToast } from '../ui/toast-context'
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
}

const importError = (err: unknown) => errorMessageKey(err, IMPORT_ERRORS)

/** The mapping's single-column fields, in form order. */
const FIELDS = ['institutional_id', 'email', 'cours', 'td', 'tp'] as const

const column = (headers: string[], i: number) => `${String.fromCharCode(65 + i)} · ${headers[i] || '—'}`

/** The import wizard: file → columns → preview → import. Closing a draft discards it. */
export function RosterImportModal({ classId, open, onClose }: { classId: string; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [draft, setDraft] = useState<RosterImport | null>(null)
  const [mapping, setMapping] = useState<RosterMapping | null>(null)
  const [preview, setPreview] = useState<RosterPreview | null>(null)
  const [createGroups, setCreateGroups] = useState(false)
  const [pickError, setPickError] = useState<MessageKey | null>(null)

  // Bumped on close: an upload that finishes after it is a stale draft.
  const session = useRef(0)
  // A confirmation of new groups belongs to one preview.
  const clearPreview = () => {
    setPreview(null)
    setCreateGroups(false)
  }
  const reset = () => {
    setDraft(null)
    setMapping(null)
    setPreview(null)
    setCreateGroups(false)
    setPickError(null)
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

  const start = useMutation({
    mutationFn: async (file: File) => {
      const started = session.current
      return { draft: await startImport(classId, file), session: started }
    },
    onSuccess: ({ draft: d, session: started }) => {
      if (started !== session.current) {
        // Closed while uploading: drop the draft nobody will see.
        void discardImport(classId, d.id).catch(() => {})
        return
      }
      setDraft(d)
      setMapping(d.mapping)
    },
  })
  const check = useMutation({
    mutationFn: () => previewImport(classId, draft!.id, mapping!),
    onSuccess: (p) => setPreview(p),
  })
  const commit = useMutation({
    mutationFn: () => commitImport(queryClient, classId, draft!.id, mapping!, createGroups),
    onSuccess: (s) => {
      toast.push({ kind: 'success', message: t('roster.done', { created: s.created, updated: s.updated, skipped: s.skipped }) })
      reset()
      onClose()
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

  const step = !draft ? 'file' : !preview ? 'map' : 'preview'
  const setField = (f: keyof RosterMapping, v: string) => {
    clearPreview()
    setMapping((m) => {
      if (!m) return m
      if (f === 'name') return m
      return { ...m, [f]: v === '' ? null : Number(v) }
    })
  }
  const setName = (i: 0 | 1, v: string) => {
    setMapping((m) => {
      if (!m) return m
      const name = [...m.name]
      if (v === '') name.splice(i)
      else name[i] = Number(v)
      return { ...m, name: name.filter((x) => x !== undefined) }
    })
  }
  const options = (headers: string[]) => headers.map((_, i) => ({ value: String(i), label: column(headers, i) }))
  const canPreview = mapping !== null && mapping.name.length > 0 && (mapping.institutional_id !== null || mapping.email !== null)
  const importable = preview ? preview.counts.new + preview.counts.update : 0
  const needsConfirm = (preview?.unknown_groups.length ?? 0) > 0
  const errors = preview?.rows.filter((r) => r.status === 'error') ?? []

  return (
    <Modal
      testId="roster-import"
      open={open}
      onClose={close}
      title={t('roster.import')}
      closeLabel={t('common.close')}
      footer={
        step === 'map' ? (
          <Button testId="roster-import-preview" disabled={!canPreview} loading={check.isPending} onClick={() => check.mutate()}>
            {t('roster.previewAction')}
          </Button>
        ) : step === 'preview' ? (
          <>
            <Button testId="roster-import-back" variant="ghost" onClick={() => clearPreview()}>
              {t('roster.back')}
            </Button>
            <Button
              testId="roster-import-commit"
              disabled={importable === 0 || (needsConfirm && !createGroups)}
              loading={commit.isPending}
              onClick={() => commit.mutate()}
            >
              {t('roster.commit', { count: importable })}
            </Button>
          </>
        ) : undefined
      }
    >
      <div data-testid="roster-import-content" className="flex flex-col gap-4 p-5">
        {step === 'file' && (
          <>
            <p data-testid="roster-import-hint" className="text-sm text-fg-muted">
              {t('roster.fileHint')}
            </p>
            <label data-testid="roster-import-pick" className="flex flex-col gap-1.5 text-sm font-medium">
              {t('roster.file')}
              <input
                data-testid="roster-import-file"
                type="file"
                accept=".csv,.xlsx"
                disabled={start.isPending}
                onChange={pick}
                className="text-sm file:me-3 file:rounded-lg file:border-0 file:bg-surface-muted file:px-3 file:py-1.5"
              />
            </label>
            {start.isPending && <SkeletonText testId="roster-import-reading" lines={2} />}
            {(pickError || start.error) && <FormError testId="roster-import-error" message={t(pickError ?? importError(start.error))} />}
          </>
        )}
        {step === 'map' && draft && mapping && (
          <>
            <p data-testid="roster-import-summary" className="text-sm text-fg-muted">
              {t('roster.rows', { count: draft.row_count, name: draft.file_name })}
            </p>
            <div data-testid="roster-import-map" className="grid gap-3 sm:grid-cols-2">
              <Select
                testId="roster-map-name"
                label={t('roster.field.name')}
                placeholder="—"
                value={mapping.name[0] !== undefined ? String(mapping.name[0]) : ''}
                onChange={(e) => {
                  clearPreview()
                  setName(0, e.target.value)
                }}
                options={options(draft.headers)}
              />
              <Select
                testId="roster-map-name2"
                label={t('roster.field.name2')}
                placeholder="—"
                disabled={mapping.name.length === 0}
                value={mapping.name[1] !== undefined ? String(mapping.name[1]) : ''}
                onChange={(e) => {
                  clearPreview()
                  setName(1, e.target.value)
                }}
                options={options(draft.headers)}
              />
              {FIELDS.map((f) => (
                <Select
                  key={f}
                  testId={`roster-map-${f.replace('_', '-')}`}
                  label={t(`roster.field.${f}`)}
                  placeholder="—"
                  value={mapping[f] !== null ? String(mapping[f]) : ''}
                  onChange={(e) => setField(f, e.target.value)}
                  options={options(draft.headers)}
                />
              ))}
            </div>
            {!canPreview && (
              <p data-testid="roster-import-need" className="text-sm text-fg-muted">
                {t('roster.needKey')}
              </p>
            )}
            {check.error && <FormError testId="roster-import-error" message={t(importError(check.error))} />}
          </>
        )}
        {step === 'preview' && preview && (
          <>
            <div data-testid="roster-import-counts" className="flex flex-wrap gap-2">
              <Badge testId="roster-count-new" tone="success">
                {t('roster.count.new', { count: preview.counts.new })}
              </Badge>
              <Badge testId="roster-count-update" tone="brand">
                {t('roster.count.update', { count: preview.counts.update })}
              </Badge>
              <Badge testId="roster-count-error" tone={preview.counts.error ? 'danger' : 'neutral'}>
                {t('roster.count.error', { count: preview.counts.error })}
              </Badge>
            </div>
            {errors.length > 0 && (
              <div data-testid="roster-import-errors" className="flex flex-col gap-1">
                <p data-testid="roster-import-errors-title" className="text-sm font-medium">
                  {t('roster.errorsTitle')}
                </p>
                <ul data-testid="roster-import-errors-list" className="max-h-48 overflow-y-auto rounded-lg border border-border text-sm">
                  {errors.slice(0, 50).map((r) => (
                    <li key={r.line} data-testid={`roster-error-${r.line}`} className="border-b border-border px-3 py-1.5 last:border-b-0">
                      {t('roster.errorLine', { line: r.line, errors: r.errors.map((e) => t(`roster.rowError.${e}`)).join(' · ') })}
                    </li>
                  ))}
                </ul>
                {errors.length > 50 && (
                  <p data-testid="roster-import-errors-more" className="text-xs text-fg-muted">
                    {t('roster.moreErrors', { count: errors.length - 50 })}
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
                  {preview.unknown_groups.map((g) => (
                    <Badge key={`${g.kind}-${g.name}`} testId={`roster-group-${g.kind}-${g.name}`}>
                      {`${t(`students.kind.${g.kind}`)} · ${g.name}`}
                    </Badge>
                  ))}
                </p>
                <Checkbox
                  testId="roster-import-create-groups"
                  label={t('roster.createGroups')}
                  checked={createGroups}
                  onChange={(e) => setCreateGroups(e.target.checked)}
                />
              </div>
            )}
            {commit.error && <FormError testId="roster-import-error" message={t(importError(commit.error))} />}
          </>
        )}
      </div>
    </Modal>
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
