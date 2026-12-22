// A survey's access mode, the professor's side (SV-T03; docs/specs/surveys.md
// §2 `PUT …/access`): sign-in, public link or both; for a public link its
// address with a copy button and a QR code, the response cap, the
// proof-of-work, the closing date, pause and regenerate, and the anonymity
// warning. The mode is fixed once the survey has responses. A global survey
// shows its publication steps with the required validity date (and quick
// durations), its limits and protection, and its link at the side.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useState } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Skeleton } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'
import { useSurveyT } from './survey-scope'
import { SURVEY_ERRORS, SURVEY_PUBLIC_CAP_MAX, regenerateLink, setAccess, setPaused, updateSurvey, type Survey, type SurveyAccess as Access, type SurveyScope } from '../workspace/surveys-api'
import { VALIDITY_MAX_DAYS, allQuestions, defaultValidity, inputOf, localInput, toDraft, validityProblem } from './survey-form'

// The QR renderer is a lazy chunk (ROADMAP 2.7).
const QrCode = lazy(() => import('../ui/QrCode'))

const MODES: Access[] = ['signin', 'public', 'both']
const STAGES = ['draft', 'open', 'closed'] as const
// The validity's quick choices, in days from today (the date ends at 23:59).
const QUICK_DAYS = [7, 14, 30] as const

function inDays(n: number): string {
  const d = new Date()
  d.setDate(d.getDate() + n)
  d.setHours(23, 59, 0, 0)
  return localInput(d)
}

export function SurveyAccess({ scope, s, readOnly }: { scope: SurveyScope; s: Survey; readOnly: boolean }) {
  const t = useSurveyT(scope)
  const global = scope.kind === 'global'
  const qc = useQueryClient()
  const toast = useToast()
  const link = s.public_link
  const [mode, setMode] = useState<Access>(global ? 'public' : s.access)
  const [cap, setCap] = useState(String(link?.cap ?? 500))
  const [pow, setPow] = useState(link?.proof_of_work ?? true)
  const [closes, setCloses] = useState<string | null>(null)
  const [regenerating, setRegenerating] = useState(false)
  const idQuestion = allQuestions(toDraft(s.form)).some((q) => q.institutional_id)
  const capN = Number(cap)
  const capOk = mode === 'signin' || (Number.isInteger(capN) && capN >= 1 && capN <= SURVEY_PUBLIC_CAP_MAX)
  const isPublic = mode !== 'signin'
  const blocked = isPublic && idQuestion
  // A global survey has no access mode: it is public, and only the cap and the proof of work change.
  const canChoose = !readOnly && (global || (!s.locked && (s.public_allowed || s.access !== 'signin')))
  const changed = (!global && mode !== s.access) || (isPublic && (capN !== link?.cap || pow !== (link?.proof_of_work ?? true)))
  const save = useMutation({ mutationFn: () => setAccess(qc, scope, s.id, mode, isPublic ? capN : null, pow), onSuccess: () => toast.push({ kind: 'success', message: t('surveys.access.saved') }) })
  const pause = useMutation({ mutationFn: (paused: boolean) => setPaused(qc, scope, s.id, paused) })
  const regen = useMutation({
    mutationFn: () => regenerateLink(qc, scope, s.id),
    onSuccess: () => {
      setRegenerating(false)
      toast.push({ kind: 'success', message: t('surveys.link.regenerated') })
    },
  })
  const closing = useMutation({
    mutationFn: () => updateSurvey(qc, scope, s.id, { ...inputOf(s), closes_at: global ? validity : closes === '' ? null : closes }),
    onSuccess: () => setCloses(null),
  })
  const url = link ? new URL(link.path, window.location.origin).href : ''
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url)
      toast.push({ kind: 'success', message: t('surveys.link.copied') })
    } catch {
      toast.push({ kind: 'error', message: t('surveys.link.copyFailed') })
    }
  }
  const closesValue = closes ?? (s.closes_at ? inputOf(s).closes_at ?? '' : '')
  // A global survey's validity date is required: prefilled with today + 30 days until it is saved.
  const saved = s.closes_at ? inputOf(s).closes_at ?? '' : ''
  const validity = closes ?? (saved !== '' ? saved : defaultValidity())
  const problem = validityProblem(validity, s.opens_at ? inputOf(s).opens_at : null)
  // A saved date that has passed is not an error until the professor changes it; an open survey needs none to be saved again.
  const validityDirty = validity !== saved
  const validityError = validityDirty || saved === '' ? problem : null
  // The save button sits with the limits for a public link, or alone when only the mode changes.
  const saveRow = canChoose && changed && (
    <div data-testid="survey-access-save-row" className="flex flex-wrap items-center gap-3">
      <Button testId="survey-access-save" disabled={!capOk || blocked} loading={save.isPending} onClick={() => save.mutate()}>
        {t('surveys.access.save')}
      </Button>
      {save.isError && <FormError testId="survey-access-error" message={t(errorMessageKey(save.error, SURVEY_ERRORS))} />}
    </div>
  )
  const stage = s.state === 'open' ? 'open' : s.state === 'ended' || s.state === 'closed' ? 'closed' : 'draft'
  return (
    <Card testId="survey-access" as="section" aria-labelledby="survey-access-title" className="flex flex-col gap-3.5">
      <div data-testid="survey-access-head" className="flex flex-wrap items-center gap-2">
        <h3 data-testid="survey-access-title" id="survey-access-title" className="text-title-3">
          {t('surveys.access.title')}
        </h3>
        {!global && (
          <Badge testId="survey-access-current" tone={s.access === 'signin' ? 'neutral' : 'blue'}>
            {t(`surveys.access.${s.access}`)}
          </Badge>
        )}
      </div>
      <div data-testid="survey-access-layout" className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <div data-testid="survey-access-main" className="flex min-w-0 flex-col gap-3.5">
        {global ? null : canChoose ? (
          <SegmentedControl testId="survey-access-mode" label={t('surveys.access.mode')} value={mode} onChange={(v) => setMode(v as Access)} fill options={MODES.map((m) => ({ value: m, label: t(`surveys.access.${m}`) }))} />
        ) : (
          <p data-testid="survey-access-fixed" className="text-body-sm text-fg-secondary">
            {s.locked ? t('surveys.access.fixed') : readOnly ? t(`surveys.access.${s.access}Hint`) : t('surveys.access.orgOff')}
          </p>
        )}
        {!global && <p data-testid="survey-access-hint" className="text-body-sm text-fg-muted">
          {t(`surveys.access.${mode}Hint`)}
        </p>}
        {global && !s.public_allowed && (
          <InfoBanner testId="survey-access-org-off" tone="warning" live="none">
            {t('surveys.access.orgOff')}
          </InfoBanner>
        )}
          {global && (
            <section data-testid="survey-publish" aria-labelledby="survey-publish-title" className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
              <h4 data-testid="survey-publish-title" id="survey-publish-title" className="text-body font-semibold">
                {t('gsurveys.publish.title')}
              </h4>
              <ol data-testid="survey-publish-steps" className="grid grid-cols-3 gap-2">
                {STAGES.map((x, i) => {
                  const on = x === stage
                  const done = STAGES.indexOf(stage) > i
                  return (
                    <li
                      key={x}
                      data-testid={`survey-publish-step-${x}`}
                      aria-current={on ? 'step' : undefined}
                      className={cn('flex list-none flex-col gap-0.5 rounded-xl border px-3 py-2', on ? 'border-accent bg-accent-subtle' : 'border-border')}
                    >
                      <span data-testid={`survey-publish-step-${x}-name`} className={cn('inline-flex items-center gap-1.5 text-body-sm font-semibold', on ? 'text-accent' : done ? 'text-fg' : 'text-fg-muted')}>
                        {done && <Icon testId={`survey-publish-step-${x}-done`} name="check" className="size-3.5" />}
                        {t(`gsurveys.publish.${x}`)}
                      </span>
                      <span data-testid={`survey-publish-step-${x}-hint`} className="text-caption text-fg-muted">
                        {t(`gsurveys.publish.${x}Hint`)}
                      </span>
                    </li>
                  )
                })}
              </ol>
              <div data-testid="survey-validity" className="flex flex-col gap-2 rounded-2xl border border-border p-3.5">
                <div data-testid="survey-validity-row" className="flex flex-wrap items-end gap-2">
                  <Input
                    testId="survey-validity-input"
                    type="datetime-local"
                    required
                    disabled={readOnly}
                    label={t('gsurveys.validity.label', { zone: s.timezone })}
                    hint={t('gsurveys.validity.hint', { days: VALIDITY_MAX_DAYS })}
                    error={validityError ? t(`gsurveys.validity.${validityError}`, { days: VALIDITY_MAX_DAYS }) : undefined}
                    value={validity}
                    min={localInput(new Date())}
                    onChange={(e) => setCloses(e.target.value)}
                    className="min-w-0"
                  />
                  {!readOnly && (validityDirty || saved === '') && (
                    <Button testId="survey-validity-save" variant="secondary" disabled={problem !== null} loading={closing.isPending} onClick={() => closing.mutate()}>
                      {t('common.save')}
                    </Button>
                  )}
                </div>
                {!readOnly && (
                  <div data-testid="survey-validity-quick" role="group" aria-label={t('gsurveys.validity.quick')} className="flex flex-wrap items-center gap-1.5">
                    <span data-testid="survey-validity-quick-label" className="text-caption text-fg-muted">
                      {t('gsurveys.validity.quick')}
                    </span>
                    {QUICK_DAYS.map((n) => (
                      <Button key={n} testId={`survey-validity-quick-${n}`} variant="ghost" size="sm" onClick={() => setCloses(inDays(n))}>
                        {t('gsurveys.validity.days', { count: n })}
                      </Button>
                    ))}
                  </div>
                )}
                {saved === '' && (
                  <p data-testid="survey-validity-needed" role="status" className="text-body-sm text-fg-secondary">
                    {t('gsurveys.validity.needed')}
                  </p>
                )}
                {closing.isError && <FormError testId="survey-validity-error" message={t(errorMessageKey(closing.error, SURVEY_ERRORS))} />}
              </div>
            </section>
          )}
        {isPublic && !global && (
          <InfoBanner testId="survey-access-anonymity" tone="warning" live="none" title={t('surveys.access.anonymityTitle')}>
            {mode === 'both' ? t('surveys.access.anonymityBoth') : t('surveys.access.anonymityPublic')}
          </InfoBanner>
        )}
        {blocked && (
          <p data-testid="survey-access-id-blocked" role="alert" className="rounded-lg bg-danger-subtle px-3 py-2 text-body-sm text-danger-fg">
            {t('surveys.access.idBlocked')}
          </p>
        )}
          {canChoose && isPublic && (
            <section data-testid="survey-access-limits" aria-label={t('gsurveys.limits.title')} className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
              {global && (
                <h4 data-testid="survey-access-limits-title" className="text-body font-semibold">
                  {t('gsurveys.limits.title')}
                </h4>
              )}
              <div data-testid="survey-access-options" className="grid gap-3.5 sm:grid-cols-2">
                <Input
                  testId="survey-access-cap"
                  type="number"
                  inputMode="numeric"
                  min={1}
                  max={SURVEY_PUBLIC_CAP_MAX}
                  label={t('surveys.access.cap')}
                  hint={t('surveys.access.capHint', { max: SURVEY_PUBLIC_CAP_MAX })}
                  error={capOk ? undefined : t('surveys.access.capError', { max: SURVEY_PUBLIC_CAP_MAX })}
                  value={cap}
                  onChange={(e) => setCap(e.target.value)}
                />
                <Switch testId="survey-access-pow" label={t('surveys.access.pow')} hint={t('surveys.access.powHint')} checked={pow} onChange={(e) => setPow(e.target.checked)} />
              </div>
              {saveRow}
            </section>
          )}
          {!(canChoose && isPublic) && saveRow}
        </div>
        <div data-testid="survey-access-side" className="flex min-w-0 flex-col gap-3.5 lg:sticky lg:top-4">
          {link && s.access !== 'signin' && (
            <div data-testid="survey-link" className="flex flex-col gap-3 rounded-2xl border border-border p-3.5">
              <div data-testid="survey-link-head" className="flex flex-wrap items-center gap-2">
                <h4 data-testid="survey-link-title" className="text-body font-semibold">
                  {t('surveys.link.title')}
                </h4>
                <Badge testId="survey-link-state" tone={link.paused ? 'warning' : link.answering ? 'success' : 'neutral'}>
                  {link.paused ? t('surveys.link.paused') : link.answering ? t('surveys.link.answering') : t('surveys.link.idle')}
                </Badge>
                <span data-testid="survey-link-counts" className="text-caption text-fg-muted">
                  {t('surveys.link.counts', { count: s.counts.public, cap: link.cap })}
                </span>
              </div>
              <div data-testid="survey-link-row" className="flex flex-wrap items-center gap-2">
                <input data-testid="survey-link-url" readOnly dir="ltr" aria-label={t('surveys.link.title')} value={url} onFocus={(e) => e.currentTarget.select()} className="min-h-11 min-w-0 flex-1 basis-64 rounded-xl border border-border bg-surface px-3 text-body-sm" />
                <Button testId="survey-link-copy" variant="secondary" icon="copy" onClick={() => void copy()}>
                  {t('surveys.link.copy')}
                </Button>
              </div>
              <div data-testid="survey-link-qr-frame" className="w-40 max-w-full rounded-xl bg-qr-light p-2">
                <Suspense fallback={<Skeleton testId="survey-link-qr-loading" className="aspect-square w-full" />}>
                  <QrCode testId="survey-link-qr" value={url} label={t('surveys.link.qrLabel')} className="block aspect-square w-full" />
                </Suspense>
              </div>
              {!readOnly && (
                <div data-testid="survey-link-actions" className="flex flex-col gap-3">
                  <Switch
                    testId="survey-link-pause"
                    label={t('surveys.link.pause')}
                    hint={t('surveys.link.pauseHint')}
                    checked={link.paused}
                    disabled={pause.isPending}
                    onChange={(e) => pause.mutate(e.target.checked)}
                  />
                  {pause.isError && <FormError testId="survey-link-pause-error" message={t(errorMessageKey(pause.error, SURVEY_ERRORS))} />}
                  <Button testId="survey-link-regenerate" variant="danger-outline" icon="refresh" className="self-start" onClick={() => setRegenerating(true)}>
                    {t('surveys.link.regenerate')}
                  </Button>
                  {!global && (
                  <div data-testid="survey-link-closing" className="flex flex-wrap items-end gap-2">
                    <Input testId="survey-link-closes" type="datetime-local" label={t('surveys.settings.closes', { zone: s.timezone })} hint={t('surveys.settings.closesPublicHint')} value={closesValue} onChange={(e) => setCloses(e.target.value)} className="min-w-0" />
                    {closes !== null && closes !== (inputOf(s).closes_at ?? '') && (
                      <Button testId="survey-link-closes-save" variant="secondary" disabled={closes === ''} loading={closing.isPending} onClick={() => closing.mutate()}>
                        {t('common.save')}
                      </Button>
                    )}
                  </div>
                  )}
                  {!global && closing.isError && <FormError testId="survey-link-closes-error" message={t(errorMessageKey(closing.error, SURVEY_ERRORS))} />}
                  <p data-testid="survey-link-device" className="text-caption text-fg-muted">
                    {t('surveys.link.deviceNote')}
                  </p>
                </div>
              )}
            </div>
          )}
        </div>
      </div>
      <ConfirmModal
        testId="survey-link-regenerate-confirm"
        open={regenerating}
        title={t('surveys.link.regenerateTitle')}
        body={t('surveys.link.regenerateBody')}
        confirmLabel={t('surveys.link.regenerate')}
        pending={regen.isPending}
        error={regen.isError ? t(errorMessageKey(regen.error, SURVEY_ERRORS)) : undefined}
        onConfirm={() => regen.mutate()}
        onClose={() => setRegenerating(false)}
      />
    </Card>
  )
}
