// The student's copy on the grading screen (UX9-T05): the version switch, the
// file tabs, the inline PDF viewer with its annotation layer (the page itself
// is the lazy chunk PdfPane) and the annotations' list for the aside. The
// view of each student (version, file, page, zoom, the annotation being
// written) is the grader's state, kept while moving between students, so the
// work panel and the aside read one view. Spec: docs/specs/assignments.md
// (PDF annotations, UX9-T04s).
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { formatBytes } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Select } from '../ui/Select'
import { Textarea } from '../ui/Textarea'
import { ANNOTATION_ERRORS, ANNOTATION_MAX, createAnnotation, deleteAnnotation, updateAnnotation, type Annotation, type GradingRow } from './assignments-api'
import { isPdf, useReview, ZOOMS, type Review, type ReviewCtx } from './review-state'

// pdf.js is a lazy chunk (`npm run budget`): never imported statically.
const PdfPane = lazy(() => import('./PdfPane'))

const excerpt = (s: string) => (s.length > 60 ? `${s.slice(0, 60)}…` : s)

/** The version switch, when the student handed in more than once; a line says which one is shown. */
export function VersionSwitch({ review, ctx }: { review: Review; ctx: ReviewCtx }) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (review.versions.length < 2) return null
  return (
    <div data-testid="grader-version-box" className="flex flex-wrap items-center gap-2">
      <Select
        testId="grader-version"
        variant="chip"
        label={t('grader.version.label')}
        value={String(review.rev)}
        options={[...review.versions].reverse().map((v) => ({ value: String(v.rev), label: t('grader.version.option', { rev: v.rev, date: fmt.dateTime(v.created_at, 'short') }) }))}
        onChange={(e) => ctx.patch({ rev: Number(e.target.value), fileId: null, page: 1, selected: null, draft: null })}
      />
      {review.rev !== review.latest && (
        <span data-testid="grader-version-note" role="note" className="text-sm text-warning-fg">
          {t('grader.version.note', { rev: review.rev, latest: review.latest })}
        </span>
      )}
    </div>
  )
}

/** The file tabs and, for a PDF, the page with its annotation layer. */
export function ReviewViewer({ review, ctx }: { review: Review; ctx: ReviewCtx }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { view, patch } = ctx
  const { files, file, pdf, numPages, shown, sub } = review
  if (!sub || files.length === 0 || !file) return null
  const showTabs = files.some(isPdf)
  const pick = (id: string) => patch({ fileId: id, page: 1, selected: null, draft: null })
  const page = Math.min(Math.max(view.page, 1), numPages ?? 1)
  const goPage = (n: number) => patch({ page: Math.min(Math.max(n, 1), numPages ?? 1), selected: null, draft: null })
  const zoomAt = Math.max(0, ZOOMS.indexOf(view.zoom))
  const canWrite = !ctx.readOnly
  const open = view.selected ? shown.find((a) => a.id === view.selected) : undefined
  const markers = shown
    .map((a, i) => ({ a, n: i + 1 }))
    .filter(({ a }) => a.page === page)
    .map(({ a, n }) => ({ id: a.id, n, x: a.x, y: a.y, w: a.w, h: a.h, label: t('grader.annotation.marker', { n, text: excerpt(a.body) }) }))
  return (
    <div data-testid="grader-viewer" className="flex flex-col gap-2">
      {showTabs && (
        <div data-testid="grader-file-tabs" role="group" aria-label={t('grader.fileTabs')} className="flex flex-wrap gap-2">
          {files.map((f) => (
            <Button key={f.id} testId={`grader-tab-${f.id}`} size="sm" variant={f.id === file.id ? 'primary' : 'secondary'} aria-pressed={f.id === file.id} onClick={() => pick(f.id)}>
              <span data-testid={`grader-tab-${f.id}-name`} dir="auto">{f.name}</span>
            </Button>
          ))}
        </div>
      )}
      {pdf && (
        <div data-testid="grader-pdf" className="overflow-hidden rounded-xl border border-border bg-surface">
          <div data-testid="grader-pdf-bar" className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2">
            <Button testId="grader-pdf-prev" size="sm" variant="secondary" disabled={page <= 1} onClick={() => goPage(page - 1)}>
              {t('grader.pdf.prev')}
            </Button>
            <span data-testid="grader-pdf-page" className="text-sm tabular-nums text-fg-muted" aria-live="polite">
              {numPages ? t('grader.pdf.page', { n: page, total: numPages }) : '—'}
            </span>
            <Button testId="grader-pdf-next" size="sm" variant="secondary" disabled={!numPages || page >= numPages} onClick={() => goPage(page + 1)}>
              {t('grader.pdf.next')}
            </Button>
            <span data-testid="grader-pdf-spacer" className="flex-1" />
            <Button testId="grader-pdf-zoom-out" size="sm" variant="ghost" disabled={zoomAt <= 0} aria-label={t('grader.pdf.zoomOut')} onClick={() => patch({ zoom: ZOOMS[zoomAt - 1] ?? 1 })}>
              −
            </Button>
            <span data-testid="grader-pdf-zoom" className="min-w-12 text-center text-sm tabular-nums text-fg-muted">
              {fmt.number(Math.round(view.zoom * 100))} %
            </span>
            <Button testId="grader-pdf-zoom-in" size="sm" variant="ghost" disabled={zoomAt >= ZOOMS.length - 1} aria-label={t('grader.pdf.zoomIn')} onClick={() => patch({ zoom: ZOOMS[zoomAt + 1] ?? 1 })}>
              +
            </Button>
            {canWrite && (
              <Button testId="grader-annotation-add" size="sm" variant="secondary" disabled={!numPages} onClick={() => patch({ draft: { page, x: 0.05, y: 0.05, w: 0, h: 0 }, selected: null })}>
                {t('grader.annotation.add')}
              </Button>
            )}
            <a data-testid="grader-pdf-download" href={pdf.url} target="_blank" rel="noreferrer" className="text-sm font-medium text-accent hover:underline">
              {t('grader.pdf.download')} <span data-testid="grader-pdf-size" className="text-xs font-normal text-fg-muted">({formatBytes(fmt, pdf.size)})</span>
            </a>
          </div>
          {(view.draft || open) && canWrite && (
            <AnnotationEditor
              key={open ? open.id : 'new'}
              review={review}
              ctx={ctx}
              page={open ? open.page : (view.draft?.page ?? page)}
              existing={open}
            />
          )}
          {view.failed[pdf.id] ? (
            <p data-testid="grader-pdf-failed" role="alert" className="p-4 text-sm text-danger-fg">
              {t('grader.pdf.failed')}
            </p>
          ) : (
            <Suspense fallback={<p data-testid="grader-pdf-loading" role="status" className="p-6 text-center text-sm text-fg-muted">{t('grader.pdf.loading')}</p>}>
              <PdfPane
                testId="grader-pane"
                // Another file, another version: another document.
                key={`${review.rev}/${pdf.id}`}
                url={pdf.url}
                page={page}
                zoom={view.zoom}
                markers={markers}
                draft={view.draft && view.draft.page === page ? view.draft : null}
                selected={view.selected}
                canAnnotate={canWrite}
                onPages={(n) => patch((v) => ({ pages: { ...v.pages, [pdf.id]: n } }))}
                onAnchor={(a) => patch({ draft: { ...a, page }, selected: null })}
                onMarker={(id) => patch((v) => ({ selected: v.selected === id ? null : id, draft: null }))}
                onFailed={() => patch((v) => ({ failed: { ...v.failed, [pdf.id]: true } }))}
                loadingLabel={t('grader.pdf.loading')}
                pageLabel={t('grader.pdf.canvas', { n: page, name: pdf.name })}
              />
            </Suspense>
          )}
        </div>
      )}
    </div>
  )
}

/** The text of one annotation: new (at the anchor in the view) or open. */
function AnnotationEditor({ review, ctx, page, existing }: { review: Review; ctx: ReviewCtx; page: number; existing: Annotation | undefined }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const { classId, assignmentId, view, patch } = ctx
  const [text, setText] = useState(existing?.body ?? '')
  const field = useRef<HTMLTextAreaElement>(null)
  useEffect(() => field.current?.focus(), [])
  const sid = review.sub?.id ?? ''
  const done = () => patch({ draft: null, selected: null })
  const save = useMutation({
    mutationFn: (body: string) => {
      if (existing) return updateAnnotation(qc, classId, assignmentId, sid, existing.id, { page: existing.page, x: existing.x, y: existing.y, w: existing.w, h: existing.h, body })
      const d = view.draft
      if (!d || !review.pdf) return Promise.reject(new Error('no anchor'))
      return createAnnotation(qc, classId, assignmentId, sid, { rev: review.rev, file_id: review.pdf.id, page: d.page, x: d.x, y: d.y, w: d.w, h: d.h, body })
    },
    onSuccess: done,
  })
  const remove = useMutation({ mutationFn: () => deleteAnnotation(qc, classId, assignmentId, sid, existing?.id ?? ''), onSuccess: done })
  const error = save.error ?? remove.error
  const body = text.trim()
  const busy = save.isPending || remove.isPending
  return (
    <form
      data-testid="grader-annotation-editor"
      aria-label={existing ? t('grader.annotation.editTitle') : t('grader.annotation.newTitle', { page })}
      onSubmit={(e) => {
        e.preventDefault()
        if (body !== '' && !busy) save.mutate(body)
      }}
      className="flex flex-col gap-2 border-b border-border bg-surface-muted p-3"
    >
      <p data-testid="grader-annotation-editor-title" className="text-sm font-semibold">
        {existing ? t('grader.annotation.editTitle') : t('grader.annotation.newTitle', { page })}
      </p>
      <Textarea
        ref={field}
        testId="grader-annotation-text"
        label={t('grader.annotation.text')}
        dir="auto"
        rows={3}
        maxLength={ANNOTATION_MAX}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Escape') {
            e.stopPropagation()
            done()
          }
        }}
      />
      {error !== null && (
        <p data-testid="grader-annotation-error" role="alert" className="text-sm text-danger-fg">
          {t(errorMessageKey(error, ANNOTATION_ERRORS))}
        </p>
      )}
      <div data-testid="grader-annotation-actions" className="flex flex-wrap gap-2">
        <Button testId="grader-annotation-save" type="submit" size="sm" loading={save.isPending} disabled={body === '' || busy}>
          {t('grader.annotation.save')}
        </Button>
        <Button testId="grader-annotation-cancel" type="button" size="sm" variant="ghost" onClick={done}>
          {t('grader.annotation.cancel')}
        </Button>
        {existing && (
          <Button testId="grader-annotation-delete" type="button" size="sm" variant="danger" loading={remove.isPending} disabled={busy} onClick={() => remove.mutate()}>
            {t('grader.annotation.delete')}
          </Button>
        )}
      </div>
    </form>
  )
}

/** The annotations of the PDF open, in the grading aside: each one opens on its page. */
export function AnnotationsAside({ row, ctx }: { row: GradingRow; ctx: ReviewCtx }) {
  const review = useReview(row, ctx)
  return <AnnotationList review={review} ctx={ctx} />
}

function AnnotationList({ review, ctx }: { review: Review; ctx: ReviewCtx }) {
  const { t } = useI18n()
  const { shown, pdf, numPages } = review
  if (!pdf || !numPages) return null
  return (
    <section data-testid="grader-annotations" aria-labelledby="grader-annotations-title" className="flex flex-col gap-2 rounded-2xl border border-border bg-surface p-4 shadow-sm">
      <h2 id="grader-annotations-title" data-testid="grader-annotations-title" className="font-semibold">
        {t('grader.annotation.title')} <span data-testid="grader-annotations-count" className="text-sm font-normal tabular-nums text-fg-muted">({shown.length})</span>
      </h2>
      {shown.length === 0 ? (
        <p data-testid="grader-annotations-empty" className="text-sm text-fg-muted">
          {ctx.readOnly ? t('grader.annotation.none') : t('grader.annotation.hint')}
        </p>
      ) : (
        <ol data-testid="grader-annotations-list" className="flex flex-col gap-1">
          {shown.map((a, i) => (
            <li key={a.id} data-testid={`grader-annotation-${a.id}`}>
              <button
                type="button"
                data-testid={`grader-annotation-${a.id}-open`}
                aria-pressed={ctx.view.selected === a.id}
                onClick={() => ctx.patch({ page: a.page, selected: a.id, draft: null })}
                className={cn('flex w-full flex-col gap-0.5 rounded-lg px-2 py-1.5 text-start text-sm hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-ring', ctx.view.selected === a.id && 'bg-brand-subtle')}
              >
                <span data-testid={`grader-annotation-${a.id}-where`} className="text-xs tabular-nums text-fg-muted">
                  {i + 1} · {t('grader.annotation.page', { page: a.page })}
                </span>
                <span data-testid={`grader-annotation-${a.id}-body`} dir="auto" className="line-clamp-3 whitespace-pre-wrap break-words">
                  {a.body}
                </span>
              </button>
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}
