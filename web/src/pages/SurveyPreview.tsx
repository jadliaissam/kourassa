// "Preview as a student" (SV-T03): the form as it stands in the builder
// (saved or not), page by page, with its rules at work. Nothing is sent or
// saved. The real student form is SV-T04; this one mirrors its structure so
// the professor can check the wording, the order and the logic, on a wide
// screen or at a phone's width.
import { useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { cn } from '../ui/cn'
import { InfoBanner } from '../ui/InfoBanner'
import { ProgressBar } from '../ui/ProgressBar'
import { SegmentedControl } from '../ui/SegmentedControl'
import type { QuestionType } from '../workspace/surveys-api'
import { QuestionField } from './SurveyFields'
import { defaults } from './survey-answers'
import { allQuestions, shown, type DForm } from './survey-form'

type Answers = Record<string, unknown>
type Device = 'desktop' | 'mobile'

interface Props {
  form: DForm
  title: string
  anonymous: boolean
  publicAccess: boolean
  onClose: () => void
}

export function SurveyPreview({ form, title, anonymous, publicAccess, onClose }: Props) {
  const { t } = useI18n()
  const [answers, setAnswers] = useState<Answers>(() => defaults(form))
  const [page, setPage] = useState(0)
  const [device, setDevice] = useState<Device>('desktop')
  const types: Record<string, QuestionType> = Object.fromEntries(allQuestions(form).map((q) => [q.key, q.type]))
  // The pages a student would see: a page hidden by its rule is skipped.
  const visible = form.pages.map((p, i) => ({ p, i })).filter(({ p }) => shown(p.logic, answers, types))
  const at = Math.min(page, Math.max(visible.length - 1, 0))
  const current = visible[at]
  const set = (key: string, value: unknown) => setAnswers((a) => ({ ...a, [key]: value }))
  return (
    <Dialog
      testId="survey-preview"
      open
      onClose={onClose}
      size="2xl"
      icon="eye"
      title={t('surveys.preview.title')}
      description={t('surveys.preview.hint')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="survey-preview-prev" variant="ghost" disabled={at === 0} onClick={() => setPage(at - 1)}>
            {t('surveys.preview.prev')}
          </Button>
          <span data-testid="survey-preview-step" className="text-body-sm text-fg-muted tabular-nums">
            {t('surveys.preview.step', { page: at + 1, total: Math.max(visible.length, 1) })}
          </span>
          {at < visible.length - 1 ? (
            <Button testId="survey-preview-next" onClick={() => setPage(at + 1)}>
              {t('surveys.preview.next')}
            </Button>
          ) : (
            <Button testId="survey-preview-done" onClick={onClose}>
              {t('surveys.preview.done')}
            </Button>
          )}
        </>
      }
    >
      <div data-testid="survey-preview-tools" className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <SegmentedControl
          testId="survey-preview-device"
          label={t('surveys.preview.device')}
          size="sm"
          value={device}
          onChange={(v) => setDevice(v as Device)}
          options={[
            { value: 'desktop', label: t('surveys.preview.desktop') },
            { value: 'mobile', label: t('surveys.preview.mobile') },
          ]}
        />
        <ProgressBar
          testId="survey-preview-progress"
          className="min-w-32 flex-1 basis-40"
          value={visible.length > 0 ? Math.round(((at + 1) / visible.length) * 100) : 0}
          label={t('surveys.preview.progress')}
        />
      </div>
      <div
        data-testid="survey-preview-content"
        data-device={device}
        className={cn('mx-auto flex w-full flex-col gap-4', device === 'mobile' && 'max-w-sm rounded-3xl border border-border p-4')}
      >
        <h3 data-testid="survey-preview-survey" dir="auto" className="break-words text-title-2">
          {title}
        </h3>
        {(anonymous || publicAccess) && (
          <InfoBanner testId="survey-preview-anonymous" tone="info" live="none">
            {publicAccess ? t('surveys.preview.anonymousPublic') : t('surveys.preview.anonymous')}
          </InfoBanner>
        )}
        {!current ? (
          <p data-testid="survey-preview-empty" className="text-body-sm text-fg-muted">
            {t('surveys.preview.empty')}
          </p>
        ) : (
          <section data-testid={`survey-preview-page-${current.i}`} className="flex flex-col gap-4">
            {current.p.title && (
              <h4 data-testid="survey-preview-page-title" dir="auto" className="break-words text-body font-semibold">
                {current.p.title}
              </h4>
            )}
            {current.p.description && (
              <p data-testid="survey-preview-page-description" dir="auto" className="whitespace-pre-line break-words text-body-sm text-fg-secondary">
                {current.p.description}
              </p>
            )}
            {current.p.questions
              .filter((q) => shown(q.logic, answers, types))
              .map((q) => (
                <QuestionField key={q.uid} q={q} id={`survey-preview-q-${q.key || q.uid}`} value={answers[q.key]} onChange={(v) => set(q.key, v)} />
              ))}
          </section>
        )}
      </div>
    </Dialog>
  )
}
