// The class's at-risk rules (M11-T03b; docs/specs/early-warning.md): a class
// switch (on by default), and per rule its switch and thresholds over the
// server's ranges, each rule with its plain-language text. The whole set is
// saved at once and only the changed values are sent. Flags are the
// professor's only: students never see them. Read-only on an archived class
// and under impersonation (the server refuses both too).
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
import { parseThreshold, RISK_FIELDS, RISK_RULES, riskRulesQuery, saveRiskRules, type RiskRule, type RiskRuleSet } from '../workspace/risk-api'

type Draft = { enabled: boolean; rules: Record<RiskRule, { on: boolean; values: Record<string, string> }> }

const toDraft = (enabled: boolean, r: RiskRuleSet): Draft => ({
  enabled,
  rules: Object.fromEntries(
    RISK_RULES.map((k) => [
      k,
      { on: r[k].on, values: Object.fromEntries(RISK_FIELDS[k].map(({ field }) => [field, String((r[k] as Record<string, number | boolean>)[field])])) },
    ]),
  ) as Draft['rules'],
})

const ERRORS: Partial<Record<string, MessageKey>> = {
  invalid_rules: 'risk.error.rules',
  invalid_settings: 'risk.error.settings',
  class_read_only: 'class.error.readOnly',
}

export function ClassRisk({ cls }: { cls: SchoolClass }) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const impersonating = Boolean(useQuery(meQuery).data?.impersonator_id)
  const readOnly = impersonating || cls.archived_at !== null
  const settings = useQuery(riskRulesQuery(cls.id))
  // null: not edited, the form shows the saved settings.
  const [draft, setDraft] = useState<Draft | null>(null)
  const [invalid, setInvalid] = useState<ReadonlySet<string>>(new Set())
  const [error, setError] = useState<MessageKey | null>(null)
  const save = useMutation({
    mutationFn: (change: { enabled?: boolean; rules?: RiskRuleSet }) => saveRiskRules(qc, cls.id, change),
    onSuccess: (data) => {
      setDraft(null)
      setError(null)
      setInvalid(new Set())
      toast.push({ kind: 'success', message: t(data.enabled ? 'risk.saved' : 'risk.savedOff') })
    },
    onError: (err) => {
      setError(errorMessageKey(err, ERRORS))
      if (isApiError(err) && err.code === 'class_read_only') void qc.invalidateQueries({ queryKey: classKeys.detail(cls.id) })
    },
  })

  const saved = settings.data
  const shown: Draft | null = saved ? (readOnly || draft === null ? toDraft(saved.enabled, saved.rules) : draft) : null
  // The typed set: a threshold that does not parse is NaN (refused on save).
  const typed =
    shown &&
    (Object.fromEntries(
      RISK_RULES.map((k) => [
        k,
        { on: shown.rules[k].on, ...Object.fromEntries(RISK_FIELDS[k].map(({ field, min, max }) => [field, parseThreshold(shown.rules[k].values[field] ?? '', min, max)])) },
      ]),
    ) as unknown as RiskRuleSet)
  const bad = (typed &&
    RISK_RULES.flatMap((k) => RISK_FIELDS[k].filter(({ field }) => Number.isNaN((typed[k] as unknown as Record<string, number>)[field])).map(({ field }) => `${k}-${field}`))) ?? []
  const rulesChanged = Boolean(saved && typed && RISK_RULES.some((k) => typed[k].on !== saved.rules[k].on || RISK_FIELDS[k].some(({ field }) => (typed[k] as unknown as Record<string, number>)[field] !== (saved.rules[k] as unknown as Record<string, number>)[field])))
  const dirty = !readOnly && draft !== null && saved !== undefined && (draft.enabled !== saved.enabled || (draft.enabled && rulesChanged))

  const edit = (change: Partial<Draft>) => {
    if (readOnly || !shown) return
    setDraft({ ...shown, ...change })
    setError(null)
  }
  const editRule = (k: RiskRule, change: Partial<Draft['rules'][RiskRule]>) => shown && edit({ rules: { ...shown.rules, [k]: { ...shown.rules[k], ...change } } })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (readOnly || !dirty || !saved || !typed || !draft) return
    if (draft.enabled && bad.length > 0) {
      setInvalid(new Set(bad))
      return
    }
    setInvalid(new Set())
    setError(null)
    save.mutate({
      ...(draft.enabled !== saved.enabled && { enabled: draft.enabled }),
      ...(draft.enabled && rulesChanged && { rules: typed }),
    })
  }

  return (
    <section data-testid="class-risk" aria-labelledby="class-risk-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="class-risk-heading">
        <h2 id="class-risk-title" data-testid="class-risk-title" className="text-base font-semibold">
          {t('risk.title')}
        </h2>
        <p data-testid="class-risk-hint" className="text-sm text-fg-muted">
          {impersonating ? t('errors.readOnlyImpersonation') : readOnly ? t('risk.readOnly') : t('risk.intro')}
        </p>
      </div>
      <ul data-testid="class-risk-notes" className="flex flex-col gap-1 rounded-lg bg-surface-muted px-3 py-2 text-sm">
        <li data-testid="class-risk-professor-only" className="font-medium">
          {t('risk.professorOnly')}
        </li>
        <li data-testid="class-risk-no-score">{t('risk.noScore')}</li>
      </ul>
      {settings.isPending ? (
        <SkeletonText testId="class-risk-loading" lines={2} />
      ) : settings.isError || !shown ? (
        <FormError testId="class-risk-load-error" message={t(errorMessageKey(settings.error))} />
      ) : (
        <form data-testid="class-risk-form" onSubmit={submit} noValidate className="flex flex-col gap-4">
          <Checkbox testId="class-risk-enabled" role="switch" label={t('risk.switchLabel')} hint={t('risk.switchHint')} checked={shown.enabled} disabled={readOnly} onChange={(e) => edit({ enabled: e.target.checked })} />
          {shown.enabled && (
            <div data-testid="class-risk-rules" className="flex flex-col gap-4">
              {RISK_RULES.map((k) => (
                <fieldset key={k} data-testid={`class-risk-rule-${k}`} className="flex min-w-0 flex-col gap-3 rounded-lg border border-border p-3">
                  <legend data-testid={`class-risk-rule-${k}-legend`} className="px-1 text-sm font-semibold">
                    {t(`risk.rule.${k}`)}
                  </legend>
                  <Checkbox
                    testId={`class-risk-rule-${k}-on`}
                    role="switch"
                    label={t('risk.ruleOn')}
                    hint={t(`risk.ruleText.${k}`)}
                    checked={shown.rules[k].on}
                    disabled={readOnly}
                    onChange={(e) => editRule(k, { on: e.target.checked })}
                  />
                  <div data-testid={`class-risk-rule-${k}-fields`} className="grid gap-4 sm:grid-cols-2">
                    {RISK_FIELDS[k].map(({ field, min, max }) => (
                      <Input
                        key={field}
                        testId={`class-risk-${k}-${field}`}
                        label={t(`risk.field.${k}.${field}` as MessageKey, { min, max })}
                        error={invalid.has(`${k}-${field}`) ? t('risk.error.range', { min, max }) : undefined}
                        // Text, not number: Arabic-Indic digits are typed here.
                        type="text"
                        inputMode="numeric"
                        autoComplete="off"
                        dir="ltr"
                        value={shown.rules[k].values[field] ?? ''}
                        disabled={readOnly || !shown.rules[k].on}
                        onChange={(e) => {
                          editRule(k, { values: { ...shown.rules[k].values, [field]: e.target.value } })
                          setInvalid((s) => new Set([...s].filter((x) => x !== `${k}-${field}`)))
                        }}
                      />
                    ))}
                  </div>
                </fieldset>
              ))}
            </div>
          )}
          {error && <FormError testId="class-risk-error" message={t(error)} />}
          {!readOnly && (
            <div data-testid="class-risk-actions" className="flex">
              <Button testId="class-risk-save" type="submit" disabled={!dirty} loading={save.isPending}>
                {t('common.save')}
              </Button>
            </div>
          )}
        </form>
      )}
    </section>
  )
}
