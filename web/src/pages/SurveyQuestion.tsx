// One question's settings in the form builder (SV-T03; docs/specs/surveys.md
// §3): wording, key, required, default, the validation settings of its type,
// its options or rows, the institutional-ID flag and its rule. Once the
// survey has responses only the wording is editable (`structure` false).
import type { ReactNode } from 'react'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Switch } from '../ui/Switch'
import { Textarea } from '../ui/Textarea'
import { SURVEY_HELP_MAX, SURVEY_LABEL_MAX, SURVEY_MAX_OPTIONS, SURVEY_OPTION_LABEL_MAX, SURVEY_PLACEHOLDER_MAX, type Settings, type SurveyScope } from '../workspace/surveys-api'
import { useSurveyT } from './survey-scope'
import { LogicEditor } from './SurveyLogic'
import { KEY_PATTERN, newOption, setSetting, type DOption, type DQuestion } from './survey-form'

interface Props {
  scope: SurveyScope
  q: DQuestion
  /** Questions a rule may name: the earlier ones. */
  earlier: DQuestion[]
  /** The structure is editable (no responses yet, not read only). */
  structure: boolean
  /** The wording is editable (not read only). */
  wording: boolean
  /** The survey is anonymous or public: an institutional-ID question is refused. */
  noInstitutionalId: boolean
  keyTaken: boolean
  onPatch: (patch: Partial<DQuestion>) => void
}

const DEFAULTABLE = ['short_text', 'long_text', 'number', 'email', 'url', 'phone', 'date', 'time', 'datetime', 'single_choice', 'yes_no', 'rating', 'slider']
const PLACEHOLDER = ['short_text', 'long_text', 'number', 'email', 'url', 'phone']

function NumSetting({ testId, label, hint, value, disabled, onChange }: { testId: string; label: string; hint?: string; value: unknown; disabled: boolean; onChange: (v: number | undefined) => void }) {
  return (
    <Input testId={testId} type="number" label={label} hint={hint} disabled={disabled} value={value === undefined ? '' : String(value)} onChange={(e) => onChange(e.target.value === '' ? undefined : Number(e.target.value))} />
  )
}

export function QuestionEditor({ scope, q, earlier, structure, wording, noInstitutionalId, keyTaken, onPatch }: Props) {
  const t = useSurveyT(scope)
  const id = `survey-q-${q.uid}`
  const st = q.settings
  const set = (name: string, value: unknown) => onPatch({ settings: setSetting(st, name, value) })
  const setS = (patch: Settings) => onPatch({ settings: { ...st, ...patch } })
  const keyBad = q.key !== '' && !KEY_PATTERN.test(q.key)
  const textual = q.type === 'short_text' || q.type === 'long_text'
  const dateLike = q.type === 'date' || q.type === 'time' || q.type === 'datetime'
  const inputType = q.type === 'date' ? 'date' : q.type === 'time' ? 'time' : 'datetime-local'
  const scale = q.type === 'rating' || q.type === 'slider'
  const grid: ReactNode[] = []
  if (textual) {
    grid.push(
      <NumSetting key="minl" testId={`${id}-min-length`} label={t('surveys.setting.minLength')} value={st.min_length} disabled={!structure} onChange={(v) => set('min_length', v)} />,
      <NumSetting key="maxl" testId={`${id}-max-length`} label={t('surveys.setting.maxLength')} value={st.max_length} disabled={!structure} onChange={(v) => set('max_length', v)} />,
      <Input key="pat" testId={`${id}-pattern`} label={t('surveys.setting.pattern')} hint={t('surveys.setting.patternHint')} dir="ltr" maxLength={200} disabled={!structure} value={String(st.pattern ?? '')} onChange={(e) => set('pattern', e.target.value)} />,
      <Select
        key="cs"
        testId={`${id}-charset`}
        label={t('surveys.setting.charset')}
        disabled={!structure}
        value={String(st.charset ?? '')}
        onChange={(e) => set('charset', e.target.value)}
        options={['', 'letters', 'alphanumeric', 'digits', 'no_emoji'].map((c) => ({ value: c, label: t(`surveys.charset.${c || 'any'}` as MessageKey) }))}
      />,
    )
  }
  if (q.type === 'number') {
    grid.push(
      <NumSetting key="min" testId={`${id}-min`} label={t('surveys.setting.min')} value={st.min} disabled={!structure} onChange={(v) => set('min', v)} />,
      <NumSetting key="max" testId={`${id}-max`} label={t('surveys.setting.max')} value={st.max} disabled={!structure} onChange={(v) => set('max', v)} />,
      <NumSetting key="step" testId={`${id}-step`} label={t('surveys.setting.step')} value={st.step} disabled={!structure} onChange={(v) => set('step', v)} />,
      <NumSetting key="dec" testId={`${id}-decimals`} label={t('surveys.setting.decimals')} value={st.decimals} disabled={!structure || st.integer === true} onChange={(v) => set('decimals', v)} />,
    )
  }
  if (dateLike) {
    grid.push(
      <Input key="min" testId={`${id}-min`} type={inputType} label={t('surveys.setting.earliest')} disabled={!structure} value={String(st.min ?? '')} onChange={(e) => set('min', e.target.value)} />,
      <Input key="max" testId={`${id}-max`} type={inputType} label={t('surveys.setting.latest')} disabled={!structure} value={String(st.max ?? '')} onChange={(e) => set('max', e.target.value)} />,
    )
  }
  if (q.type === 'rating') {
    grid.push(
      <Select
        key="min"
        testId={`${id}-rating-min`}
        label={t('surveys.setting.ratingMin')}
        disabled={!structure}
        value={String(st.min ?? 1)}
        onChange={(e) => setS({ min: Number(e.target.value) })}
        options={[
          { value: '0', label: '0' },
          { value: '1', label: '1' },
        ]}
      />,
      <NumSetting key="max" testId={`${id}-rating-max`} label={t('surveys.setting.ratingMax')} hint={t('surveys.setting.ratingMaxHint')} value={st.max ?? 5} disabled={!structure} onChange={(v) => set('max', v)} />,
      <Select
        key="disp"
        testId={`${id}-display`}
        label={t('surveys.setting.display')}
        disabled={!structure}
        value={String(st.display ?? 'stars')}
        onChange={(e) => set('display', e.target.value === 'stars' ? '' : e.target.value)}
        options={[
          { value: 'stars', label: t('surveys.display.stars') },
          { value: 'numbers', label: t('surveys.display.numbers') },
        ]}
      />,
    )
  }
  if (q.type === 'slider') {
    grid.push(
      <NumSetting key="min" testId={`${id}-min`} label={t('surveys.setting.min')} value={st.min} hint={t('surveys.setting.sliderMinHint')} disabled={!structure} onChange={(v) => set('min', v)} />,
      <NumSetting key="max" testId={`${id}-max`} label={t('surveys.setting.max')} value={st.max} hint={t('surveys.setting.sliderMaxHint')} disabled={!structure} onChange={(v) => set('max', v)} />,
      <NumSetting key="step" testId={`${id}-step`} label={t('surveys.setting.step')} value={st.step} disabled={!structure} onChange={(v) => set('step', v)} />,
    )
  }
  if (scale) {
    grid.push(
      <Input key="minlab" testId={`${id}-min-label`} label={t('surveys.setting.minLabel')} dir="auto" maxLength={100} disabled={!wording} value={String(st.min_label ?? '')} onChange={(e) => set('min_label', e.target.value)} />,
      <Input key="maxlab" testId={`${id}-max-label`} label={t('surveys.setting.maxLabel')} dir="auto" maxLength={100} disabled={!wording} value={String(st.max_label ?? '')} onChange={(e) => set('max_label', e.target.value)} />,
    )
  }
  if (q.type === 'single_choice') {
    grid.push(
      <Select
        key="disp"
        testId={`${id}-display`}
        label={t('surveys.setting.display')}
        disabled={!structure}
        value={String(st.display ?? 'radio')}
        onChange={(e) => set('display', e.target.value === 'radio' ? '' : e.target.value)}
        options={[
          { value: 'radio', label: t('surveys.display.radio') },
          { value: 'dropdown', label: t('surveys.display.dropdown') },
        ]}
      />,
    )
  }
  if (q.type === 'multiple_choice') {
    grid.push(
      <NumSetting key="minc" testId={`${id}-min-count`} label={t('surveys.setting.minCount')} value={st.min_count} disabled={!structure} onChange={(v) => set('min_count', v)} />,
      <NumSetting key="maxc" testId={`${id}-max-count`} label={t('surveys.setting.maxCount')} value={st.max_count} disabled={!structure} onChange={(v) => set('max_count', v)} />,
    )
  }
  const toggles: ReactNode[] = []
  const toggle = (key: string, label: string, checked: boolean, change: (c: boolean) => void, disabled = !structure) =>
    toggles.push(<Switch key={key} testId={`${id}-${key}`} label={label} checked={checked} disabled={disabled} onChange={(e) => change(e.target.checked)} />)
  if (textual) toggle('trim', t('surveys.setting.trim'), st.trim !== false, (c) => setS({ trim: c ? undefined : false }))
  if (q.type === 'number') toggle('integer', t('surveys.setting.integer'), st.integer === true, (c) => set('integer', c))
  if (q.type === 'date' || q.type === 'datetime') {
    toggle('no-past', t('surveys.setting.noPast'), st.no_past === true, (c) => setS({ no_past: c || undefined, ...(c ? { no_future: undefined } : {}) }))
    toggle('no-future', t('surveys.setting.noFuture'), st.no_future === true, (c) => setS({ no_future: c || undefined, ...(c ? { no_past: undefined } : {}) }))
  }
  if (q.type === 'single_choice' || q.type === 'multiple_choice') toggle('other', t('surveys.setting.allowOther'), st.allow_other === true, (c) => set('allow_other', c))
  if (['single_choice', 'multiple_choice', 'likert', 'ranking'].includes(q.type)) toggle('shuffle', t('surveys.setting.shuffle'), st.shuffle === true, (c) => set('shuffle', c))
  return (
    <div data-testid={`${id}-editor`} className="flex flex-col gap-3.5">
      <Textarea
        testId={`${id}-label`}
        label={q.type === 'statement' ? t('surveys.q.statement') : t('surveys.q.label')}
        hint={q.type === 'statement' ? t('surveys.q.statementHint') : undefined}
        dir="auto"
        rows={2}
        maxLength={SURVEY_LABEL_MAX}
        disabled={!wording}
        value={q.label}
        onChange={(e) => onPatch({ label: e.target.value })}
      />
      {q.type !== 'statement' && (
        <>
          <Input testId={`${id}-help`} label={t('surveys.q.help')} dir="auto" maxLength={SURVEY_HELP_MAX} disabled={!wording} value={q.help} onChange={(e) => onPatch({ help: e.target.value })} />
          <div data-testid={`${id}-basics`} className="grid items-start gap-3.5 sm:grid-cols-2">
            <Input
              testId={`${id}-key`}
              label={t('surveys.q.key')}
              hint={t('surveys.q.keyHint')}
              error={keyBad ? t('surveys.q.keyError') : keyTaken ? t('surveys.q.keyTaken') : undefined}
              dir="ltr"
              maxLength={64}
              disabled={!structure}
              value={q.key}
              onChange={(e) => onPatch({ key: e.target.value, keyAuto: false })}
            />
            {PLACEHOLDER.includes(q.type) && (
              <Input testId={`${id}-placeholder`} label={t('surveys.q.placeholder')} dir="auto" maxLength={SURVEY_PLACEHOLDER_MAX} disabled={!wording} value={q.placeholder} onChange={(e) => onPatch({ placeholder: e.target.value })} />
            )}
          </div>
          <Switch testId={`${id}-required`} label={t('surveys.q.required')} checked={q.required} disabled={!structure} onChange={(e) => onPatch({ required: e.target.checked })} />
          {DEFAULTABLE.includes(q.type) && (
            <DefaultField id={id} q={q} disabled={!wording} onChange={(v) => onPatch({ default_value: v })} />
          )}
          {grid.length > 0 && (
            <div data-testid={`${id}-settings`} className="grid items-start gap-3.5 sm:grid-cols-2">
              {grid}
            </div>
          )}
          {toggles.length > 0 && (
            <div data-testid={`${id}-toggles`} className="flex flex-col">
              {toggles}
            </div>
          )}
          {(q.type === 'single_choice' || q.type === 'multiple_choice' || q.type === 'ranking') && (
            <OptionsEditor id={`${id}-options`} title={q.type === 'ranking' ? t('surveys.q.items') : t('surveys.q.options')} list={q.options} exclusive={q.type === 'multiple_choice'} structure={structure} wording={wording} onChange={(options) => onPatch({ options })} />
          )}
          {q.type === 'likert' && (
            <>
              <OptionsEditor id={`${id}-rows`} title={t('surveys.q.rows')} list={q.rows} structure={structure} wording={wording} onChange={(rows) => onPatch({ rows })} />
              <OptionsEditor id={`${id}-options`} title={t('surveys.q.columns')} list={q.options} structure={structure} wording={wording} onChange={(options) => onPatch({ options })} />
            </>
          )}
          {q.type === 'short_text' && (
            <div data-testid={`${id}-institutional`} className="flex flex-col gap-1">
              <Checkbox
                testId={`${id}-institutional-id`}
                label={t('surveys.q.institutionalId')}
                hint={noInstitutionalId ? t('surveys.q.institutionalIdBlocked') : t('surveys.q.institutionalIdHint')}
                checked={q.institutional_id}
                disabled={!structure || (noInstitutionalId && !q.institutional_id)}
                onChange={(e) => onPatch({ institutional_id: e.target.checked })}
              />
              {q.institutional_id && noInstitutionalId && (
                <p data-testid={`${id}-institutional-error`} role="alert" className="text-caption text-danger-fg">
                  {t('surveys.q.institutionalIdBlocked')}
                </p>
              )}
            </div>
          )}
        </>
      )}
      <div data-testid={`${id}-logic-block`} className="flex flex-col gap-1.5">
        <h5 data-testid={`${id}-logic-title`} className="text-body-sm font-semibold">
          {t('surveys.logic.title')}
        </h5>
        <LogicEditor testId={`${id}-logic`} rule={q.logic} candidates={earlier} disabled={!structure} onChange={(logic) => onPatch({ logic })} />
      </div>
    </div>
  )
}

function DefaultField({ id, q, disabled, onChange }: { id: string; q: DQuestion; disabled: boolean; onChange: (v: string | null) => void }) {
  const { t } = useI18n()
  const label = t('surveys.q.default')
  const value = q.default_value ?? ''
  const tid = `${id}-default`
  const out = (v: string) => onChange(v === '' ? null : v)
  if (q.type === 'single_choice') {
    return <Select testId={tid} label={label} disabled={disabled} value={value} onChange={(e) => out(e.target.value)} options={[{ value: '', label: t('surveys.q.noDefault') }, ...q.options.map((o) => ({ value: o.value, label: o.label || o.value }))]} />
  }
  if (q.type === 'yes_no') {
    return (
      <Select
        testId={tid}
        label={label}
        disabled={disabled}
        value={value}
        onChange={(e) => out(e.target.value)}
        options={[
          { value: '', label: t('surveys.q.noDefault') },
          { value: 'yes', label: t('surveys.preview.yes') },
          { value: 'no', label: t('surveys.preview.no') },
        ]}
      />
    )
  }
  const type = q.type === 'date' ? 'date' : q.type === 'time' ? 'time' : q.type === 'datetime' ? 'datetime-local' : ['number', 'rating', 'slider'].includes(q.type) ? 'number' : 'text'
  return <Input testId={tid} type={type} label={label} dir={type === 'text' ? 'auto' : undefined} disabled={disabled} value={value} onChange={(e) => out(e.target.value)} />
}

function OptionsEditor({ id, title, list, exclusive = false, structure, wording, onChange }: { id: string; title: string; list: DOption[]; exclusive?: boolean; structure: boolean; wording: boolean; onChange: (l: DOption[]) => void }) {
  const { t } = useI18n()
  const move = (i: number, d: -1 | 1) => {
    const next = [...list]
    const j = i + d
    if (j < 0 || j >= next.length) return
    ;[next[i], next[j]] = [next[j]!, next[i]!]
    onChange(next)
  }
  return (
    <div data-testid={id} className="flex flex-col gap-2">
      <h5 data-testid={`${id}-title`} className="text-body-sm font-semibold">
        {title}
      </h5>
      <ul data-testid={`${id}-list`} className="flex flex-col gap-2">
        {list.map((o, i) => (
          <li key={o.uid} data-testid={`${id}-${i}`} className="flex flex-wrap items-center gap-1.5">
            <Input
              testId={`${id}-${i}-label`}
              label={t('surveys.q.optionLabel', { n: i + 1 })}
              dir="auto"
              maxLength={SURVEY_OPTION_LABEL_MAX}
              disabled={!wording}
              value={o.label}
              onChange={(e) => onChange(list.map((x, j) => (j === i ? { ...x, label: e.target.value } : x)))}
              className="min-w-0"
            />
            {structure && (
              <>
                {exclusive && (
                  <Checkbox testId={`${id}-${i}-exclusive`} label={t('surveys.q.exclusive')} checked={Boolean(o.exclusive)} onChange={(e) => onChange(list.map((x, j) => (j === i ? { ...x, exclusive: e.target.checked } : x)))} />
                )}
                <IconButton testId={`${id}-${i}-up`} label={t('surveys.builder.moveUp')} icon="chevronUp" size="sm" disabled={i === 0} onClick={() => move(i, -1)} />
                <IconButton testId={`${id}-${i}-down`} label={t('surveys.builder.moveDown')} icon="chevronDown" size="sm" disabled={i === list.length - 1} onClick={() => move(i, 1)} />
                <IconButton testId={`${id}-${i}-remove`} label={t('surveys.q.removeOption')} icon="trash" size="sm" tone="danger" onClick={() => onChange(list.filter((_, j) => j !== i))} />
              </>
            )}
          </li>
        ))}
      </ul>
      {structure && (
        <Button testId={`${id}-add`} variant="ghost" size="sm" icon="plus" className="self-start" disabled={list.length >= SURVEY_MAX_OPTIONS} onClick={() => onChange([...list, newOption(list)])}>
          {t('surveys.q.addOption')}
        </Button>
      )}
    </div>
  )
}
