// A survey's export studio, the professor's side (SV-T06): the columns (keep,
// rename, type, order, missing rule, pipeline, one-hot), the row steps, the
// format, a live preview, the recipes and the download. The server builds
// every file (docs/specs/surveys.md §9); this screen only edits the
// configuration and shows what the server answers. Identity columns are
// listed by the server only on an identified survey.
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Dialog } from '../ui/Dialog'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Select } from '../ui/Select'
import { Skeleton } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'
import {
  DETAIL_CODES,
  EXPORT_ERRORS,
  EXPORT_TYPES,
  MAX_NAME,
  MAX_RECIPE_NAME,
  cleanConfig,
  copyableQuery,
  deleteRecipe,
  downloadExport,
  msg,
  previewExport,
  recipesQuery,
  saveRecipe,
  type AvailableColumn,
  type ColumnConfig,
  type ExportConfig,
  type ExportPreview,
  type ExportSource,
  type FormatConfig,
  type FormatType,
  type Recipe,
  type RowOp,
} from '../workspace/surveys-export-api'
import type { Survey } from '../workspace/surveys-api'
import { MissingEditor, OneHotDialog, PipelineEditor, RowOpsEditor, type SourceOption } from './SurveyExportOps'

interface Props {
  classId: string
  s: Survey
  readOnly: boolean
  onBack: () => void
}

/** The text of a failed request: the translated code, then the server's detail where it names a path. */
function useErrorText() {
  const { t } = useI18n()
  return (err: unknown) => {
    const text = t(errorMessageKey(err, EXPORT_ERRORS))
    return isApiError(err) && DETAIL_CODES.has(err.code) && err.message ? `${text} (${err.message})` : text
  }
}

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const id = setTimeout(() => setV(value), ms)
    return () => clearTimeout(id)
  }, [value, ms])
  return v
}

/** Every available column, the configured ones first and in their order; the others are left out of the file. */
function reconcile(available: AvailableColumn[], listed: ColumnConfig[] | null): ColumnConfig[] {
  if (!listed) return available.map((a) => ({ source: a.id, include: a.default }))
  const seen = new Set(listed.map((c) => c.source))
  return [...listed, ...available.filter((a) => !seen.has(a.id)).map((a): ColumnConfig => ({ source: a.id, include: false }))]
}

export function SurveyExport({ classId, s, readOnly, onBack }: Props) {
  const { t } = useI18n()
  const toast = useToast()
  const errText = useErrorText()
  const [layout, setLayout] = useState<'wide' | 'long'>('wide')
  const [multi, setMulti] = useState<'joined' | 'expanded'>('joined')
  const [separator, setSeparator] = useState('')
  const [listed, setListed] = useState<ColumnConfig[] | null>(null)
  const [rows, setRows] = useState<RowOp[]>([])
  const [format, setFormat] = useState<FormatConfig>({ type: 'csv' })
  const [source, setSource] = useState<ExportSource>('')
  const [recipe, setRecipe] = useState<Recipe | null>(null)
  const [editing, setEditing] = useState<string | null>(null)
  const [copying, setCopying] = useState(false)
  const [naming, setNaming] = useState('')
  const [deleting, setDeleting] = useState<Recipe | null>(null)

  // The columns the layout offers.
  const catalog = useQuery({
    queryKey: ['classes', 'survey', classId, s.id, 'export-catalog', layout, multi, source] as const,
    queryFn: ({ signal }) => previewExport(classId, s.id, { layout, multi, columns: [], format: { type: 'csv' } }, source, signal),
    retry: false,
  })
  const available = catalog.data?.available
  const columns = useMemo(() => (available ? reconcile(available, listed) : []), [available, listed])
  const labelOf = useMemo(() => new Map((available ?? []).map((a) => [a.id, a])), [available])
  const config = useMemo(() => cleanConfig({ layout, multi, separator, columns, rows, format }), [layout, multi, separator, columns, rows, format])
  const wanted = useDebounced(config, 400)
  const preview = useQuery({
    queryKey: ['classes', 'survey', classId, s.id, 'export-preview', wanted, source] as const,
    queryFn: ({ signal }) => previewExport(classId, s.id, wanted, source, signal),
    enabled: available !== undefined,
    placeholderData: keepPreviousData,
    retry: false,
  })
  const p = preview.data
  const included = columns.filter((c) => c.include !== false).length
  const rowSources: SourceOption[] = useMemo(() => {
    const out = new Map<string, string>()
    for (const c of columns) if (c.include !== false) out.set(c.source, c.name || labelOf.get(c.source)?.label || c.source)
    for (const c of p?.columns ?? []) if (!out.has(c.source)) out.set(c.source, c.name)
    return [...out].map(([id, label]) => ({ id, label }))
  }, [columns, labelOf, p])
  const allSources: SourceOption[] = columns.map((c) => ({
    id: c.source,
    label: labelOf.get(c.source)?.label ?? c.source,
  }))

  const setColumn = (i: number, patch: Partial<ColumnConfig>) => setListed(columns.map((c, j) => (j === i ? { ...c, ...patch } : c)))
  const shift = (i: number, by: -1 | 1) => {
    const j = i + by
    if (j < 0 || j >= columns.length) return
    const out = [...columns]
    ;[out[i], out[j]] = [out[j]!, out[i]!]
    setListed(out)
  }
  const resetColumns = () => {
    setListed(null)
    setRows([])
  }

  const download = useMutation({
    mutationFn: () => downloadExport(classId, s.id, config, source),
    onSuccess: (name) =>
      toast.push({
        kind: 'success',
        message: t('surveys.export.downloaded', { name }),
      }),
  })

  const load = (r: Recipe) => {
    const c = r.config
    setLayout(c.layout ?? 'wide')
    setMulti(c.multi ?? 'joined')
    setSeparator(c.separator ?? '')
    setRows(c.rows ?? [])
    setFormat({ ...c.format, type: c.format?.type ?? 'csv' })
    setListed(c.columns?.length ? c.columns : null)
    setRecipe(r)
    setNaming(r.name)
  }
  const setFormatType = (type: FormatType) => setFormat({ ...format, type })

  const editingColumn = editing === null ? undefined : columns.find((c) => c.source === editing)
  const fmt = format.type ?? 'csv'

  return (
    <div data-testid="export" className="flex min-w-0 flex-col gap-4">
      <button type="button" data-testid="export-back" onClick={onBack} className="inline-flex min-h-11 items-center gap-1.5 self-start text-body-sm font-medium text-accent">
        <Icon testId="export-back-icon" name="chevronLeft" className="size-4 rtl:-scale-x-100" />
        {t('surveys.export.back')}
      </button>
      <div data-testid="export-head">
        <h2 data-testid="export-title" className="text-title-root md:text-title-1">
          {t('surveys.export.title')}
        </h2>
        <p data-testid="export-intro" dir="auto" className="mt-1 text-body-sm text-fg-muted">
          {t('surveys.export.intro', { title: s.title })}
        </p>
      </div>

      {catalog.isError && <FormError testId="export-catalog-error" message={errText(catalog.error)} />}
      {catalog.isPending && <Skeleton testId="export-loading" className="h-48 rounded-2xl" />}

      {available && (
        <>
          {/* Layout and filter */}
          <section data-testid="export-layout" aria-labelledby="export-layout-title" className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
            <h3 id="export-layout-title" data-testid="export-layout-title" className="text-title-3">
              {t('surveys.export.layout.title')}
            </h3>
            <div data-testid="export-layout-grid" className="grid gap-3.5 sm:grid-cols-3">
              <Select
                testId="export-layout-select"
                label={t('surveys.export.layout.layout')}
                hint={t('surveys.export.layout.resets')}
                value={layout}
                onChange={(e) => {
                  setLayout(e.target.value as 'wide' | 'long')
                  resetColumns()
                }}
                options={[
                  { value: 'wide', label: t('surveys.export.layout.wide') },
                  { value: 'long', label: t('surveys.export.layout.long') },
                ]}
              />
              <Select
                testId="export-multi-select"
                label={t('surveys.export.layout.multi')}
                value={multi}
                onChange={(e) => {
                  setMulti(e.target.value as 'joined' | 'expanded')
                  resetColumns()
                }}
                options={[
                  { value: 'joined', label: t('surveys.export.layout.joined') },
                  {
                    value: 'expanded',
                    label: t('surveys.export.layout.expanded'),
                  },
                ]}
              />
              <Input
                testId="export-separator"
                label={t('surveys.export.layout.separator')}
                hint={t('surveys.export.layout.separatorHint')}
                dir="auto"
                maxLength={10}
                disabled={multi === 'expanded'}
                value={separator}
                onChange={(e) => setSeparator(e.target.value)}
              />
            </div>
            {s.access !== 'signin' && (
              <Select
                testId="export-source"
                label={t('surveys.export.source.label')}
                value={source}
                onChange={(e) => setSource(e.target.value as ExportSource)}
                options={[
                  { value: '', label: t('surveys.export.source.all') },
                  { value: 'class', label: t('surveys.export.source.class') },
                  { value: 'public', label: t('surveys.export.source.public') },
                ]}
              />
            )}
          </section>

          {/* Columns */}
          <section data-testid="export-columns" aria-labelledby="export-columns-title" className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
            <div data-testid="export-columns-head" className="flex flex-wrap items-center justify-between gap-2">
              <h3 id="export-columns-title" data-testid="export-columns-title" className="text-title-3">
                {t('surveys.export.columns.title')}
              </h3>
              <span data-testid="export-columns-count" className="text-body-sm text-fg-muted">
                {t('surveys.export.columns.count', {
                  included,
                  total: columns.length,
                })}
              </span>
            </div>
            {s.anonymous && (
              <p data-testid="export-anonymous" className="text-body-sm text-fg-secondary">
                {t('surveys.export.columns.anonymous')}
              </p>
            )}
            <ul data-testid="export-column-list" className="flex flex-col gap-2">
              {columns.map((c, i) => {
                const a = labelOf.get(c.source)
                const off = c.include === false
                const steps = (c.pipeline?.length ?? 0) + (c.onehot ? 1 : 0) + (c.missing?.action && c.missing.action !== 'blank' ? 1 : 0)
                const id = `export-column-${c.source}`
                return (
                  <li key={c.source} data-testid={id} className={`flex flex-wrap items-end gap-2 rounded-xl border border-border p-2.5 ${off ? 'opacity-60' : ''}`}>
                    <div data-testid={`${id}-include-box`} className="flex min-h-11 items-center">
                      <Checkbox
                        testId={`${id}-include`}
                        label={t('surveys.export.columns.include', {
                          name: a?.label ?? c.source,
                        })}
                        checked={!off}
                        onChange={(e) => setColumn(i, { include: e.target.checked })}
                      />
                    </div>
                    <div data-testid={`${id}-name-box`} className="min-w-0 flex-1 basis-48">
                      <Input
                        testId={`${id}-name`}
                        label={t('surveys.export.columns.name')}
                        dir="auto"
                        maxLength={MAX_NAME}
                        placeholder={a?.label ?? c.source}
                        value={c.name ?? ''}
                        onChange={(e) => setColumn(i, { name: e.target.value })}
                      />
                    </div>
                    <div data-testid={`${id}-type-box`} className="basis-36">
                      <Select
                        testId={`${id}-type`}
                        label={t('surveys.export.columns.type')}
                        value={c.type ?? ''}
                        onChange={(e) =>
                          setColumn(i, {
                            type: e.target.value === '' ? undefined : (e.target.value as ColumnConfig['type']),
                          })
                        }
                        options={[
                          { value: '', label: t('surveys.export.type.auto') },
                          ...EXPORT_TYPES.map((x) => ({
                            value: x,
                            label: t(msg(`surveys.export.type.${x}`)),
                          })),
                        ]}
                      />
                    </div>
                    <div data-testid={`${id}-actions`} className="flex items-center gap-1">
                      {steps > 0 && (
                        <span data-testid={`${id}-steps`} className="text-caption text-fg-muted">
                          {t('surveys.export.columns.steps', { count: steps })}
                        </span>
                      )}
                      <Button testId={`${id}-edit`} size="sm" variant="secondary" icon="settings" onClick={() => setEditing(c.source)}>
                        {t('surveys.export.columns.edit')}
                      </Button>
                      <IconButton testId={`${id}-up`} icon="chevronUp" label={t('surveys.export.moveUp')} size="sm" disabled={i === 0} onClick={() => shift(i, -1)} />
                      <IconButton testId={`${id}-down`} icon="chevronDown" label={t('surveys.export.moveDown')} size="sm" disabled={i === columns.length - 1} onClick={() => shift(i, 1)} />
                    </div>
                  </li>
                )
              })}
            </ul>
          </section>

          {/* Row steps */}
          <section data-testid="export-rows" aria-labelledby="export-rows-title" className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
            <h3 id="export-rows-title" data-testid="export-rows-title" className="text-title-3">
              {t('surveys.export.rows.title')}
            </h3>
            <RowOpsEditor testId="export-row-ops" rows={rows} sources={rowSources} onChange={setRows} />
          </section>

          {/* Format */}
          <section data-testid="export-format" aria-labelledby="export-format-title" className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
            <h3 id="export-format-title" data-testid="export-format-title" className="text-title-3">
              {t('surveys.export.format.title')}
            </h3>
            <SegmentedControl
              testId="export-format-type"
              label={t('surveys.export.format.title')}
              value={fmt}
              onChange={(v) => setFormatType(v as FormatType)}
              options={[
                { value: 'csv', label: 'CSV' },
                { value: 'xlsx', label: 'XLSX' },
                { value: 'json', label: 'JSON' },
              ]}
            />
            {fmt === 'csv' && (
              <div data-testid="export-format-csv" className="flex flex-col gap-3">
                <div data-testid="export-format-csv-grid" className="grid gap-3.5 sm:grid-cols-3">
                  <Select
                    testId="export-format-delimiter"
                    label={t('surveys.export.format.delimiter')}
                    value={format.delimiter ?? ','}
                    onChange={(e) => setFormat({ ...format, delimiter: e.target.value })}
                    options={[
                      { value: ',', label: t('surveys.export.format.comma') },
                      {
                        value: ';',
                        label: t('surveys.export.format.semicolon'),
                      },
                      { value: '|', label: t('surveys.export.format.pipe') },
                    ]}
                  />
                  <Select
                    testId="export-format-quote"
                    label={t('surveys.export.format.quote')}
                    value={format.quote ?? '"'}
                    onChange={(e) => setFormat({ ...format, quote: e.target.value })}
                    options={[
                      {
                        value: '"',
                        label: t('surveys.export.format.doubleQuote'),
                      },
                      {
                        value: "'",
                        label: t('surveys.export.format.singleQuote'),
                      },
                    ]}
                  />
                  <Select
                    testId="export-format-eol"
                    label={t('surveys.export.format.lineEnding')}
                    value={format.line_ending ?? 'crlf'}
                    onChange={(e) => setFormat({ ...format, line_ending: e.target.value })}
                    options={[
                      { value: 'crlf', label: 'CRLF (Windows)' },
                      { value: 'lf', label: 'LF' },
                    ]}
                  />
                </div>
                <Switch
                  testId="export-format-quote-all"
                  label={t('surveys.export.format.quoteAll')}
                  checked={format.quote_all === true}
                  onChange={(e) => setFormat({ ...format, quote_all: e.target.checked })}
                />
                <Switch
                  testId="export-format-bom"
                  label={t('surveys.export.format.bom')}
                  hint={t('surveys.export.format.bomHint')}
                  checked={format.bom === true}
                  onChange={(e) => setFormat({ ...format, bom: e.target.checked })}
                />
                <Switch
                  testId="export-format-decimal-comma"
                  label={t('surveys.export.format.decimalComma')}
                  checked={format.decimal_comma === true}
                  onChange={(e) => setFormat({ ...format, decimal_comma: e.target.checked })}
                />
              </div>
            )}
            {fmt === 'xlsx' && (
              <div data-testid="export-format-xlsx" className="flex flex-col gap-3">
                <Switch
                  testId="export-format-dictionary"
                  label={t('surveys.export.format.dictionary')}
                  hint={t('surveys.export.format.dictionaryHint')}
                  checked={format.dictionary === true}
                  onChange={(e) => setFormat({ ...format, dictionary: e.target.checked })}
                />
                <Switch
                  testId="export-format-log"
                  label={t('surveys.export.format.log')}
                  hint={t('surveys.export.format.logHint')}
                  checked={format.log === true}
                  onChange={(e) => setFormat({ ...format, log: e.target.checked })}
                />
              </div>
            )}
            {fmt === 'json' && (
              <Switch
                testId="export-format-lines"
                label={t('surveys.export.format.lines')}
                hint={t('surveys.export.format.linesHint')}
                checked={format.lines === true}
                onChange={(e) => setFormat({ ...format, lines: e.target.checked })}
              />
            )}
          </section>

          {/* Recipes */}
          <section data-testid="export-recipes" aria-labelledby="export-recipes-title" className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
            <h3 id="export-recipes-title" data-testid="export-recipes-title" className="text-title-3">
              {t('surveys.export.recipes.title')}
            </h3>
            <RecipePanel
              classId={classId}
              surveyId={s.id}
              readOnly={readOnly}
              config={config}
              current={recipe}
              name={naming}
              onName={setNaming}
              onLoad={load}
              onSaved={setRecipe}
              onDelete={setDeleting}
              onCopy={() => setCopying(true)}
              errText={errText}
            />
          </section>

          {/* Preview and download */}
          <section data-testid="export-preview" aria-labelledby="export-preview-title" className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
            <h3 id="export-preview-title" data-testid="export-preview-title" className="text-title-3">
              {t('surveys.export.preview.title')}
            </h3>
            {preview.isError && <FormError testId="export-preview-error" message={errText(preview.error)} />}
            {preview.isFetching && !preview.isError && (
              <p data-testid="export-preview-busy" role="status" className="text-body-sm text-fg-muted">
                {t('surveys.export.preview.busy')}
              </p>
            )}
            {p && <PreviewView p={p} stale={preview.isError} anonymous={s.anonymous} />}
            {download.isError && <FormError testId="export-download-error" message={errText(download.error)} />}
            <div data-testid="export-download-box">
              <Button testId="export-download" icon="download" loading={download.isPending} disabled={included === 0 || preview.isError || preview.isFetching || !p} onClick={() => download.mutate()}>
                {t('surveys.export.download')}
              </Button>
            </div>
          </section>
        </>
      )}

      {editingColumn && (
        <ColumnDialog
          key={editingColumn.source}
          column={editingColumn}
          available={labelOf.get(editingColumn.source)}
          sources={allSources}
          onSave={(c) => setListed(columns.map((x) => (x.source === c.source ? c : x)))}
          onClose={() => setEditing(null)}
        />
      )}
      {copying && <CopyDialog classId={classId} surveyId={s.id} onClose={() => setCopying(false)} onCopied={load} errText={errText} />}
      <DeleteRecipe classId={classId} surveyId={s.id} recipe={deleting} onClose={() => setDeleting(null)} onDeleted={(id) => recipe?.id === id && setRecipe(null)} errText={errText} />
    </div>
  )
}

// ---- The preview ----

function cellText(v: string | number | boolean | null): string {
  return v === null ? '' : String(v)
}

function PreviewView({ p, stale, anonymous }: { p: ExportPreview; stale: boolean; anonymous: boolean }) {
  const { t } = useI18n()
  return (
    <div data-testid="export-preview-body" className={`flex min-w-0 flex-col gap-3 ${stale ? 'opacity-50' : ''}`}>
      <p data-testid="export-preview-counts" className="text-body-sm text-fg-secondary">
        {t('surveys.export.preview.counts', {
          rows: p.total_rows,
          columns: p.columns.length,
          responses: p.counts.responses,
        })}
      </p>
      {p.counts.withheld > 0 && (
        <InfoBanner testId="export-preview-withheld" tone="info" live="none">
          {t('surveys.export.preview.withheld', {
            count: p.counts.withheld,
            min: p.min_anonymous,
          })}
        </InfoBanner>
      )}
      {anonymous && p.counts.anonymous === 0 && p.counts.responses === 0 && (
        <p data-testid="export-preview-none" className="text-body-sm text-fg-muted">
          {t('surveys.export.preview.none')}
        </p>
      )}
      <div data-testid="export-preview-scroll" className="max-w-full overflow-x-auto rounded-xl border border-border">
        <table data-testid="export-preview-table" className="w-full min-w-max text-body-sm">
          <thead data-testid="export-preview-thead">
            <tr data-testid="export-preview-head-row" className="bg-neutral-subtle text-start">
              {p.columns.map((c, i) => (
                <th key={i} data-testid={`export-preview-head-${i}`} scope="col" dir="auto" className="whitespace-nowrap px-3 py-2 text-start font-semibold">
                  {c.name}
                  <span data-testid={`export-preview-head-${i}-type`} className="ms-1.5 text-caption font-normal text-fg-muted">{c.type}</span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody data-testid="export-preview-tbody">
            {p.rows.map((r, i) => (
              <tr key={i} data-testid={`export-preview-row-${i}`} className="border-t border-border">
                {r.map((v, j) => (
                  <td data-testid={`export-preview-cell-${i}-${j}`} key={j} dir="auto" className={`whitespace-nowrap px-3 py-1.5 ${typeof v === 'number' ? 'tabular-nums' : ''}`}>
                    {cellText(v)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {p.total_rows > p.rows.length && (
        <p data-testid="export-preview-more" className="text-caption text-fg-muted">
          {t('surveys.export.preview.first', {
            count: p.rows.length,
            total: p.total_rows,
          })}
        </p>
      )}
      {p.dictionary && p.dictionary.length > 0 && (
        <details data-testid="export-dictionary" className="rounded-xl border border-border p-3">
          <summary data-testid="export-dictionary-title" className="cursor-pointer text-body-sm font-semibold">
            {t('surveys.export.preview.dictionary')}
          </summary>
          <ul data-testid="export-dictionary-list" className="mt-2 flex flex-col gap-1.5">
            {p.dictionary.map((d, i) => (
              <li key={i} data-testid={`export-dictionary-${i}`} dir="auto" className="text-body-sm">
                <strong data-testid={`export-dictionary-${i}-name`}>{d.name}</strong> <span data-testid={`export-dictionary-${i}-type`} className="text-fg-muted">({d.type})</span> {d.label}
                {d.steps && d.steps.length > 0 && <span data-testid={`export-dictionary-${i}-steps`} className="text-fg-muted"> - {d.steps.join(', ')}</span>}
              </li>
            ))}
          </ul>
        </details>
      )}
      {p.log && p.log.length > 0 && (
        <details data-testid="export-log" className="rounded-xl border border-border p-3">
          <summary data-testid="export-log-title" className="cursor-pointer text-body-sm font-semibold">
            {t('surveys.export.preview.log')}
          </summary>
          <ul data-testid="export-log-list" className="mt-2 flex flex-col gap-1.5">
            {p.log.map((l, i) => (
              <li key={i} data-testid={`export-log-${i}`} dir="auto" className="text-body-sm">
                {l.column}: {l.step} ({l.count})
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  )
}

// ---- A column's dialog ----

function ColumnDialog({
  column,
  available,
  sources,
  onSave,
  onClose,
}: {
  column: ColumnConfig
  available: AvailableColumn | undefined
  sources: SourceOption[]
  onSave: (c: ColumnConfig) => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const [d, setD] = useState<ColumnConfig>(column)
  const [onehot, setOnehot] = useState(false)
  const name = d.name || available?.label || d.source
  return (
    <Dialog
      testId="export-column-dialog"
      open
      onClose={onClose}
      size="2xl"
      icon="settings"
      title={t('surveys.export.columns.dialogTitle', { name })}
      description={available?.label}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="export-column-dialog-cancel" variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button
            testId="export-column-dialog-save"
            onClick={() => {
              onSave(d)
              onClose()
            }}
          >
            {t('common.save')}
          </Button>
        </>
      }
    >
      <div data-testid="export-column-dialog-body" className="flex flex-col gap-5">
        {d.type === 'date' && (
          <div data-testid="export-column-dialog-date" className="grid gap-3.5 sm:grid-cols-2">
            <Input
              testId="export-column-dialog-date-format"
              label={t('surveys.export.columns.dateFormat')}
              hint={t('surveys.export.columns.dateFormatHint')}
              value={d.date_format ?? ''}
              onChange={(e) => setD({ ...d, date_format: e.target.value })}
            />
            <Input
              testId="export-column-dialog-zone"
              label={t('surveys.export.columns.zone')}
              hint={t('surveys.export.columns.zoneHint')}
              value={d.zone ?? ''}
              onChange={(e) => setD({ ...d, zone: e.target.value })}
            />
          </div>
        )}
        <div data-testid="export-column-dialog-missing-box" className="flex flex-col gap-2">
          <h4 data-testid="export-column-dialog-missing-title" className="text-body-sm font-semibold">
            {t('surveys.export.missing.title')}
          </h4>
          <MissingEditor testId="export-column-dialog-missing" value={d.missing ?? {}} sources={sources} onChange={(m) => setD({ ...d, missing: m })} />
        </div>
        <div data-testid="export-column-dialog-pipeline-box" className="flex flex-col gap-2">
          <h4 data-testid="export-column-dialog-pipeline-title" className="text-body-sm font-semibold">
            {t('surveys.export.pipeline.title')}
          </h4>
          <PipelineEditor testId="export-column-dialog-pipeline" ops={d.pipeline ?? []} sources={sources} identity={available?.identity === true} onChange={(o) => setD({ ...d, pipeline: o })} />
        </div>
        <div data-testid="export-column-dialog-onehot-box" className="flex flex-wrap items-center justify-between gap-2">
          <div data-testid="export-column-dialog-onehot-text">
            <h4 data-testid="export-column-dialog-onehot-title" className="text-body-sm font-semibold">
              {t('surveys.export.onehot.section')}
            </h4>
            <p data-testid="export-column-dialog-onehot-state" className="text-caption text-fg-muted">
              {d.onehot ? t('surveys.export.onehot.on') : t('surveys.export.onehot.off')}
            </p>
          </div>
          <Button testId="export-column-dialog-onehot-edit" size="sm" variant="secondary" icon="grip" onClick={() => setOnehot(true)}>
            {d.onehot ? t('surveys.export.onehot.edit') : t('surveys.export.onehot.enable')}
          </Button>
        </div>
      </div>
      {onehot && (
        <OneHotDialog
          testId="export-onehot"
          value={d.onehot}
          name={name}
          onSave={(o) => setD({ ...d, onehot: o })}
          onRemove={() => setD({ ...d, onehot: undefined })}
          onClose={() => setOnehot(false)}
        />
      )}
    </Dialog>
  )
}

// ---- Recipes ----

function RecipePanel({
  classId,
  surveyId,
  readOnly,
  config,
  current,
  name,
  onName,
  onLoad,
  onSaved,
  onDelete,
  onCopy,
  errText,
}: {
  classId: string
  surveyId: string
  readOnly: boolean
  config: ExportConfig
  current: Recipe | null
  name: string
  onName: (n: string) => void
  onLoad: (r: Recipe) => void
  onSaved: (r: Recipe) => void
  onDelete: (r: Recipe) => void
  onCopy: () => void
  errText: (e: unknown) => string
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const list = useQuery(recipesQuery(classId, surveyId))
  const trimmed = name.trim()
  const save = useMutation({
    mutationFn: (replace: boolean) => saveRecipe(qc, classId, surveyId, { name: trimmed, config }, replace ? current?.id : undefined),
    onSuccess: (r, replace) => {
      onSaved(r)
      toast.push({
        kind: 'success',
        message: t(replace ? 'surveys.export.recipes.updated' : 'surveys.export.recipes.saved'),
      })
    },
  })
  const nameOk = trimmed.length >= 1 && trimmed.length <= MAX_RECIPE_NAME
  return (
    <div data-testid="export-recipe-panel" className="flex flex-col gap-3">
      {list.isError && <FormError testId="export-recipes-error" message={errText(list.error)} />}
      {list.data && list.data.length === 0 && (
        <p data-testid="export-recipes-empty" className="text-body-sm text-fg-muted">
          {t('surveys.export.recipes.empty')}
        </p>
      )}
      {list.data && list.data.length > 0 && (
        <ul data-testid="export-recipe-list" className="flex flex-col gap-2">
          {list.data.map((r) => (
            <li key={r.id} data-testid={`export-recipe-${r.id}`} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border p-2.5">
              <span data-testid={`export-recipe-${r.id}-name`} dir="auto" className={`min-w-0 break-words text-body-sm ${current?.id === r.id ? 'font-semibold' : ''}`}>
                {r.name}
              </span>
              <span data-testid={`export-recipe-${r.id}-actions`} className="flex gap-2">
                <Button testId={`export-recipe-${r.id}-load`} size="sm" variant="secondary" onClick={() => onLoad(r)}>
                  {t('surveys.export.recipes.load')}
                </Button>
                {!readOnly && <IconButton testId={`export-recipe-${r.id}-delete`} icon="trash" label={t('surveys.export.recipes.delete', { name: r.name })} size="sm" onClick={() => onDelete(r)} />}
              </span>
            </li>
          ))}
        </ul>
      )}
      {!readOnly && (
        <div data-testid="export-recipe-form" className="flex flex-col gap-2">
          <Input testId="export-recipe-name" label={t('surveys.export.recipes.name')} dir="auto" maxLength={MAX_RECIPE_NAME} value={name} onChange={(e) => onName(e.target.value)} />
          <div data-testid="export-recipe-buttons" className="flex flex-wrap gap-2">
            <Button testId="export-recipe-save" variant="secondary" icon="check" disabled={!nameOk} loading={save.isPending && save.variables === false} onClick={() => save.mutate(false)}>
              {t('surveys.export.recipes.save')}
            </Button>
            {current && (
              <Button testId="export-recipe-update" variant="secondary" icon="refresh" disabled={!nameOk} loading={save.isPending && save.variables === true} onClick={() => save.mutate(true)}>
                {t('surveys.export.recipes.update', { name: current.name })}
              </Button>
            )}
            <Button testId="export-recipe-copy" variant="ghost" icon="copy" onClick={onCopy}>
              {t('surveys.export.recipes.copyFrom')}
            </Button>
          </div>
          {save.isError && <FormError testId="export-recipe-save-error" message={errText(save.error)} />}
        </div>
      )}
    </div>
  )
}

function CopyDialog({ classId, surveyId, onClose, onCopied, errText }: { classId: string; surveyId: string; onClose: () => void; onCopied: (r: Recipe) => void; errText: (e: unknown) => string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const list = useQuery(copyableQuery())
  const [from, setFrom] = useState('')
  const others = (list.data ?? []).filter((r) => r.survey_id !== surveyId)
  const picked = others.find((r) => r.id === from)
  const [name, setName] = useState('')
  const copy = useMutation({
    mutationFn: () =>
      saveRecipe(qc, classId, surveyId, {
        name: name.trim() || picked!.name,
        from,
      }),
    onSuccess: (r) => {
      toast.push({
        kind: 'success',
        message: t('surveys.export.recipes.copied'),
      })
      onCopied(r)
      onClose()
    },
  })
  return (
    <Dialog
      testId="export-copy"
      open
      onClose={onClose}
      busy={copy.isPending}
      size="lg"
      icon="copy"
      title={t('surveys.export.recipes.copyTitle')}
      description={t('surveys.export.recipes.copyHint')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="export-copy-cancel" variant="ghost" disabled={copy.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="export-copy-submit" disabled={!picked} loading={copy.isPending} onClick={() => copy.mutate()}>
            {t('surveys.export.recipes.copy')}
          </Button>
        </>
      }
    >
      <div data-testid="export-copy-body" className="flex flex-col gap-3">
        {list.isPending && <Skeleton testId="export-copy-loading" className="h-16 rounded-xl" />}
        {list.isError && <FormError testId="export-copy-list-error" message={errText(list.error)} />}
        {list.data && others.length === 0 && (
          <p data-testid="export-copy-empty" className="text-body-sm text-fg-muted">
            {t('surveys.export.recipes.copyEmpty')}
          </p>
        )}
        {others.length > 0 && (
          <>
            <Select
              testId="export-copy-pick"
              label={t('surveys.export.recipes.copyPick')}
              placeholder={t('surveys.export.recipes.copyPlaceholder')}
              value={from}
              onChange={(e) => {
                setFrom(e.target.value)
                setName(others.find((r) => r.id === e.target.value)?.name ?? '')
              }}
              options={others.map((r) => ({
                value: r.id,
                label: `${r.name} - ${r.survey_title} (${r.class_title})`,
              }))}
            />
            <Input testId="export-copy-name" label={t('surveys.export.recipes.name')} dir="auto" maxLength={MAX_RECIPE_NAME} value={name} onChange={(e) => setName(e.target.value)} />
          </>
        )}
        {copy.isError && <FormError testId="export-copy-error" message={errText(copy.error)} />}
      </div>
    </Dialog>
  )
}

function DeleteRecipe({
  classId,
  surveyId,
  recipe,
  onClose,
  onDeleted,
  errText,
}: {
  classId: string
  surveyId: string
  recipe: Recipe | null
  onClose: () => void
  onDeleted: (id: string) => void
  errText: (e: unknown) => string
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const del = useMutation({
    mutationFn: (r: Recipe) => deleteRecipe(qc, classId, surveyId, r.id),
    onSuccess: (_, r) => {
      onDeleted(r.id)
      toast.push({
        kind: 'success',
        message: t('surveys.export.recipes.deleted'),
      })
      onClose()
    },
  })
  return (
    <ConfirmModal
      testId="export-recipe-delete-confirm"
      open={recipe !== null}
      title={t('surveys.export.recipes.deleteTitle')}
      body={t('surveys.export.recipes.deleteBody', {
        name: recipe?.name ?? '',
      })}
      confirmLabel={t('common.delete')}
      pending={del.isPending}
      error={del.isError ? errText(del.error) : undefined}
      onConfirm={() => recipe && del.mutate(recipe)}
      onClose={onClose}
    />
  )
}
