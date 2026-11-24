// "Aperçu étudiant" of the quiz builder (UX8-T03): a question of the quiz as a
// student sees it (the question editor's preview), one at a time with
// previous and next, from the stored question. A draw has no single question to
// show: the dialog says so and moves on.
import { useQuery } from '@tanstack/react-query'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { useIsPhone } from '../ui/useIsPhone'
import { questionQuery, type QuestionKind } from '../workspace/questions-api'
import { QuestionPreview } from './QuestionPreview'

export interface PreviewEntry {
  /** The question's id; null for a draw. */
  question_id: string | null
  kind: QuestionKind | null
  points: string
}

export function QuizPreviewDialog({ testId = 'quiz-preview', courseId, entries, index, onIndex, onClose }: { testId?: string; courseId: string; entries: PreviewEntry[]; index: number | null; onIndex: (i: number) => void; onClose: () => void }) {
  const { t } = useI18n()
  const phone = useIsPhone()
  const entry = index === null ? undefined : entries[index]
  const id = entry?.question_id ?? ''
  const q = useQuery({ ...questionQuery(courseId, id), enabled: index !== null && id !== '' })
  const total = entries.length
  return (
    <Modal
      testId={testId}
      open={index !== null}
      onClose={onClose}
      title={t('qbuild.preview')}
      closeLabel={t('common.close')}
      description={index !== null && total > 0 ? t('qbuild.previewCount', { n: index + 1, total }) : undefined}
      icon="eye"
      footer={
        total > 1 && index !== null ? (
          <>
            <Button testId={`${testId}-prev`} variant="secondary" disabled={index === 0} onClick={() => onIndex(index - 1)}>
              {t('qbuild.previewPrev')}
            </Button>
            <Button testId={`${testId}-next`} variant="secondary" disabled={index >= total - 1} onClick={() => onIndex(index + 1)}>
              {t('qbuild.previewNext')}
            </Button>
          </>
        ) : undefined
      }
    >
      {!entry ? (
        <p data-testid={`${testId}-empty`} className="text-body-sm text-fg-muted">
          {t('qbuild.previewEmpty')}
        </p>
      ) : id === '' ? (
        <p data-testid={`${testId}-pool`} className="text-body-sm text-fg-muted">
          {t('qbuild.previewPool')}
        </p>
      ) : q.isPending ? (
        <SkeletonText testId={`${testId}-loading`} lines={4} />
      ) : q.isError ? (
        <FormError testId={`${testId}-error`} message={t(errorMessageKey(q.error))} />
      ) : (
        <div data-testid={`${testId}-stage`} className="rounded-2xl bg-neutral-subtle p-4">
          <QuestionPreview
            device={phone ? 'phone' : 'desktop'}
            question={{
              kind: q.data.kind,
              prompt: q.data.prompt_md,
              choices: q.data.choices.map((c) => c.text),
              points: entry.points,
              maxWords: String(q.data.max_words),
              language: q.data.language,
            }}
          />
        </div>
      )}
    </Modal>
  )
}
