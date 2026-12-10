// The export studio's editors (SV-T06): a column's pipeline (add, reorder,
// remove steps), the replacement rules and one-hot dialogs, the missing rule
// and the row steps. Every edit is local until the studio asks for a preview.
import { useState, type ReactNode } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Dialog } from '../ui/Dialog'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Switch } from '../ui/Switch'
import { Textarea } from '../ui/Textarea'
import {
  CONDITION_OPS,
  MAX_CONDITIONS,
  MAX_PAIRS,
  MAX_PIPELINE,
  MAX_ROW_OPS,
  MAX_RULES,
  MAX_SORT_KEYS,
  MAX_TOKENS,
  MISSING_ACTIONS,
  OP_SPEC,
  OP_SPECS,
  ROW_OPS,
  msg,
  parsePairs,
  type MissingRule,
  type Op,
  type OneHot,
  type Pair,
  type ParamKind,
  type ReplaceRule,
  type RowCondition,
  type RowOp,
} from '../workspace/surveys-export-api'

export interface SourceOption {
  id: string
  label: string
}

function move<T>(list: T[], i: number, by: -1 | 1): T[] {
  const j = i + by
  if (j < 0 || j >= list.length) return list
  const out = [...list]
  ;[out[i], out[j]] = [out[j]!, out[i]!]
  return out
}

/** Up, down and remove buttons of a list row. */
function RowTools({ testId, i, n, onMove, onRemove }: { testId: string; i: number; n: number; onMove: (by: -1 | 1) => void; onRemove: () => void }) {
  const { t } = useI18n()
  return (
    <div data-testid={`${testId}-tools`} className="flex shrink-0 items-center">
      <IconButton testId={`${testId}-up`} icon="chevronUp" label={t('surveys.export.moveUp')} size="sm" disabled={i === 0} onClick={() => onMove(-1)} />
      <IconButton testId={`${testId}-down`} icon="chevronDown" label={t('surveys.export.moveDown')} size="sm" disabled={i === n - 1} onClick={() => onMove(1)} />
      <IconButton testId={`${testId}-remove`} icon="trash" label={t('common.delete')} size="sm" onClick={onRemove} />
    </div>
  )
}

// ---- Pairs ----

function PairsEditor({ testId, pairs, onChange }: { testId: string; pairs: Pair[]; onChange: (p: Pair[]) => void }) {
  const { t } = useI18n()
  const [paste, setPaste] = useState('')
  const set = (i: number, patch: Partial<Pair>) => onChange(pairs.map((p, j) => (j === i ? { ...p, ...patch } : p)))
  return (
    <div data-testid={testId} className="flex flex-col gap-2">
      {pairs.map((p, i) => (
        <div key={i} data-testid={`${testId}-${i}`} className="flex items-end gap-2">
          <Input testId={`${testId}-${i}-from`} label={t('surveys.export.param.from')} dir="auto" value={p.from} onChange={(e) => set(i, { from: e.target.value })} />
          <Input testId={`${testId}-${i}-to`} label={t('surveys.export.param.to')} dir="auto" value={p.to} onChange={(e) => set(i, { to: e.target.value })} />
          <IconButton testId={`${testId}-${i}-remove`} icon="trash" label={t('common.delete')} size="sm" onClick={() => onChange(pairs.filter((_, j) => j !== i))} />
        </div>
      ))}
      <div data-testid={`${testId}-actions`} className="flex flex-wrap gap-2">
        <Button testId={`${testId}-add`} size="sm" variant="secondary" icon="plus" disabled={pairs.length >= MAX_PAIRS} onClick={() => onChange([...pairs, { from: '', to: '' }])}>
          {t('surveys.export.addPair')}
        </Button>
      </div>
      <Textarea
        testId={`${testId}-paste`}
        label={t('surveys.export.pastePairs')}
        hint={t('surveys.export.pastePairsHint')}
        dir="auto"
        rows={2}
        value={paste}
        onChange={(e) => setPaste(e.target.value)}
      />
      <div data-testid={`${testId}-paste-box`}>
        <Button
          testId={`${testId}-paste-add`}
          size="sm"
          variant="secondary"
          disabled={paste.trim() === ''}
          onClick={() => {
            onChange([...pairs.filter((p) => p.from !== '' || p.to !== ''), ...parsePairs(paste)].slice(0, MAX_PAIRS))
            setPaste('')
          }}
        >
          {t('surveys.export.pasteAdd')}
        </Button>
      </div>
    </div>
  )
}

/** A comma-separated list of numbers or texts; the parsed list is sent on every keystroke. */
function ListField({
  testId,
  label,
  hint,
  value,
  numbers,
  onChange,
}: {
  testId: string
  label: string
  hint?: string
  value: (string | number)[]
  numbers: boolean
  onChange: (v: (string | number)[]) => void
}) {
  const [text, setText] = useState(value.join(', '))
  return (
    <Input
      testId={testId}
      label={label}
      hint={hint}
      dir="auto"
      value={text}
      onChange={(e) => {
        setText(e.target.value)
        const parts = e.target.value
          .split(',')
          .map((x) => x.trim())
          .filter((x) => x !== '')
        onChange(numbers ? parts.map(Number).filter((n) => Number.isFinite(n)) : parts)
      }}
    />
  )
}

// ---- The replacement rules dialog ----

export function ReplaceDialog({ testId, rules, onSave, onClose }: { testId: string; rules: ReplaceRule[]; onSave: (r: ReplaceRule[]) => void; onClose: () => void }) {
  const { t } = useI18n()
  const [draft, setDraft] = useState<ReplaceRule[]>(rules.length ? rules : [{ from: '', to: '' }])
  const set = (i: number, patch: Partial<ReplaceRule>) => setDraft(draft.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  const ready = draft.length > 0 && draft.every((r) => r.from !== '')
  return (
    <Dialog
      testId={testId}
      open
      onClose={onClose}
      size="xl"
      icon="swap"
      title={t('surveys.export.replace.title')}
      description={t('surveys.export.replace.hint')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${testId}-cancel`} variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button
            testId={`${testId}-save`}
            disabled={!ready}
            onClick={() => {
              onSave(draft)
              onClose()
            }}
          >
            {t('common.save')}
          </Button>
        </>
      }
    >
      <div data-testid={`${testId}-rules`} className="flex flex-col gap-3">
        {draft.map((r, i) => (
          <div key={i} data-testid={`${testId}-rule-${i}`} className="flex flex-col gap-2 rounded-xl border border-border p-3">
            <div data-testid={`${testId}-rule-${i}-fields`} className="flex items-end gap-2">
              <Input testId={`${testId}-rule-${i}-from`} label={t('surveys.export.param.from')} dir="auto" value={r.from} onChange={(e) => set(i, { from: e.target.value })} />
              <Input testId={`${testId}-rule-${i}-to`} label={t('surveys.export.param.to')} dir="auto" value={r.to} onChange={(e) => set(i, { to: e.target.value })} />
              <RowTools testId={`${testId}-rule-${i}`} i={i} n={draft.length} onMove={(by) => setDraft(move(draft, i, by))} onRemove={() => setDraft(draft.filter((_, j) => j !== i))} />
            </div>
            <div data-testid={`${testId}-rule-${i}-options`} className="flex flex-wrap gap-x-5 gap-y-1">
              <Checkbox testId={`${testId}-rule-${i}-regex`} label={t('surveys.export.replace.regex')} checked={r.regex === true} onChange={(e) => set(i, { regex: e.target.checked })} />
              <Checkbox
                testId={`${testId}-rule-${i}-case`}
                label={t('surveys.export.param.ignore_case')}
                checked={r.ignore_case === true}
                onChange={(e) => set(i, { ignore_case: e.target.checked })}
              />
              <Checkbox testId={`${testId}-rule-${i}-first`} label={t('surveys.export.replace.first')} checked={r.first === true} onChange={(e) => set(i, { first: e.target.checked })} />
            </div>
          </div>
        ))}
        <div data-testid={`${testId}-add-box`}>
          <Button testId={`${testId}-add`} size="sm" variant="secondary" icon="plus" disabled={draft.length >= MAX_RULES} onClick={() => setDraft([...draft, { from: '', to: '' }])}>
            {t('surveys.export.replace.add')}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}

// ---- The one-hot dialog ----

export function OneHotDialog({
  testId,
  value,
  name,
  onSave,
  onRemove,
  onClose,
}: {
  testId: string
  value: OneHot | undefined
  name: string
  onSave: (o: OneHot) => void
  onRemove: () => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const [d, setD] = useState<OneHot>(value ?? {})
  const minOk = d.min_count === undefined || (Number.isInteger(d.min_count) && d.min_count >= 0)
  return (
    <Dialog
      testId={testId}
      open
      onClose={onClose}
      size="lg"
      icon="grip"
      title={t('surveys.export.onehot.title', { name })}
      description={t('surveys.export.onehot.hint')}
      closeLabel={t('common.close')}
      footer={
        <>
          {value && (
            <Button
              testId={`${testId}-remove`}
              variant="danger-outline"
              onClick={() => {
                onRemove()
                onClose()
              }}
            >
              {t('surveys.export.onehot.remove')}
            </Button>
          )}
          <Button testId={`${testId}-cancel`} variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button
            testId={`${testId}-save`}
            disabled={!minOk}
            onClick={() => {
              onSave(d)
              onClose()
            }}
          >
            {t('common.save')}
          </Button>
        </>
      }
    >
      <div data-testid={`${testId}-fields`} className="flex flex-col gap-3.5">
        <div data-testid={`${testId}-grid`} className="grid gap-3.5 sm:grid-cols-2">
          <Input
            testId={`${testId}-prefix`}
            label={t('surveys.export.onehot.prefix')}
            hint={t('surveys.export.onehot.prefixHint')}
            dir="auto"
            value={d.prefix ?? ''}
            onChange={(e) => setD({ ...d, prefix: e.target.value })}
          />
          <Input testId={`${testId}-separator`} label={t('surveys.export.onehot.separator')} dir="auto" value={d.separator ?? '_'} onChange={(e) => setD({ ...d, separator: e.target.value })} />
          <Input
            testId={`${testId}-min`}
            type="number"
            inputMode="numeric"
            min={0}
            label={t('surveys.export.onehot.minCount')}
            hint={t('surveys.export.onehot.minCountHint')}
            error={minOk ? undefined : t('surveys.export.invalidNumber')}
            value={d.min_count ?? ''}
            onChange={(e) =>
              setD({
                ...d,
                min_count: e.target.value === '' ? undefined : Number(e.target.value),
              })
            }
          />
          <Input
            testId={`${testId}-other`}
            label={t('surveys.export.onehot.otherLabel')}
            hint={t('surveys.export.onehot.otherLabelHint')}
            dir="auto"
            value={d.other_label ?? ''}
            onChange={(e) => setD({ ...d, other_label: e.target.value })}
          />
        </div>
        <Switch
          testId={`${testId}-drop-first`}
          label={t('surveys.export.onehot.dropFirst')}
          hint={t('surveys.export.onehot.dropFirstHint')}
          checked={d.drop_first === true}
          onChange={(e) => setD({ ...d, drop_first: e.target.checked })}
        />
        <Switch testId={`${testId}-missing`} label={t('surveys.export.onehot.missingColumn')} checked={d.missing_column === true} onChange={(e) => setD({ ...d, missing_column: e.target.checked })} />
      </div>
    </Dialog>
  )
}

// ---- The missing rule ----

export function MissingEditor({ testId, value, sources, onChange }: { testId: string; value: MissingRule; sources: SourceOption[]; onChange: (m: MissingRule) => void }) {
  const { t } = useI18n()
  const action = value.action ?? 'blank'
  const tokens = value.tokens ?? []
  return (
    <div data-testid={testId} className="flex flex-col gap-3">
      <div data-testid={`${testId}-select-grid`} className="grid gap-3.5 sm:grid-cols-2">
        <Select
          testId={`${testId}-empty`}
          label={t('surveys.export.missing.empty')}
          value={value.empty ?? 'spaces'}
          onChange={(e) => onChange({ ...value, empty: e.target.value as 'spaces' | 'exact' })}
          options={[
            { value: 'spaces', label: t('surveys.export.missing.emptySpaces') },
            { value: 'exact', label: t('surveys.export.missing.emptyExact') },
          ]}
        />
        <Select
          testId={`${testId}-action`}
          label={t('surveys.export.missing.action')}
          value={action}
          onChange={(e) => onChange({ ...value, action: e.target.value })}
          options={MISSING_ACTIONS.map((a) => ({
            value: a,
            label: t(msg(`surveys.export.missing.a.${a}`)),
          }))}
        />
      </div>
      <ListField
        testId={`${testId}-tokens`}
        label={t('surveys.export.missing.tokens', { max: MAX_TOKENS })}
        hint={t('surveys.export.missing.tokensHint')}
        value={tokens}
        numbers={false}
        onChange={(v) => onChange({ ...value, tokens: (v as string[]).slice(0, MAX_TOKENS) })}
      />
      {action === 'placeholder' && (
        <Input testId={`${testId}-value`} label={t('surveys.export.missing.value')} dir="auto" value={value.value ?? ''} onChange={(e) => onChange({ ...value, value: e.target.value })} />
      )}
      {(action === 'ffill' || action === 'bfill') && (
        <Select
          testId={`${testId}-order`}
          label={t('surveys.export.missing.orderBy')}
          value={value.order_by ?? ''}
          onChange={(e) => onChange({ ...value, order_by: e.target.value })}
          options={[{ value: '', label: t('surveys.export.missing.orderRows') }, ...sources.map((s) => ({ value: s.id, label: s.label }))]}
        />
      )}
      <Switch
        testId={`${testId}-flag`}
        label={t('surveys.export.missing.flag')}
        hint={t('surveys.export.missing.flagHint')}
        checked={value.flag === true}
        onChange={(e) => onChange({ ...value, flag: e.target.checked })}
      />
    </div>
  )
}

// ---- The pipeline ----

function Param({ testId, p, op, sources, onChange, onRules }: { testId: string; p: ParamKind; op: Op; sources: SourceOption[]; onChange: (patch: Partial<Op>) => void; onRules: () => void }) {
  const { t } = useI18n()
  const label = t(msg(`surveys.export.param.${String(p.key)}`))
  const raw = op[p.key]
  const tid = `${testId}-${String(p.key)}`
  const patch = (v: unknown) => onChange({ [p.key]: v } as Partial<Op>)
  switch (p.k) {
    case 'int':
    case 'num':
      return (
        <Input
          testId={tid}
          type="number"
          inputMode="decimal"
          label={label}
          min={p.k === 'int' ? p.min : undefined}
          max={p.k === 'int' ? p.max : undefined}
          value={typeof raw === 'number' ? raw : ''}
          onChange={(e) => patch(e.target.value === '' ? undefined : Number(e.target.value))}
        />
      )
    case 'text':
      return <Input testId={tid} label={label} dir="auto" maxLength={p.max} value={typeof raw === 'string' ? raw : ''} onChange={(e) => patch(e.target.value)} />
    case 'bool':
      return <Checkbox testId={tid} label={label} checked={raw === true} onChange={(e) => patch(e.target.checked)} />
    case 'select':
      return (
        <Select
          testId={tid}
          label={label}
          value={typeof raw === 'string' ? raw : p.def}
          onChange={(e) => patch(e.target.value)}
          options={p.options.map((o) => ({
            value: o,
            label: t(msg(`surveys.export.opt.${o}`)),
          }))}
        />
      )
    case 'numbers':
      return <ListField testId={tid} label={label} hint={t('surveys.export.param.edgesHint')} value={Array.isArray(raw) ? (raw as number[]) : []} numbers onChange={patch} />
    case 'strings':
      return <ListField testId={tid} label={label} hint={t('surveys.export.param.labelsHint')} value={Array.isArray(raw) ? (raw as string[]) : []} numbers={false} onChange={patch} />
    case 'pairs':
      return <PairsEditor testId={tid} pairs={Array.isArray(raw) ? (raw as Pair[]) : []} onChange={patch} />
    case 'rules':
      return (
        <div data-testid={tid} className="flex items-center gap-3">
          <span data-testid={`${tid}-count`} className="text-body-sm text-fg-secondary">
            {t('surveys.export.replace.count', {
              count: Array.isArray(raw) ? raw.length : 0,
            })}
          </span>
          <Button testId={`${tid}-edit`} size="sm" variant="secondary" icon="pencil" onClick={onRules}>
            {t('surveys.export.replace.edit')}
          </Button>
        </div>
      )
    case 'column':
      return (
        <Select
          testId={tid}
          label={label}
          value={typeof raw === 'string' ? raw : ''}
          onChange={(e) => patch(e.target.value === '' ? undefined : e.target.value)}
          options={[{ value: '', label: t('surveys.export.param.columnNone') }, ...sources.map((s) => ({ value: s.id, label: s.label }))]}
        />
      )
  }
}

export function PipelineEditor({ testId, ops, sources, identity, onChange }: { testId: string; ops: Op[]; sources: SourceOption[]; identity: boolean; onChange: (o: Op[]) => void }) {
  const { t } = useI18n()
  const [adding, setAdding] = useState('trim')
  const [rulesAt, setRulesAt] = useState<number | null>(null)
  const specs = OP_SPECS.filter((s) => !s.identity || identity)
  const set = (i: number, patch: Partial<Op>) => onChange(ops.map((o, j) => (j === i ? { ...o, ...patch } : o)))
  return (
    <div data-testid={testId} className="flex flex-col gap-3">
      {ops.length === 0 && (
        <p data-testid={`${testId}-empty`} className="text-body-sm text-fg-muted">
          {t('surveys.export.pipeline.empty')}
        </p>
      )}
      {ops.map((o, i) => {
        const spec = OP_SPEC.get(o.op)
        return (
          <div key={i} data-testid={`${testId}-step-${i}`} className="flex flex-col gap-2 rounded-xl border border-border p-3">
            <div data-testid={`${testId}-step-${i}-head`} className="flex items-center justify-between gap-2">
              <span data-testid={`${testId}-step-${i}-name`} className="text-body-sm font-semibold">
                {i + 1}. {t(msg(`surveys.export.op.${o.op}`))}
              </span>
              <RowTools testId={`${testId}-step-${i}`} i={i} n={ops.length} onMove={(by) => onChange(move(ops, i, by))} onRemove={() => onChange(ops.filter((_, j) => j !== i))} />
            </div>
            {spec && spec.params.length > 0 && (
              <div data-testid={`${testId}-step-${i}-params`} className="grid gap-3 sm:grid-cols-2">
                {spec.params.map((p) => (
                  <Param key={String(p.key)} testId={`${testId}-step-${i}`} p={p} op={o} sources={sources} onChange={(patch) => set(i, patch)} onRules={() => setRulesAt(i)} />
                ))}
              </div>
            )}
          </div>
        )
      })}
      <div data-testid={`${testId}-new-box`} className="flex flex-wrap items-end gap-2">
        <Select
          testId={`${testId}-new`}
          label={t('surveys.export.pipeline.add')}
          value={adding}
          onChange={(e) => setAdding(e.target.value)}
          options={specs.map((s) => ({
            value: s.op,
            label: t(msg(`surveys.export.op.${s.op}`)),
            group: t(msg(`surveys.export.opGroup.${s.group}`)),
          }))}
        />
        <Button
          testId={`${testId}-add`}
          variant="secondary"
          icon="plus"
          disabled={ops.length >= MAX_PIPELINE}
          onClick={() =>
            onChange([
              ...ops,
              {
                op: adding,
                ...structuredClone(OP_SPEC.get(adding)?.init ?? {}),
              },
            ])
          }
        >
          {t('surveys.export.pipeline.addStep')}
        </Button>
      </div>
      {rulesAt !== null && <ReplaceDialog testId={`${testId}-replace`} rules={ops[rulesAt]?.rules ?? []} onSave={(r) => set(rulesAt, { rules: r })} onClose={() => setRulesAt(null)} />}
    </div>
  )
}

// ---- The row steps ----

function ConditionRow({
  testId,
  c,
  sources,
  n,
  i,
  onChange,
  onMove,
  onRemove,
}: {
  testId: string
  c: RowCondition
  sources: SourceOption[]
  n: number
  i: number
  onChange: (c: RowCondition) => void
  onMove: (by: -1 | 1) => void
  onRemove: () => void
}) {
  const { t } = useI18n()
  const noValue = c.op === 'empty' || c.op === 'not_empty'
  return (
    <div data-testid={testId} className="flex flex-wrap items-end gap-2">
      <Select
        testId={`${testId}-column`}
        label={t('surveys.export.rows.column')}
        value={c.column}
        onChange={(e) => onChange({ ...c, column: e.target.value })}
        options={sources.map((s) => ({ value: s.id, label: s.label }))}
      />
      <Select
        testId={`${testId}-op`}
        label={t('surveys.export.rows.operator')}
        value={c.op}
        onChange={(e) => onChange({ ...c, op: e.target.value })}
        options={CONDITION_OPS.map((o) => ({
          value: o,
          label: t(msg(`surveys.export.cond.${o}`)),
        }))}
      />
      {!noValue && <Input testId={`${testId}-value`} label={t('surveys.export.rows.value')} dir="auto" value={c.value ?? ''} onChange={(e) => onChange({ ...c, value: e.target.value })} />}
      <RowTools testId={testId} i={i} n={n} onMove={onMove} onRemove={onRemove} />
    </div>
  )
}

export function RowOpsEditor({ testId, rows, sources, onChange }: { testId: string; rows: RowOp[]; sources: SourceOption[]; onChange: (r: RowOp[]) => void }) {
  const { t } = useI18n()
  const [adding, setAdding] = useState<string>('filter')
  const first = sources[0]?.id ?? ''
  const set = (i: number, patch: Partial<RowOp>) => onChange(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  const fresh = (op: string): RowOp => {
    switch (op) {
      case 'dedupe':
        return { op, columns: first ? [first] : [], keep: 'first' }
      case 'filter':
        return {
          op,
          combine: 'and',
          conditions: [{ column: first, op: 'eq', value: '' }],
        }
      case 'sort':
        return { op, by: [{ column: first }] }
      default:
        return { op, n: 100 }
    }
  }
  const body = (r: RowOp, i: number): ReactNode => {
    const id = `${testId}-${i}`
    switch (r.op) {
      case 'dedupe':
        return (
          <div data-testid={`${id}-dedupe`} className="flex flex-col gap-2">
            <fieldset data-testid={`${id}-columns`} className="flex flex-wrap gap-x-4 gap-y-1">
              <legend data-testid={`${id}-dedupe-legend`} className="text-body-sm font-medium">{t('surveys.export.rows.dedupeColumns')}</legend>
              {sources.map((s) => (
                <Checkbox
                  key={s.id}
                  testId={`${id}-col-${s.id}`}
                  label={s.label}
                  checked={r.columns?.includes(s.id) === true}
                  onChange={(e) =>
                    set(i, {
                      columns: e.target.checked ? [...(r.columns ?? []), s.id] : (r.columns ?? []).filter((x) => x !== s.id),
                    })
                  }
                />
              ))}
            </fieldset>
            <Select
              testId={`${id}-keep`}
              label={t('surveys.export.rows.keep')}
              value={r.keep ?? 'first'}
              onChange={(e) => set(i, { keep: e.target.value })}
              options={[
                { value: 'first', label: t('surveys.export.rows.keepFirst') },
                { value: 'last', label: t('surveys.export.rows.keepLast') },
              ]}
            />
          </div>
        )
      case 'filter': {
        const cs = r.conditions ?? []
        return (
          <div data-testid={`${id}-filter`} className="flex flex-col gap-2">
            <Select
              testId={`${id}-combine`}
              label={t('surveys.export.rows.combine')}
              value={r.combine ?? 'and'}
              onChange={(e) => set(i, { combine: e.target.value })}
              options={[
                { value: 'and', label: t('surveys.export.rows.and') },
                { value: 'or', label: t('surveys.export.rows.or') },
              ]}
            />
            {cs.map((c, k) => (
              <ConditionRow
                key={k}
                testId={`${id}-cond-${k}`}
                c={c}
                sources={sources}
                n={cs.length}
                i={k}
                onChange={(x) => set(i, { conditions: cs.map((y, j) => (j === k ? x : y)) })}
                onMove={(by) => set(i, { conditions: move(cs, k, by) })}
                onRemove={() => set(i, { conditions: cs.filter((_, j) => j !== k) })}
              />
            ))}
            <div data-testid={`${id}-cond-add-box`}>
              <Button
                testId={`${id}-cond-add`}
                size="sm"
                variant="secondary"
                icon="plus"
                disabled={cs.length >= MAX_CONDITIONS}
                onClick={() =>
                  set(i, {
                    conditions: [...cs, { column: first, op: 'eq', value: '' }],
                  })
                }
              >
                {t('surveys.export.rows.addCondition')}
              </Button>
            </div>
          </div>
        )
      }
      case 'sort': {
        const by = r.by ?? []
        return (
          <div data-testid={`${id}-sort`} className="flex flex-col gap-2">
            {by.map((k, j) => (
              <div key={j} data-testid={`${id}-by-${j}`} className="flex flex-wrap items-end gap-2">
                <Select
                  testId={`${id}-by-${j}-column`}
                  label={t('surveys.export.rows.column')}
                  value={k.column}
                  onChange={(e) =>
                    set(i, {
                      by: by.map((y, m) => (m === j ? { ...y, column: e.target.value } : y)),
                    })
                  }
                  options={sources.map((s) => ({
                    value: s.id,
                    label: s.label,
                  }))}
                />
                <Checkbox
                  testId={`${id}-by-${j}-desc`}
                  label={t('surveys.export.rows.desc')}
                  checked={k.desc === true}
                  onChange={(e) =>
                    set(i, {
                      by: by.map((y, m) => (m === j ? { ...y, desc: e.target.checked } : y)),
                    })
                  }
                />
                <RowTools testId={`${id}-by-${j}`} i={j} n={by.length} onMove={(d) => set(i, { by: move(by, j, d) })} onRemove={() => set(i, { by: by.filter((_, m) => m !== j) })} />
              </div>
            ))}
            <div data-testid={`${id}-by-add-box`}>
              <Button testId={`${id}-by-add`} size="sm" variant="secondary" icon="plus" disabled={by.length >= MAX_SORT_KEYS} onClick={() => set(i, { by: [...by, { column: first }] })}>
                {t('surveys.export.rows.addSort')}
              </Button>
            </div>
          </div>
        )
      }
      default:
        return (
          <Input
            testId={`${id}-n`}
            type="number"
            inputMode="numeric"
            min={1}
            label={t('surveys.export.rows.sampleN')}
            value={r.n ?? ''}
            onChange={(e) =>
              set(i, {
                n: e.target.value === '' ? undefined : Number(e.target.value),
              })
            }
          />
        )
    }
  }
  return (
    <div data-testid={testId} className="flex flex-col gap-3">
      {rows.length === 0 && (
        <p data-testid={`${testId}-empty`} className="text-body-sm text-fg-muted">
          {t('surveys.export.rows.empty')}
        </p>
      )}
      {rows.map((r, i) => (
        <div key={i} data-testid={`${testId}-${i}`} className="flex flex-col gap-2 rounded-xl border border-border p-3">
          <div data-testid={`${testId}-${i}-head`} className="flex items-center justify-between gap-2">
            <span data-testid={`${testId}-${i}-name`} className="text-body-sm font-semibold">
              {i + 1}. {t(msg(`surveys.export.rowOp.${r.op}`))}
            </span>
            <RowTools testId={`${testId}-${i}`} i={i} n={rows.length} onMove={(by) => onChange(move(rows, i, by))} onRemove={() => onChange(rows.filter((_, j) => j !== i))} />
          </div>
          {body(r, i)}
        </div>
      ))}
      <div data-testid={`${testId}-new-box`} className="flex flex-wrap items-end gap-2">
        <Select
          testId={`${testId}-new`}
          label={t('surveys.export.rows.add')}
          value={adding}
          onChange={(e) => setAdding(e.target.value)}
          options={ROW_OPS.map((o) => ({
            value: o,
            label: t(msg(`surveys.export.rowOp.${o}`)),
          }))}
        />
        <Button testId={`${testId}-add`} variant="secondary" icon="plus" disabled={rows.length >= MAX_ROW_OPS} onClick={() => onChange([...rows, fresh(adding)])}>
          {t('surveys.export.rows.addStep')}
        </Button>
      </div>
    </div>
  )
}
