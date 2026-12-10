// The rule editor of a question or a page (SV-T03; docs/specs/surveys.md §3
// Rules): show or hide the item when all (or any) of some comparisons on
// earlier questions hold. It edits one level of comparisons; a rule with
// nested groups (made elsewhere) is kept as is and can only be removed.
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import type { Condition, Rule } from '../workspace/surveys-api'
import { OPS, comparisons, isSimpleRule, noValueOp, ruleOf, type DQuestion } from './survey-form'

interface Props {
  testId: string
  rule: Rule | null
  onChange: (rule: Rule | null) => void
  /** The questions the rule may name (earlier ones, with a key and an answer). */
  candidates: DQuestion[]
  disabled?: boolean
}

/** A value to start a comparison with, for a question and an operator. */
function startValue(q: DQuestion, op: string): unknown {
  if (noValueOp(op)) return undefined
  if (op === 'in' || op === 'not_in') return q.options.slice(0, 1).map((o) => o.value)
  if (q.type === 'single_choice' || q.type === 'multiple_choice') return q.options[0]?.value ?? ''
  if (q.type === 'yes_no') return true
  if (['number', 'rating', 'slider'].includes(q.type)) return 0
  return ''
}

const comparison = (q: DQuestion): Condition => {
  const op = OPS[q.type][0] ?? 'is_empty'
  return { question: q.key, op, ...(noValueOp(op) ? {} : { value: startValue(q, op) }) }
}

export function LogicEditor({ testId, rule, onChange, candidates, disabled = false }: Props) {
  const { t } = useI18n()
  const usable = candidates.filter((q) => OPS[q.type].length > 0)
  if (!rule) {
    return (
      <div data-testid={testId} className="flex flex-col items-start gap-1.5">
        <Button testId={`${testId}-add`} variant="secondary" size="sm" icon="plus" disabled={disabled || usable.length === 0} onClick={() => onChange(ruleOf('show', 'all', [comparison(usable[0]!)]))}>
          {t('surveys.logic.add')}
        </Button>
        {usable.length === 0 && (
          <p data-testid={`${testId}-none`} className="text-caption text-fg-muted">
            {t('surveys.logic.noEarlier')}
          </p>
        )}
      </div>
    )
  }
  if (!isSimpleRule(rule)) {
    return (
      <div data-testid={testId} className="flex flex-wrap items-center gap-2">
        <p data-testid={`${testId}-complex`} className="text-body-sm text-fg-secondary">
          {t('surveys.logic.complex')}
        </p>
        <Button testId={`${testId}-remove`} variant="danger-outline" size="sm" icon="trash" disabled={disabled} onClick={() => onChange(null)}>
          {t('surveys.logic.remove')}
        </Button>
      </div>
    )
  }
  const { mode, items } = comparisons(rule)
  const set = (nextItems: Condition[], nextMode = mode, action = rule.action) => onChange(nextItems.length === 0 ? null : ruleOf(action, nextMode, nextItems))
  const byKey = new Map(usable.map((q) => [q.key, q]))
  return (
    <div data-testid={testId} className="flex flex-col gap-2.5 rounded-xl border border-border p-3">
      <div data-testid={`${testId}-head`} className="flex flex-wrap items-end gap-2">
        <Select
          testId={`${testId}-action`}
          label={t('surveys.logic.action')}
          disabled={disabled}
          value={rule.action}
          onChange={(e) => set(items, mode, e.target.value as Rule['action'])}
          options={[
            { value: 'show', label: t('surveys.logic.show') },
            { value: 'hide', label: t('surveys.logic.hide') },
          ]}
        />
        {items.length > 1 && (
          <Select
            testId={`${testId}-mode`}
            label={t('surveys.logic.mode')}
            disabled={disabled}
            value={mode}
            onChange={(e) => set(items, e.target.value as 'all' | 'any')}
            options={[
              { value: 'all', label: t('surveys.logic.all') },
              { value: 'any', label: t('surveys.logic.any') },
            ]}
          />
        )}
        <Button testId={`${testId}-remove`} variant="danger-outline" size="sm" icon="trash" disabled={disabled} onClick={() => onChange(null)}>
          {t('surveys.logic.remove')}
        </Button>
      </div>
      <ul data-testid={`${testId}-items`} className="flex flex-col gap-2">
        {items.map((c, i) => {
          const q = byKey.get(c.question ?? '')
          const id = `${testId}-c${i}`
          const patch = (p: Condition) => set(items.map((x, j) => (j === i ? p : x)))
          return (
            <li key={i} data-testid={id} className="flex flex-wrap items-end gap-2">
              <Select
                testId={`${id}-question`}
                label={t('surveys.logic.question')}
                disabled={disabled}
                value={c.question ?? ''}
                onChange={(e) => {
                  const next = byKey.get(e.target.value)
                  if (next) patch(comparison(next))
                }}
                options={[...(q ? [] : [{ value: c.question ?? '', label: c.question ?? '' }]), ...usable.map((x) => ({ value: x.key, label: x.label.trim() || x.key }))]}
              />
              <Select
                testId={`${id}-op`}
                label={t('surveys.logic.op')}
                disabled={disabled || !q}
                value={c.op ?? ''}
                onChange={(e) => {
                  const op = e.target.value
                  patch({ question: c.question, op, ...(noValueOp(op) || !q ? {} : { value: startValue(q, op) }) })
                }}
                options={(q ? OPS[q.type] : []).map((op) => ({ value: op, label: t(`surveys.op.${op}` as MessageKey) }))}
              />
              {q && !noValueOp(c.op) && <ValueField testId={`${id}-value`} q={q} c={c} disabled={disabled} onChange={(value) => patch({ ...c, value })} />}
              <IconButton testId={`${id}-remove`} label={t('surveys.logic.removeComparison')} icon="close" size="sm" disabled={disabled} onClick={() => set(items.filter((_, j) => j !== i))} />
            </li>
          )
        })}
      </ul>
      <Button testId={`${testId}-add-comparison`} variant="ghost" size="sm" icon="plus" className="self-start" disabled={disabled || usable.length === 0 || items.length >= 20} onClick={() => set([...items, comparison(usable[0]!)])}>
        {t('surveys.logic.addComparison')}
      </Button>
    </div>
  )
}

function ValueField({ testId, q, c, disabled, onChange }: { testId: string; q: DQuestion; c: Condition; disabled: boolean; onChange: (v: unknown) => void }) {
  const { t } = useI18n()
  const label = t('surveys.logic.value')
  if (c.op === 'in' || c.op === 'not_in') {
    const picked = Array.isArray(c.value) ? (c.value as string[]) : []
    return (
      <fieldset data-testid={testId} className="flex flex-col gap-1">
        <legend data-testid={`${testId}-legend`} className="text-caption font-medium text-fg-secondary">
          {label}
        </legend>
        {q.options.map((o) => (
          <Checkbox
            key={o.uid}
            testId={`${testId}-${o.value}`}
            label={o.label || o.value}
            disabled={disabled}
            checked={picked.includes(o.value)}
            onChange={(e) => {
              const next = e.target.checked ? [...picked, o.value] : picked.filter((x) => x !== o.value)
              onChange(next.length === 0 ? picked : next)
            }}
          />
        ))}
      </fieldset>
    )
  }
  if (q.type === 'single_choice' || q.type === 'multiple_choice') {
    return (
      <Select testId={testId} label={label} disabled={disabled} value={String(c.value ?? '')} onChange={(e) => onChange(e.target.value)} options={q.options.map((o) => ({ value: o.value, label: o.label || o.value }))} />
    )
  }
  if (q.type === 'yes_no') {
    return (
      <Select
        testId={testId}
        label={label}
        disabled={disabled}
        value={c.value === false ? 'no' : 'yes'}
        onChange={(e) => onChange(e.target.value === 'yes')}
        options={[
          { value: 'yes', label: t('surveys.preview.yes') },
          { value: 'no', label: t('surveys.preview.no') },
        ]}
      />
    )
  }
  if (['number', 'rating', 'slider'].includes(q.type)) {
    return <Input testId={testId} type="number" label={label} disabled={disabled} value={String(c.value ?? '')} onChange={(e) => onChange(e.target.value === '' ? '' : Number(e.target.value))} />
  }
  const type = q.type === 'date' ? 'date' : q.type === 'time' ? 'time' : q.type === 'datetime' ? 'datetime-local' : 'text'
  return <Input testId={testId} type={type} label={label} dir={type === 'text' ? 'auto' : undefined} disabled={disabled} value={String(c.value ?? '')} onChange={(e) => onChange(e.target.value)} />
}
