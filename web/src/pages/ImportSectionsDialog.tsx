// "Importer" on the course outline and "Importer des chapitres" in a section
// (UX6-T07; docs/specs/courses.md "Import from pasted text"): paste a text,
// "Aperçu" (the server's dry run: the outline with counts, or the first error
// with its line), then "Importer" (appended last, in the text's order). A
// bottom sheet on a phone. Self-contained: the screen only mounts it.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { useCourseAccess } from '../workspace/course-access'
import { createdIds, errorLine, importSections, markFresh, MAX_IMPORT_CHARS, type ImportOutline, type ImportedNode } from '../workspace/import-outline'
import { ImportPromptDialog } from './ImportPromptDialog'

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_structure: 'import.error.structure',
  invalid_title: 'import.error.title',
  invalid_body: 'import.error.body',
  invalid_parent: 'import.error.parent',
  too_long: 'import.error.tooLong',
  too_many: 'import.error.tooMany',
  not_found: 'import.error.gone',
  forbidden: 'import.error.forbidden',
}

const ID = 'import'

export interface ImportSectionsDialogProps {
  courseId: string
  /** null: the course level (sections and chapters); a section's id: chapters of that section. */
  parentId: string | null
  onClose: () => void
  /** After an import: the ids of the new rows (also highlighted briefly). */
  onDone?: (createdIds: string[]) => void
}

export function ImportSectionsDialog({ courseId, parentId, onClose, onDone }: ImportSectionsDialogProps) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const phone = useIsPhone()
  const { canEdit } = useCourseAccess(courseId)
  const me = useQuery(meQuery).data
  const readOnly = !canEdit || Boolean(me?.impersonator_id)
  const level = parentId === null ? 'course' : 'section'
  const [text, setText] = useState('')
  const [preview, setPreview] = useState<ImportOutline | null>(null)
  const [prompt, setPrompt] = useState(false)
  const blank = text.trim() === ''

  const check = useMutation({
    mutationFn: () => importSections(qc, courseId, text, parentId, true),
    onSuccess: setPreview,
  })
  const run = useMutation({
    mutationFn: () => importSections(qc, courseId, text, parentId, false),
    onSuccess: (out) => {
      const ids = createdIds(out)
      markFresh(ids)
      toast.push({ kind: 'success', message: t('import.done', { count: out.counts.sections + out.counts.chapters }) })
      onDone?.(ids)
      onClose()
    },
  })
  const busy = check.isPending || run.isPending
  const error = run.error ?? check.error
  const line = error ? errorLine(error) : null
  const edit = (value: string) => {
    setText(value)
    setPreview(null)
    check.reset()
    run.reset()
  }

  const body = (
    <div data-testid={`${ID}-content`} className="flex flex-col gap-3">
      <p data-testid={`${ID}-hint`} className="text-sm text-fg-muted">
        {t(level === 'course' ? 'import.hintCourse' : 'import.hintSection')}
      </p>
      {readOnly && (
        <p data-testid={`${ID}-readonly`} role="status" className="text-sm text-fg-muted">
          {t('import.readOnly')}
        </p>
      )}
      <Textarea
        testId={`${ID}-text`}
        label={t('import.text')}
        placeholder={t(level === 'course' ? 'import.placeholderCourse' : 'import.placeholderSection')}
        value={text}
        rows={phone ? 8 : 12}
        maxLength={MAX_IMPORT_CHARS}
        dir="auto"
        disabled={readOnly || run.isPending}
        onChange={(e) => edit(e.target.value)}
      />
      <button
        type="button"
        data-testid={`${ID}-prompt-open`}
        onClick={() => setPrompt(true)}
        className="min-h-9 self-start rounded-md text-body-sm font-medium text-link hover:text-link-hover focus-visible:outline-2 focus-visible:outline-ring"
      >
        {t('import.prompt.open')}
      </button>
      {error && (
        <div data-testid={`${ID}-error-box`} className="flex flex-col gap-1">
          <FormError testId={`${ID}-error`} message={t(errorMessageKey(error, ERRORS))} />
          {line !== null && (
            <p data-testid={`${ID}-error-line`} role="alert" className="text-sm font-medium text-danger-fg">
              {t('import.errorLine', { line })}
            </p>
          )}
        </div>
      )}
      {preview && !error && (
        <div data-testid={`${ID}-preview`} className="flex flex-col gap-2">
          <p data-testid={`${ID}-counts`} role="status" className="text-sm font-medium">
            {t(level === 'course' ? 'import.countsCourse' : 'import.countsSection', { sections: preview.counts.sections, chapters: preview.counts.chapters, items: preview.counts.items })}
          </p>
          <ol data-testid={`${ID}-outline`} className="flex max-h-60 flex-col gap-1 overflow-auto rounded-lg border border-border p-2 text-body-sm">
            {preview.sections.map((s, i) => (
              <li key={i} data-testid={`${ID}-node-${i}`}>
                <Node node={s} id={`${ID}-node-${i}`} />
                {(s.chapters?.length ?? 0) > 0 && (
                  <ol data-testid={`${ID}-node-${i}-chapters`} className="ms-4 flex flex-col gap-0.5">
                    {s.chapters!.map((c, j) => (
                      <li key={j} data-testid={`${ID}-node-${i}-chapter-${j}`}>
                        <Node node={c} id={`${ID}-node-${i}-chapter-${j}`} />
                      </li>
                    ))}
                  </ol>
                )}
              </li>
            ))}
          </ol>
        </div>
      )}
    </div>
  )
  const actions = (
    <>
      <Button testId={`${ID}-cancel`} variant="ghost" disabled={run.isPending} onClick={onClose}>
        {t('common.cancel')}
      </Button>
      <Button testId={`${ID}-preview-button`} variant="secondary" disabled={readOnly || blank || run.isPending} loading={check.isPending} onClick={() => check.mutate()}>
        {t('import.preview')}
      </Button>
      <Button testId={`${ID}-submit`} disabled={readOnly || blank || check.isPending} loading={run.isPending} onClick={() => run.mutate()}>
        {t('import.submit')}
      </Button>
    </>
  )
  const title = t(level === 'course' ? 'import.titleCourse' : 'import.titleSection')
  return (
    <>
      {phone ? (
        <BottomSheet testId={ID} open onClose={onClose} busy={busy} title={title} closeLabel={t('common.close')} footer={<div data-testid={`${ID}-actions`} className="flex flex-col gap-2">{actions}</div>}>
          {body}
        </BottomSheet>
      ) : (
        <Modal testId={ID} open onClose={onClose} busy={busy} size="lg" title={title} closeLabel={t('common.close')} footer={actions}>
          {body}
        </Modal>
      )}
      <ImportPromptDialog level={level} open={prompt} onClose={() => setPrompt(false)} />
    </>
  )
}

function Node({ node, id }: { node: ImportedNode; id: string }) {
  const { t } = useI18n()
  return (
    <span data-testid={`${id}-row`} className="flex items-baseline gap-2">
      <span data-testid={`${id}-title`} dir="auto" className="min-w-0 truncate font-medium">
        {node.title}
      </span>
      {node.has_body && (
        <span data-testid={`${id}-page`} className="shrink-0 text-caption text-fg-muted">
          {t('import.hasPage')}
        </span>
      )}
    </span>
  )
}
