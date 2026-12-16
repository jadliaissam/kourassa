// "Photo d'une liste imprimée" in the roster import's file step (docs/specs/
// roster.md "From a photo", ai.md "Class list from a photo"). The professor
// takes or picks a photo of a printed list; it is made smaller here, uploaded
// (purpose roster_photo, deleted by the server within a day) and read by the
// professor's AI key. The rows come back for checking and fixing in a table;
// "Continuer" turns them into the CSV the import reads and hands the draft
// to the wizard, whose columns, check and import steps follow as for a file.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ChangeEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { aiKeysQuery, aiRequestQuery, isSettled, PROVIDER_NAME, PROVIDERS, type Provider } from '../app/ai-api'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { controlClasses } from '../ui/field-styles'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Select } from '../ui/Select'
import { GENERATE_ERRORS, GENERATION_FAILURES } from '../workspace/ai-drafts-api'
import {
  photoCsv,
  shrinkPhoto,
  ROSTER_PHOTO_MAX_BYTES,
  ROSTER_PHOTO_TYPES,
  startInlineImport,
  startPhotoRead,
  type PhotoStudent,
  type RosterImport,
} from '../workspace/roster-api'

const START_ERRORS: Partial<Record<string, MessageKey>> = {
  ...GENERATE_ERRORS,
  invalid_file_id: 'roster.photo.error.photo',
  file_too_large: 'roster.photo.error.tooLarge',
  type_not_allowed: 'roster.photo.error.type',
  files_not_configured: 'files.error.files_not_configured',
  upload_refused: 'files.error.upload_refused',
  class_read_only: 'class.error.readOnly',
  too_many_drafts: 'roster.photo.error.tooManyDrafts',
  roster_too_large: 'roster.error.tooLarge',
}
const FAILURES: Partial<Record<string, MessageKey>> = {
  ...GENERATION_FAILURES,
  ai_photo_unreadable: 'roster.photo.failure.unreadable',
  ai_target_gone: 'roster.photo.failure.empty',
}

const FIELDS = ['institutional_id', 'last_name', 'first_name', 'name_ar', 'email', 'group'] as const
const FIELD_LABEL: Record<(typeof FIELDS)[number], MessageKey> = {
  institutional_id: 'roster.photo.col.id',
  last_name: 'roster.photo.col.last',
  first_name: 'roster.photo.col.first',
  name_ar: 'roster.photo.col.ar',
  email: 'roster.photo.col.email',
  group: 'roster.photo.col.group',
}
const blank = (): PhotoStudent => ({ institutional_id: '', last_name: '', first_name: '', name_ar: '', email: '', group: '' })
/** A row the import would refuse: no name, or neither ID nor email. */
const incomplete = (r: PhotoStudent) => {
  const filled = FIELDS.some((f) => r[f].trim() !== '')
  const named = r.last_name.trim() !== '' || r.first_name.trim() !== '' || r.name_ar.trim() !== ''
  return filled && (!named || (r.institutional_id.trim() === '' && r.email.trim() === ''))
}

export function RosterPhotoRead({ classId, onDraft, onCancel }: { classId: string; onDraft: (d: RosterImport) => void; onCancel: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const keys = useQuery(aiKeysQuery({ kind: 'own' }))
  const own = (keys.data ?? []).map((k) => k.provider)
  const [chosen, setChosen] = useState<Provider | null>(null)
  // The professor's first key, else the first provider (an org key may serve the class).
  const provider = chosen ?? own[0] ?? PROVIDERS[0]
  const [runId, setRunId] = useState<string | null>(null)
  const [rows, setRows] = useState<PhotoStudent[] | null>(null)
  const [pickError, setPickError] = useState<MessageKey | null>(null)

  const start = useMutation({
    mutationFn: async (photo: File) => startPhotoRead(classId, provider, await shrinkPhoto(photo)),
    onSuccess: (r) => {
      setRunId(r.id)
      void qc.invalidateQueries({ queryKey: ['ai', 'usage'] })
    },
  })
  const request = useQuery({
    ...aiRequestQuery(runId ?? ''),
    enabled: runId !== null && rows === null,
    // The done event refetches it too; this covers a missed event.
    refetchInterval: (q) => (isSettled(q.state.data) ? false : 2000),
  })
  const r = request.data?.id === runId ? request.data : undefined
  const read = r?.status === 'done' ? r.students : undefined
  if (rows === null && read) setRows(read.length > 0 ? read.map((s) => ({ ...blank(), ...s })) : [blank()])
  const expired = r?.status === 'done' && !read
  const failed = r?.status === 'failed' || r?.status === 'canceled' || expired
  const running = runId !== null && rows === null && !failed

  const save = useMutation({
    mutationFn: () => startInlineImport(classId, photoCsv(rows ?? []), 'liste-photo.csv'),
    onSuccess: onDraft,
  })

  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    const ext = file.name.includes('.') ? file.name.split('.').pop()!.toLowerCase() : ''
    // A phone's camera may name its photo oddly: its type says what it is.
    if (!file.type.startsWith('image/') && !ROSTER_PHOTO_TYPES.includes(ext)) return setPickError('roster.photo.error.type')
    if (file.size === 0) return setPickError('files.error.invalid_size')
    if (file.size > 4 * ROSTER_PHOTO_MAX_BYTES) return setPickError('roster.photo.error.tooLarge')
    setPickError(null)
    start.mutate(file)
  }
  const again = () => {
    setRunId(null)
    setRows(null)
    start.reset()
    save.reset()
  }
  const edit = (i: number, f: (typeof FIELDS)[number], v: string) => setRows((rs) => rs!.map((row, j) => (j === i ? { ...row, [f]: v } : row)))

  if (rows !== null) {
    const kept = rows.filter((row) => FIELDS.some((f) => row[f].trim() !== ''))
    const bad = rows.filter(incomplete).length
    return (
      <div data-testid="roster-photo-review" className="flex flex-col gap-3">
        <p data-testid="roster-photo-review-hint" className="text-sm text-fg-muted">
          {t('roster.photo.reviewHint', { count: kept.length })}
        </p>
        <div data-testid="roster-photo-rows" className="flex max-h-[50vh] flex-col gap-2 overflow-y-auto">
          {rows.map((row, i) => (
            <div
              key={i}
              data-testid={`roster-photo-row-${i}`}
              className={`grid grid-cols-2 gap-1.5 rounded-lg border p-2 sm:grid-cols-[repeat(6,minmax(0,1fr))_auto] ${incomplete(row) ? 'border-warning' : 'border-border'}`}
            >
              {FIELDS.map((f) => (
                <input
                  key={f}
                  data-testid={`roster-photo-row-${i}-${f}`}
                  aria-label={`${t(FIELD_LABEL[f])} ${i + 1}`}
                  placeholder={t(FIELD_LABEL[f])}
                  dir={f === 'name_ar' ? 'rtl' : 'auto'}
                  value={row[f]}
                  disabled={save.isPending}
                  onChange={(e) => edit(i, f, e.target.value)}
                  className={controlClasses(undefined, 'h-9 text-body-sm')}
                />
              ))}
              <IconButton
                testId={`roster-photo-row-${i}-delete`}
                label={t('roster.photo.deleteRow', { n: i + 1 })}
                icon="trash"
                size="sm"
                disabled={save.isPending}
                onClick={() => setRows((rs) => rs!.filter((_, j) => j !== i))}
              />
            </div>
          ))}
        </div>
        <div data-testid="roster-photo-review-tools" className="flex flex-wrap gap-2">
          <Button testId="roster-photo-add" variant="ghost" size="sm" icon="plus" disabled={save.isPending} onClick={() => setRows((rs) => [...rs!, blank()])}>
            {t('roster.photo.addRow')}
          </Button>
          <Button testId="roster-photo-again" variant="ghost" size="sm" icon="refresh" disabled={save.isPending} onClick={again}>
            {t('roster.photo.again')}
          </Button>
        </div>
        {bad > 0 && (
          <p data-testid="roster-photo-incomplete" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-body-sm text-warning-fg">
            {t('roster.photo.incomplete', { count: bad })}
          </p>
        )}
        {save.isError && <FormError testId="roster-photo-save-error" message={t(errorMessageKey(save.error, START_ERRORS))} />}
        <div data-testid="roster-photo-review-actions" className="flex justify-end gap-2">
          <Button testId="roster-photo-cancel" variant="ghost" disabled={save.isPending} onClick={onCancel}>
            {t('common.cancel')}
          </Button>
          <Button testId="roster-photo-continue" disabled={kept.length === 0} loading={save.isPending} onClick={() => save.mutate()}>
            {t('roster.photo.continue')}
          </Button>
        </div>
      </div>
    )
  }

  if (running || start.isPending) {
    return (
      <div data-testid="roster-photo-running" className="flex flex-col gap-3">
        <p data-testid="roster-photo-running-label" role="status" className="text-body-sm font-semibold">
          {t('roster.photo.running')}
        </p>
        <div data-testid="roster-photo-progress" role="progressbar" aria-label={t('roster.photo.running')} className="h-1.5 overflow-hidden rounded-pill bg-accent-subtle">
          <div data-testid="roster-photo-progress-fill" className="h-full w-2/5 rounded-pill bg-brand motion-safe:animate-pulse" />
        </div>
      </div>
    )
  }

  const failure = failed ? t(FAILURES[expired ? 'ai_target_gone' : (r?.error_code ?? '')] ?? 'roster.photo.failure.generic') : null
  const startError = pickError ? t(pickError) : start.isError ? t(errorMessageKey(start.error, START_ERRORS)) : null
  return (
    <div data-testid="roster-photo" className="flex flex-col gap-3">
      <p data-testid="roster-photo-hint" className="text-sm text-fg-muted">
        {t('roster.photo.hint')}
      </p>
      <Select
        testId="roster-photo-provider"
        label={t('aiGen.provider')}
        value={provider}
        onChange={(e) => setChosen(e.target.value as Provider)}
        options={PROVIDERS.map((p) => ({ value: p, label: own.includes(p) ? t('aiGen.ownKey', { provider: t(PROVIDER_NAME[p]) }) : t(PROVIDER_NAME[p]) }))}
        hint={t('roster.photo.keyHint')}
      />
      <label
        data-testid="roster-photo-pick"
        className="flex cursor-pointer flex-col items-center gap-1.5 rounded-xl border-2 border-dashed border-border-strong px-4 py-6 text-center focus-within:border-accent hover:bg-surface-subtle"
      >
        <Icon testId="roster-photo-pick-icon" name="image" size={22} />
        <span data-testid="roster-photo-pick-title" className="text-body font-medium">
          {t('roster.photo.pick')}
        </span>
        <input
          data-testid="roster-photo-file"
          type="file"
          accept="image/*"
          onChange={pick}
          className="max-w-full text-sm file:me-3 file:rounded-lg file:border-0 file:bg-surface-muted file:px-3 file:py-1.5"
        />
      </label>
      {failure && <FormError testId="roster-photo-failure" message={failure} />}
      {startError && <FormError testId="roster-photo-error" message={startError} />}
      <div data-testid="roster-photo-actions" className="flex justify-end">
        <Button testId="roster-photo-back" variant="ghost" onClick={onCancel}>
          {t('roster.photo.back')}
        </Button>
      </div>
    </div>
  )
}
