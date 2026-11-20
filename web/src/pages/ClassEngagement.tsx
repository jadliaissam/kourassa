// The class's points (M11-T01b; docs/specs/engagement.md): off by default; a
// switch, and when on the professor's rules over the fixed catalogue of
// events, each 0–100 points (0: not counted). Turning it on fills the rules
// with the preset, and nothing is saved until "Enregistrer": the form keeps a
// draft. Points never count in grades, and the rules apply to the class's
// whole history (both said here). Read-only on an archived class and under
// impersonation (the server refuses both too). The leaderboard switch
// (M11-T02b) shows under the rules while points are on; students opt in
// themselves.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { classKeys, type SchoolClass } from '../workspace/classes-api'
import {
  ENGAGEMENT_KINDS,
  ENGAGEMENT_PRESET,
  engagementQuery,
  kindId,
  parsePoints,
  saveEngagement,
  type EngagementKind,
  type EngagementRules,
} from '../workspace/engagement-api'

type Draft = { enabled: boolean; leaderboard: boolean; rules: Record<EngagementKind, string> }

const asText = (r: EngagementRules): Draft['rules'] => Object.fromEntries(ENGAGEMENT_KINDS.map((k) => [k, String(r[k])])) as Draft['rules']

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_rules: 'engagement.error.rules',
  invalid_settings: 'engagement.error.settings',
  class_read_only: 'class.error.readOnly',
}

export function ClassEngagement({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery(meQuery).data?.impersonator_id)
  const readOnly = impersonating || cls.archived_at !== null
  const settings = useQuery(engagementQuery(cls.id))
  // null: not edited, the form shows the saved settings.
  const [draft, setDraft] = useState<Draft | null>(null)
  const [invalid, setInvalid] = useState<ReadonlySet<EngagementKind>>(new Set())
  const [error, setError] = useState<MessageKey | null>(null)
  const save = useMutation({
    mutationFn: (change: { enabled?: boolean; leaderboard?: boolean; rules?: EngagementRules }) => saveEngagement(qc, cls.id, change),
    onSuccess: (data) => {
      setDraft(null)
      setError(null)
      toast.push({ kind: 'success', message: t(data.enabled ? 'engagement.saved' : 'engagement.savedOff') })
    },
    onError: (err) => {
      setError(errorMessageKey(err, ERRORS))
      // A class found read-only by the refusal: the class is read again, the card turns read-only.
      if (isApiError(err) && err.code === 'class_read_only') void qc.invalidateQueries({ queryKey: classKeys.detail(cls.id) })
    },
  })

  const saved = settings.data
  // A read-only class shows the saved settings, never a draft.
  const shown: Draft | null = saved ? (readOnly || draft === null ? { enabled: saved.enabled, leaderboard: saved.leaderboard, rules: asText(saved.rules) } : draft) : null
  const typed = shown && Object.fromEntries(ENGAGEMENT_KINDS.map((k) => [k, parsePoints(shown.rules[k])])) as Record<EngagementKind, number>
  const rulesChanged = Boolean(saved && typed && ENGAGEMENT_KINDS.some((k) => typed[k] !== saved.rules[k]))
  const dirty = !readOnly && draft !== null && saved !== undefined && (draft.enabled !== saved.enabled || (draft.enabled && (rulesChanged || draft.leaderboard !== saved.leaderboard)))

  const edit = (change: Partial<Draft>) => {
    if (readOnly || !shown) return
    setDraft({ ...shown, ...change })
    setError(null)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (readOnly || !dirty || !saved || !typed) return
    if (draft.enabled && ENGAGEMENT_KINDS.some((k) => Number.isNaN(typed[k]))) {
      setInvalid(new Set(ENGAGEMENT_KINDS.filter((k) => Number.isNaN(typed[k]))))
      return
    }
    setInvalid(new Set())
    setError(null)
    save.mutate({
      ...(draft.enabled !== saved.enabled && { enabled: draft.enabled }),
      ...(draft.enabled && draft.leaderboard !== saved.leaderboard && { leaderboard: draft.leaderboard }),
      ...(draft.enabled && rulesChanged && { rules: typed }),
    })
  }

  return (
    <section data-testid="class-engagement" aria-labelledby="class-engagement-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="class-engagement-heading">
        <h2 id="class-engagement-title" data-testid="class-engagement-title" className="text-base font-semibold">
          {t('engagement.title')}
        </h2>
        <p data-testid="class-engagement-hint" className="text-sm text-fg-muted">
          {readOnly ? t('engagement.readOnly') : t('engagement.intro')}
        </p>
      </div>
      <ul data-testid="class-engagement-notes" className="flex flex-col gap-1 rounded-lg bg-surface-muted px-3 py-2 text-sm">
        <li data-testid="class-engagement-never-grades" className="font-medium">
          {t('engagement.neverGrades')}
        </li>
        <li data-testid="class-engagement-history">{t('engagement.history')}</li>
      </ul>
      {settings.isPending ? (
        <SkeletonText testId="class-engagement-loading" lines={2} />
      ) : settings.isError || !shown || !typed ? (
        <FormError testId="class-engagement-load-error" message={t(errorMessageKey(settings.error))} />
      ) : (
        <form data-testid="class-engagement-form" onSubmit={submit} noValidate className="flex flex-col gap-4">
          <Checkbox
            testId="class-engagement-enabled"
            role="switch"
            label={t('engagement.switchLabel')}
            hint={t('engagement.switchHint')}
            checked={shown.enabled}
            disabled={readOnly}
            onChange={(e) => edit({ enabled: e.target.checked })}
          />
          {shown.enabled && (
            <div data-testid="class-engagement-rules" role="group" aria-labelledby="class-engagement-rules-title" className="flex flex-col gap-3">
              <div data-testid="class-engagement-rules-head" className="flex flex-wrap items-start justify-between gap-2">
                <div data-testid="class-engagement-rules-intro">
                  <h3 id="class-engagement-rules-title" data-testid="class-engagement-rules-title" className="text-sm font-semibold">
                    {t('engagement.rulesTitle')}
                  </h3>
                  <p data-testid="class-engagement-rules-hint" className="text-sm text-fg-muted">
                    {t('engagement.rulesHint')}
                  </p>
                </div>
                {!readOnly && (
                  <Button testId="class-engagement-preset" type="button" variant="ghost" size="sm" onClick={() => edit({ rules: asText(ENGAGEMENT_PRESET) })}>
                    {t('engagement.preset')}
                  </Button>
                )}
              </div>
              <div data-testid="class-engagement-rule-list" className="grid gap-4 sm:grid-cols-2">
                {ENGAGEMENT_KINDS.map((k) => (
                  <Input
                    key={k}
                    testId={`class-engagement-rule-${kindId(k)}`}
                    label={t(`engagement.rule.${k}`)}
                    hint={t(`engagement.ruleHint.${k}`)}
                    error={invalid.has(k) ? t('engagement.error.points') : undefined}
                    // Text, not number: Arabic-Indic digits are typed here, and an unparseable number reads as "" in a number field.
                    type="text"
                    inputMode="numeric"
                    autoComplete="off"
                    dir="ltr"
                    value={shown.rules[k]}
                    disabled={readOnly}
                    onChange={(e) => {
                      edit({ rules: { ...shown.rules, [k]: e.target.value } })
                      setInvalid((s) => new Set([...s].filter((x) => x !== k)))
                    }}
                  />
                ))}
              </div>
              <Checkbox
                testId="class-engagement-leaderboard"
                role="switch"
                label={t('engagement.leaderboard.label')}
                hint={t('engagement.leaderboard.hint')}
                checked={shown.leaderboard}
                disabled={readOnly}
                onChange={(e) => edit({ leaderboard: e.target.checked })}
              />
              <p data-testid="class-engagement-students-see" className="rounded-lg bg-brand-subtle px-3 py-2 text-sm text-fg">
                {t('engagement.studentsSee')}
              </p>
            </div>
          )}
          {error && <FormError testId="class-engagement-error" message={t(error)} />}
          {!readOnly && (
            <div data-testid="class-engagement-actions" className="flex">
              <Button testId="class-engagement-save" type="submit" disabled={!dirty} loading={save.isPending}>
                {t('common.save')}
              </Button>
            </div>
          )}
        </form>
      )}
    </section>
  )
}
