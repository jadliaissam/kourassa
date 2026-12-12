// The builder's JSON import: a prompt to copy into an AI, then the JSON it
// writes (pasted or picked as a file) joins the draft. Nothing is saved until
// the builder's own save.
import { useMemo, useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import type { SurveyScope } from '../workspace/surveys-api'
import { allQuestions, type DForm } from './survey-form'
import { aiPrompt, importForm, type ImportMode } from './survey-import'
import { useSurveyT } from './survey-scope'

interface Props {
  scope: SurveyScope
  draft: DForm
  onClose: () => void
  onImport: (form: DForm) => void
}

const MAX_FILE = 1024 * 1024

export function SurveyImport({ scope, draft, onClose, onImport }: Props) {
  const t = useSurveyT(scope)
  const { locale } = useI18n()
  const toast = useToast()
  const [topic, setTopic] = useState('')
  const [count, setCount] = useState('10')
  const [language, setLanguage] = useState<'fr' | 'ar'>(locale === 'ar' ? 'ar' : 'fr')
  const [json, setJson] = useState('')
  const [mode, setMode] = useState<ImportMode>('append')
  const [fileError, setFileError] = useState(false)
  const hasQuestions = allQuestions(draft).length > 0
  const n = Math.min(Math.max(Math.round(Number(count)) || 10, 1), 200)
  const prompt = aiPrompt({ topic, language, count: n })
  const result = useMemo(() => (json.trim() === '' ? null : importForm(json, draft, hasQuestions ? mode : 'replace')), [json, draft, mode, hasQuestions])
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(prompt)
      toast.push({ kind: 'success', message: t('surveys.import.copied') })
    } catch {
      toast.push({ kind: 'error', message: t('surveys.import.copyFailed') })
    }
  }
  const pick = async (file: File | null) => {
    setFileError(false)
    if (!file) return
    if (file.size > MAX_FILE) {
      setFileError(true)
      return
    }
    setJson(await file.text())
  }
  const confirm = () => {
    if (!result?.ok) return
    onImport(result.form)
    toast.push({ kind: 'success', message: t('surveys.import.done', { count: result.questions }) })
    onClose()
  }
  return (
    <Dialog
      testId="survey-import"
      open
      onClose={onClose}
      title={t('surveys.import.title')}
      description={t('surveys.import.description')}
      icon="import"
      size="xl"
      closeLabel={t('common.close')}
      footerNote={result?.ok ? t('surveys.import.ready', { pages: result.pages, questions: result.questions }) : undefined}
      footer={
        <>
          <Button testId="survey-import-cancel" variant="secondary" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="survey-import-confirm" icon="import" disabled={!result?.ok} onClick={confirm}>
            {t('surveys.import.confirm')}
          </Button>
        </>
      }
    >
      <div data-testid="survey-import-content" className="flex flex-col gap-5">
        <section data-testid="survey-import-ai" aria-labelledby="survey-import-ai-title" className="flex flex-col gap-3">
          <h4 data-testid="survey-import-ai-title" id="survey-import-ai-title" className="text-heading">
            {t('surveys.import.aiTitle')}
          </h4>
          <p data-testid="survey-import-ai-text" className="text-body-sm text-fg-muted">
            {t('surveys.import.aiText')}
          </p>
          <div data-testid="survey-import-ai-fields" className="grid gap-3 sm:grid-cols-[1fr_8rem]">
            <Input testId="survey-import-topic" label={t('surveys.import.topic')} placeholder={t('surveys.import.topicPlaceholder')} value={topic} maxLength={500} onChange={(e) => setTopic(e.target.value)} />
            <Input testId="survey-import-count" label={t('surveys.import.count')} type="number" min={1} max={200} value={count} onChange={(e) => setCount(e.target.value)} />
          </div>
          <SegmentedControl
            testId="survey-import-language"
            label={t('surveys.import.language')}
            size="sm"
            value={language}
            onChange={(v) => setLanguage(v === 'ar' ? 'ar' : 'fr')}
            options={[
              { value: 'fr', label: 'Français', lang: 'fr' },
              { value: 'ar', label: 'العربية', lang: 'ar' },
            ]}
          />
          <Textarea testId="survey-import-prompt" label={t('surveys.import.prompt')} value={prompt} readOnly rows={8} dir="ltr" className="font-mono text-xs" />
          <div data-testid="survey-import-copy-row">
            <Button testId="survey-import-copy" variant="secondary" icon="copy" onClick={() => void copy()}>
              {t('surveys.import.copy')}
            </Button>
          </div>
        </section>
        <section data-testid="survey-import-json-section" aria-labelledby="survey-import-json-title" className="flex flex-col gap-3">
          <h4 data-testid="survey-import-json-title" id="survey-import-json-title" className="text-heading">
            {t('surveys.import.jsonTitle')}
          </h4>
          <label data-testid="survey-import-file-field" className="flex flex-col gap-1.5 text-sm font-medium">
            {t('surveys.import.file')}
            <input
              data-testid="survey-import-file"
              type="file"
              accept=".json,application/json"
              className="h-10 w-full rounded-lg border border-border-strong bg-surface px-1.5 py-1 text-sm font-normal shadow-xs file:me-3 file:h-full file:rounded-md file:border-0 file:bg-surface-muted file:px-3"
              onChange={(e) => void pick(e.target.files?.[0] ?? null)}
            />
          </label>
          {fileError && (
            <InfoBanner testId="survey-import-file-error" tone="danger">
              {t('surveys.import.fileTooBig')}
            </InfoBanner>
          )}
          <Textarea testId="survey-import-json" label={t('surveys.import.json')} placeholder='{"pages": [{"questions": [...]}]}' value={json} rows={8} dir="ltr" spellCheck={false} className="font-mono text-xs" onChange={(e) => setJson(e.target.value)} />
          {hasQuestions && (
            <SegmentedControl
              testId="survey-import-mode"
              label={t('surveys.import.mode')}
              size="sm"
              value={mode}
              onChange={(v) => setMode(v === 'replace' ? 'replace' : 'append')}
              options={[
                { value: 'append', label: t('surveys.import.append') },
                { value: 'replace', label: t('surveys.import.replace') },
              ]}
            />
          )}
          {result && !result.ok && (
            <InfoBanner testId="survey-import-error" tone="danger">
              {t(`surveys.import.error.${result.error.code}`, { path: result.error.path || '—', detail: result.error.detail ?? '' })}
            </InfoBanner>
          )}
        </section>
      </div>
    </Dialog>
  )
}
