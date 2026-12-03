// One prompt layer's field (M9-T09): a textarea with its counter (4,000
// characters), a save button and the "no student data" line. Used for the
// professor's prompt (Mon compte), the class prompt (class settings) and the
// section prompt (course content). Nothing renders while the text loads or
// when AI is off on the server (the route answers 503 ai_unavailable).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { PROMPT_ERRORS, PROMPT_MAX, professorPrompt, promptQuery, savePrompt, type PromptSource } from '../workspace/ai-prompts-api'
import { aiKeysQuery, isAiOff } from './ai-api'

export function AiPromptField({ testId, source, label, hint, readOnly = false }: { testId: string; source: PromptSource; label: MessageKey; hint: MessageKey; readOnly?: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const stored = useQuery(promptQuery(source))
  // The text being typed; null while it follows the server's.
  const [draft, setDraft] = useState<string | null>(null)
  const save = useMutation({
    mutationFn: (text: string) => savePrompt(qc, source, text),
    onSuccess: () => setDraft(null),
  })
  if (stored.isError && isAiOff(stored.error)) return null
  if (stored.isPending) return <SkeletonText testId={`${testId}-loading`} lines={3} />
  if (stored.isError) return <FormError testId={`${testId}-load-error`} message={t(errorMessageKey(stored.error, PROMPT_ERRORS))} />
  const value = draft ?? stored.data
  const dirty = draft !== null && draft !== stored.data
  return (
    <form
      data-testid={`${testId}-form`}
      className="flex flex-col gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (dirty && !readOnly && !save.isPending) save.mutate(value)
      }}
    >
      <Textarea
        testId={testId}
        label={t(label)}
        hint={t(hint)}
        counter
        maxLength={PROMPT_MAX}
        dir="auto"
        rows={5}
        disabled={readOnly}
        value={value}
        onChange={(e) => {
          save.reset()
          setDraft(e.target.value)
        }}
      />
      <p data-testid={`${testId}-privacy`} className="text-caption text-fg-muted">
        {t('aiPrompt.noStudentData')}
      </p>
      {save.isError && <FormError testId={`${testId}-error`} message={t(errorMessageKey(save.error, PROMPT_ERRORS))} />}
      <div data-testid={`${testId}-actions`} className="flex flex-wrap items-center gap-3">
        <Button testId={`${testId}-save`} type="submit" size="sm" loading={save.isPending} disabled={!dirty || readOnly}>
          {t('aiPrompt.save')}
        </Button>
        {save.isSuccess && !dirty && (
          <span data-testid={`${testId}-saved`} role="status" className="text-caption text-fg-muted">
            {t('aiPrompt.saved')}
          </span>
        )}
      </div>
    </form>
  )
}

/** The professor's prompt on "Mon compte": a card, hidden until the keys answer and when AI is off. */
export function ProfessorPromptCard({ testId }: { testId: string }) {
  const { t } = useI18n()
  const keys = useQuery(aiKeysQuery({ kind: 'own' }))
  if (!keys.isSuccess) return null
  return (
    <section data-testid={testId} aria-labelledby={`${testId}-title`} className="flex flex-col gap-4 scroll-mt-4 rounded-2xl border border-border bg-surface px-4 py-3.5 md:rounded-3xl md:px-6 md:py-5.5">
      <div data-testid={`${testId}-heading`}>
        <h2 id={`${testId}-title`} data-testid={`${testId}-title`} className="text-heading md:text-title-3">
          {t('aiPrompt.professor.title')}
        </h2>
      </div>
      <AiPromptField testId={`${testId}-prompt`} source={professorPrompt} label="aiPrompt.professor.label" hint="aiPrompt.professor.hint" />
    </section>
  )
}
