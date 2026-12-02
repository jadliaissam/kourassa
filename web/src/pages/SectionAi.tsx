// The AI part of a section or chapter (M9-T09; docs/specs/ai.md "Prompts
// (M9-T09s)"): the section's prompt and "Générer le contenu". The course's
// owner only (a collaborator sees nothing: the routes answer 404). The class
// is required (it frames the request: its prompt and its language) and so is
// the provider, as in the bank's generation dialog. The answer is a Markdown
// draft shown here, live through `ai.request_done`; the professor copies it
// into a page and saves through the page's own save. Nothing is saved by the
// AI. Hidden when AI is off, while the keys load and under impersonation.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { aiKeysQuery, PROVIDER_NAME, PROVIDERS, type Provider } from '../app/ai-api'
import { AiPromptField } from '../app/AiPromptField'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { GENERATE_ERRORS, GENERATION_FAILURES } from '../workspace/ai-drafts-api'
import { generateSection, sectionDraftsQuery, sectionPrompt } from '../workspace/ai-prompts-api'
import { classesQuery } from '../workspace/classes-api'
import { useCourseAccess } from '../workspace/course-access'

export function SectionAi({ courseId, sectionId }: { courseId: string; sectionId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const { owner } = useCourseAccess(courseId)
  const me = useQuery(meQuery).data
  const impersonating = Boolean(me?.impersonator_id)
  const keys = useQuery({ ...aiKeysQuery({ kind: 'own' }), enabled: owner && !impersonating })
  const drafts = useQuery({ ...sectionDraftsQuery(courseId, sectionId), enabled: keys.isSuccess })
  const classes = useInfiniteQuery({ ...classesQuery, enabled: keys.isSuccess })
  const [provider, setProvider] = useState<Provider | null>(null)
  const [classId, setClassId] = useState('')
  const [tried, setTried] = useState(false)
  // Every page of the classes (a professor's classes are few).
  useEffect(() => {
    if (classes.hasNextPage && !classes.isFetchingNextPage && !classes.isError) void classes.fetchNextPage()
  }, [classes])
  const start = useMutation({
    mutationFn: (input: { provider: Provider; class_id: string }) => generateSection(qc, courseId, sectionId, input),
  })
  if (!owner || impersonating || !keys.isSuccess) return null
  const ownProviders = keys.data.map((k) => k.provider)
  const chosen = provider ?? ownProviders[0] ?? 'openai'
  const courseClasses = (classes.data?.pages.flatMap((p) => p.classes) ?? []).filter((c) => c.course_id === courseId && c.archived_at === null)
  const latest = drafts.data?.[0]
  const busy = latest?.status === 'queued' || latest?.status === 'running'
  const id = 'section-ai'
  const submit = () => {
    setTried(true)
    if (!classId || start.isPending || busy) return
    start.mutate({ provider: chosen, class_id: classId })
  }
  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      toast.push({ kind: 'success', message: t('sectionAi.copied') })
    } catch {
      toast.push({ kind: 'error', message: t('sectionAi.copyFailed') })
    }
  }
  return (
    <section data-testid={id} aria-labelledby={`${id}-title`} className="flex flex-col gap-4 rounded-3xl border border-border bg-surface-muted p-5 max-md:rounded-2xl max-md:p-4">
      <div data-testid={`${id}-heading`}>
        <h3 id={`${id}-title`} data-testid={`${id}-title`} className="text-base font-semibold">
          {t('sectionAi.title')}
        </h3>
        <p data-testid={`${id}-hint`} className="text-sm text-fg-muted">
          {t('sectionAi.hint')}
        </p>
      </div>
      <AiPromptField testId={`${id}-prompt`} source={sectionPrompt(courseId, sectionId)} label="aiPrompt.section.label" hint="aiPrompt.section.hint" />
      <div data-testid={`${id}-options`} className="grid gap-3 sm:grid-cols-2">
        <Select
          testId={`${id}-class`}
          label={t('sectionAi.class')}
          hint={t('sectionAi.classHint')}
          placeholder={t('sectionAi.classPlaceholder')}
          value={classId}
          error={tried && !classId ? t('sectionAi.classRequired') : undefined}
          options={courseClasses.map((c) => ({ value: c.id, label: c.title }))}
          onChange={(e) => setClassId(e.target.value)}
        />
        <Select
          testId={`${id}-provider`}
          label={t('aiGen.provider')}
          value={chosen}
          options={PROVIDERS.map((p) => ({ value: p, label: ownProviders.includes(p) ? t('aiGen.ownKey', { provider: t(PROVIDER_NAME[p]) }) : t(PROVIDER_NAME[p]) }))}
          onChange={(e) => setProvider(e.target.value as Provider)}
        />
      </div>
      {courseClasses.length === 0 && !classes.isPending && (
        <p data-testid={`${id}-no-class`} className="text-sm text-fg-muted">
          {t('sectionAi.noClass')}
        </p>
      )}
      <div data-testid={`${id}-actions`}>
        <Button testId={`${id}-generate`} variant="secondary" loading={start.isPending || busy} onClick={submit}>
          <Icon testId={`${id}-generate-icon`} name="sparkles" className="size-4" />
          {t('sectionAi.generate')}
        </Button>
      </div>
      {start.isError && <FormError testId={`${id}-error`} message={t(errorMessageKey(start.error, GENERATE_ERRORS))} />}
      {drafts.isError && <FormError testId={`${id}-drafts-error`} message={t(errorMessageKey(drafts.error))} />}
      {busy && (
        <p data-testid={`${id}-working`} role="status" className="text-sm text-fg-muted">
          {t(latest.status === 'queued' ? 'aiGen.stage.queued' : 'sectionAi.working')}
        </p>
      )}
      {latest?.status === 'failed' && (
        <p data-testid={`${id}-failed`} role="alert" className="text-body-sm text-danger-fg">
          {t('aiGen.failed', { reason: t((latest.error_code === 'ai_target_gone' ? 'sectionAi.failure.targetGone' : GENERATION_FAILURES[latest.error_code ?? '']) ?? 'ai.test.error.generic') })}
        </p>
      )}
      {latest?.status === 'done' && latest.markdown !== null && (
        <div data-testid={`${id}-draft`} className="flex flex-col gap-2">
          <Textarea testId={`${id}-draft-text`} label={t('sectionAi.draft')} hint={t('sectionAi.draftHint')} dir="auto" rows={10} readOnly value={latest.markdown} />
          <p data-testid={`${id}-draft-usage`} className="text-caption text-fg-muted">
            {t('sectionAi.usage', { tokens: fmt.number(latest.tokens_in + latest.tokens_out) })}
          </p>
          <div data-testid={`${id}-draft-actions`}>
            <Button testId={`${id}-draft-copy`} variant="secondary" size="sm" onClick={() => void copy(latest.markdown ?? '')}>
              {t('sectionAi.copy')}
            </Button>
          </div>
        </div>
      )}
    </section>
  )
}
