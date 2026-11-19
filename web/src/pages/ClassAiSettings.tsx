// The class's AI settings (M9-T07; docs/specs/ai.md "Class AI settings"):
// the language of the AI's grading comments for the class, and the notice
// the class's students see on their class page (on by default, the owner's
// switch). Saved on each change, like the email switches. Hidden when AI is
// not set up on the server (the keys answer 503 ai_unavailable); read-only on
// an archived class and under impersonation (the server refuses both too).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'
import { aiKeysQuery, isAiOff } from '../app/ai-api'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Checkbox } from '../ui/Checkbox'
import { Select } from '../ui/Select'
import { useToast } from '../ui/toast-context'
import { CLASS_AI_LANGUAGES, classKeys, setClassAi, type ClassAiLanguage, type SchoolClass } from '../workspace/classes-api'

const LANGUAGE: Record<ClassAiLanguage, MessageKey> = {
  fr: 'classAi.language.fr',
  ar: 'classAi.language.ar',
  en: 'classAi.language.en',
}

type Change = { ai_language?: ClassAiLanguage; ai_notice_enabled?: boolean }

export function ClassAiSettings({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const me = useQuery(meQuery).data
  const impersonating = Boolean(me?.impersonator_id)
  // AI off on the server: no card (an impersonating admin reads 404 here: the card stays, read-only).
  const keys = useQuery({ ...aiKeysQuery({ kind: 'own' }), enabled: !impersonating })
  const readOnly = impersonating || cls.archived_at !== null
  const key = classKeys.detail(cls.id)
  // Only the latest change's answer is applied (an older save's slower answer never wins).
  const latest = useRef(0)
  const save = useMutation({
    mutationFn: ({ change }: { change: Change; seq: number }) => setClassAi(cls.id, change),
    onMutate: async ({ change }) => {
      await qc.cancelQueries({ queryKey: key })
      qc.setQueryData<SchoolClass>(key, (old) => (old ? { ...old, ...change } : old))
    },
    onSuccess: (data, { seq }) => {
      if (seq === latest.current) qc.setQueryData(key, data)
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
    onSettled: (_d, err, { seq }) => {
      if (err || seq === latest.current) void qc.invalidateQueries({ queryKey: key })
    },
  })
  // Until the keys answer, nothing: on a server without AI the card would flash.
  if (!impersonating && keys.isPending) return null
  if (keys.isError && isAiOff(keys.error)) return null
  const change = (c: Change) => {
    if (readOnly) return
    latest.current += 1
    save.mutate({ change: c, seq: latest.current })
  }

  return (
    <section data-testid="class-ai" aria-labelledby="class-ai-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="class-ai-heading">
        <h2 id="class-ai-title" data-testid="class-ai-title" className="text-base font-semibold">
          {t('classAi.title')}
        </h2>
        <p data-testid="class-ai-hint" className="text-sm text-fg-muted">
          {readOnly ? t('classAi.readOnly') : t('classAi.hint')}
        </p>
      </div>
      <Select
        testId="class-ai-language"
        label={t('classAi.languageLabel')}
        hint={t('classAi.languageHint')}
        className="sm:w-64"
        disabled={readOnly}
        value={cls.ai_language ?? 'fr'}
        options={CLASS_AI_LANGUAGES.map((l) => ({ value: l, label: t(LANGUAGE[l]) }))}
        onChange={(e) => change({ ai_language: e.target.value as ClassAiLanguage })}
      />
      <Checkbox
        testId="class-ai-notice"
        role="switch"
        label={t('classAi.noticeLabel')}
        hint={t('classAi.noticeHint')}
        checked={cls.ai_notice_enabled ?? true}
        disabled={readOnly}
        onChange={(e) => change({ ai_notice_enabled: e.target.checked })}
      />
    </section>
  )
}
