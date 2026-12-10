// One question as a student answers it (SV-T04): every type, with the
// question's wording, help and refusal. Shared by the student form, the
// public form and the builder's preview (SV-T03). The answers it holds are
// described in survey-answers.ts.
import { lazy, Suspense, useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { Checkbox, Radio } from '../ui/Checkbox'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Textarea } from '../ui/Textarea'
import { shuffled } from './survey-answers'
import type { DOption, DQuestion } from './survey-form'

const Markdown = lazy(() => import('../markdown/Markdown'))

export interface FieldProps {
  q: DQuestion
  /** The test id prefix of the question. */
  id: string
  value: unknown
  onChange: (v: unknown) => void
  /** The refusal, already worded. */
  error?: string
  /** A grid's refusals by row, worded. */
  rowErrors?: Record<string, string>
  disabled?: boolean
  /** Shuffles the options the question asks to shuffle (the preview keeps the form's order). */
  shuffle?: boolean
}

const INPUT_TYPES = ['short_text', 'long_text', 'number', 'email', 'url', 'phone', 'date', 'time', 'datetime'] as const

export function QuestionField(props: FieldProps) {
  const { q, id, error } = props
  if (q.type === 'statement') {
    return (
      <div data-testid={id} dir="auto" className="text-body">
        <Suspense fallback={<p data-testid={`${id}-loading`}>{q.label}</p>}>
          <Markdown testId={`${id}-text`} source={q.label} />
        </Suspense>
      </div>
    )
  }
  const label = q.required ? `${q.label || q.key} *` : q.label || q.key || '…'
  if ((INPUT_TYPES as readonly string[]).includes(q.type) || (q.type === 'single_choice' && q.settings.display === 'dropdown' && q.settings.allow_other !== true)) {
    return (
      <div data-testid={id} className="flex min-w-0 flex-col gap-1">
        <Control {...props} label={label} />
      </div>
    )
  }
  return (
    <fieldset data-testid={id} aria-invalid={error ? true : undefined} aria-describedby={error ? `${id}-error` : undefined} className="flex min-w-0 flex-col gap-2">
      <legend data-testid={`${id}-label`} dir="auto" className="break-words text-body-sm font-semibold">
        {q.label || '…'}
        {q.required && (
          <span data-testid={`${id}-required`} aria-hidden="true" className="ms-1 text-danger-fg">
            *
          </span>
        )}
      </legend>
      {q.help && (
        <p data-testid={`${id}-help`} dir="auto" className="whitespace-pre-line text-caption text-fg-muted">
          {q.help}
        </p>
      )}
      <Control {...props} label={label} />
      {error && (
        <p data-testid={`${id}-error`} id={`${id}-error`} role="alert" className="text-caption text-danger-fg">
          {error}
        </p>
      )}
    </fieldset>
  )
}

const text = (v: unknown) => (typeof v === 'string' ? v : typeof v === 'number' ? String(v) : '')

function Control({ q, id, value, onChange, error, rowErrors, disabled, shuffle, label }: FieldProps & { label: string }) {
  const { t } = useI18n()
  // One order per visit, so the options do not move while the student answers.
  const [seed] = useState(() => Math.random())
  const st = q.settings
  const common = { testId: `${id}-input`, label, hint: q.help || undefined, error, placeholder: q.placeholder || undefined, disabled }
  const order = (opts: DOption[]) => (shuffle && st.shuffle === true ? shuffled(opts, seed) : opts)
  switch (q.type) {
    case 'short_text':
    case 'email':
    case 'url':
    case 'phone':
      return (
        <Input
          {...common}
          type={q.type === 'short_text' ? 'text' : q.type === 'email' ? 'email' : q.type === 'url' ? 'url' : 'tel'}
          dir="auto"
          autoComplete="off"
          value={text(value)}
          onChange={(e) => onChange(e.target.value)}
        />
      )
    case 'long_text':
      return <Textarea {...common} dir="auto" rows={5} value={text(value)} onChange={(e) => onChange(e.target.value)} />
    case 'number':
      return <Input {...common} type="text" inputMode={st.integer === true ? 'numeric' : 'decimal'} dir="ltr" autoComplete="off" value={text(value)} onChange={(e) => onChange(e.target.value)} />
    case 'date':
    case 'time':
    case 'datetime':
      return (
        <Input
          {...common}
          type={q.type === 'date' ? 'date' : q.type === 'time' ? 'time' : 'datetime-local'}
          min={typeof st.min === 'string' ? st.min : undefined}
          max={typeof st.max === 'string' ? st.max : undefined}
          value={text(value)}
          onChange={(e) => onChange(e.target.value)}
        />
      )
    case 'single_choice': {
      const other = value !== null && typeof value === 'object' ? (value as { other?: string }).other : undefined
      const v = typeof value === 'string' ? value : ''
      if (st.display === 'dropdown' && st.allow_other !== true) {
        return <Select {...common} value={v} onChange={(e) => onChange(e.target.value)} placeholder={t('surveys.preview.choose')} options={order(q.options).map((o) => ({ value: o.value, label: o.label || o.value }))} />
      }
      return (
        <div data-testid={`${id}-options`} className="flex flex-col gap-1.5">
          {order(q.options).map((o) => (
            <Radio key={o.uid} testId={`${id}-option-${o.value}`} name={id} value={o.value} label={o.label || o.value} disabled={disabled} checked={v === o.value} onChange={() => onChange(o.value)} />
          ))}
          {st.allow_other === true && (
            <>
              <Radio testId={`${id}-option-other`} name={id} value="" label={t('surveys.preview.other')} disabled={disabled} checked={other !== undefined} onChange={() => onChange({ other: '' })} />
              {other !== undefined && (
                <Input testId={`${id}-other`} label={t('surveys.preview.other')} dir="auto" maxLength={500} disabled={disabled} value={other} onChange={(e) => onChange({ other: e.target.value })} />
              )}
            </>
          )}
        </div>
      )
    }
    case 'multiple_choice': {
      const obj = value !== null && typeof value === 'object' && !Array.isArray(value) ? (value as { values?: string[]; other?: string }) : undefined
      const picked = Array.isArray(value) ? (value as string[]) : (obj?.values ?? [])
      const other = obj?.other
      const put = (values: string[], o: string | undefined) => onChange(st.allow_other === true ? { values, ...(o === undefined ? {} : { other: o }) } : values)
      const exclusive = new Set(q.options.filter((x) => x.exclusive).map((x) => x.value))
      return (
        <div data-testid={`${id}-options`} className="flex flex-col gap-1.5">
          {order(q.options).map((o) => (
            <Checkbox
              key={o.uid}
              testId={`${id}-option-${o.value}`}
              label={o.label || o.value}
              disabled={disabled}
              checked={picked.includes(o.value)}
              onChange={(e) => {
                // An exclusive option clears the others (and "other"); any other clears the exclusive ones.
                if (!e.target.checked) return put(picked.filter((x) => x !== o.value), other)
                if (o.exclusive) return put([o.value], undefined)
                put([...picked.filter((x) => !exclusive.has(x)), o.value], other)
              }}
            />
          ))}
          {st.allow_other === true && (
            <>
              <Checkbox
                testId={`${id}-option-other`}
                label={t('surveys.preview.other')}
                disabled={disabled}
                checked={other !== undefined}
                onChange={(e) => (e.target.checked ? put(picked.filter((x) => !exclusive.has(x)), '') : put(picked, undefined))}
              />
              {other !== undefined && <Input testId={`${id}-other`} label={t('surveys.preview.other')} dir="auto" maxLength={500} disabled={disabled} value={other} onChange={(e) => put(picked, e.target.value)} />}
            </>
          )}
        </div>
      )
    }
    case 'yes_no':
      return (
        <div data-testid={`${id}-options`} className="flex flex-wrap gap-4">
          <Radio testId={`${id}-yes`} name={id} value="yes" label={t('surveys.preview.yes')} disabled={disabled} checked={value === true} onChange={() => onChange(true)} />
          <Radio testId={`${id}-no`} name={id} value="no" label={t('surveys.preview.no')} disabled={disabled} checked={value === false} onChange={() => onChange(false)} />
        </div>
      )
    case 'rating': {
      const min = Number(st.min ?? 1)
      const max = Number(st.max ?? 5)
      const v = typeof value === 'number' ? value : -1
      const stars = (st.display ?? 'stars') === 'stars'
      return (
        <div data-testid={`${id}-scale`} className="flex flex-col gap-1.5">
          <div data-testid={`${id}-scale-buttons`} role="group" aria-label={q.label} className="flex flex-wrap gap-1.5">
            {Array.from({ length: Math.max(max - min + 1, 0) }, (_, i) => min + i).map((n) => (
              <button
                key={n}
                type="button"
                data-testid={`${id}-rate-${n}`}
                aria-pressed={v === n}
                aria-label={String(n)}
                disabled={disabled}
                onClick={() => onChange(n)}
                className={`min-h-11 min-w-11 rounded-xl border px-2 text-body font-semibold ${v === n || (stars && v >= n) ? 'border-accent bg-accent-subtle text-accent' : 'border-border text-fg-secondary'}`}
              >
                {stars ? '★' : n}
              </button>
            ))}
          </div>
          {Boolean(st.min_label || st.max_label) && (
            <p data-testid={`${id}-ends`} dir="auto" className="flex justify-between gap-3 text-caption text-fg-muted">
              <span data-testid={`${id}-end-min`}>{String(st.min_label ?? '')}</span>
              <span data-testid={`${id}-end-max`}>{String(st.max_label ?? '')}</span>
            </p>
          )}
        </div>
      )
    }
    case 'slider': {
      const min = Number(st.min ?? 0)
      const max = Number(st.max ?? 100)
      const given = typeof value === 'number'
      return (
        <div data-testid={`${id}-scale`} className="flex flex-col gap-1.5">
          <input
            data-testid={`${id}-range`}
            type="range"
            aria-label={q.label}
            min={min}
            max={max}
            step={Number(st.step ?? 1)}
            disabled={disabled}
            value={given ? value : min}
            onChange={(e) => onChange(Number(e.target.value))}
            onPointerDown={(e) => {
              // A tap on the track answers even at the starting value.
              if (!given) onChange(Number((e.currentTarget as HTMLInputElement).value))
            }}
            className="h-11 w-full accent-brand"
          />
          <p data-testid={`${id}-ends`} dir="auto" className="flex justify-between gap-3 text-caption text-fg-muted">
            <span data-testid={`${id}-end-min`}>{String(st.min_label ?? min)}</span>
            <output data-testid={`${id}-value`} className="font-semibold tabular-nums text-fg">
              {given ? value : '–'}
            </output>
            <span data-testid={`${id}-end-max`}>{String(st.max_label ?? max)}</span>
          </p>
        </div>
      )
    }
    case 'likert': {
      const grid = (value && typeof value === 'object' ? value : {}) as Record<string, string>
      return (
        <div data-testid={`${id}-grid-scroll`} className="overflow-x-auto">
          <table data-testid={`${id}-grid`} className="w-full text-body-sm">
            <thead data-testid={`${id}-grid-head`}>
              <tr data-testid={`${id}-grid-head-row`}>
                <th data-testid={`${id}-grid-corner`} scope="col" className="text-start">
                  <span className="sr-only" data-testid={`${id}-grid-corner-text`}>
                    {q.label}
                  </span>
                </th>
                {q.options.map((c) => (
                  <th key={c.uid} data-testid={`${id}-col-${c.value}`} scope="col" dir="auto" className="px-2 py-1 text-center font-medium">
                    {c.label || c.value}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody data-testid={`${id}-grid-body`}>
              {order(q.rows).map((r) => (
                <tr key={r.uid} data-testid={`${id}-row-${r.value}`} aria-invalid={rowErrors?.[r.value] ? true : undefined}>
                  <th data-testid={`${id}-row-${r.value}-label`} scope="row" dir="auto" className="py-1 pe-2 text-start font-normal">
                    {r.label || r.value}
                    {rowErrors?.[r.value] && (
                      <span data-testid={`${id}-row-${r.value}-error`} role="alert" className="block text-caption text-danger-fg">
                        {rowErrors[r.value]}
                      </span>
                    )}
                  </th>
                  {q.options.map((c) => (
                    <td key={c.uid} data-testid={`${id}-row-${r.value}-${c.value}-cell`} className="px-2 py-1 text-center">
                      <input
                        data-testid={`${id}-row-${r.value}-${c.value}`}
                        type="radio"
                        name={`${id}-${r.value}`}
                        aria-label={`${r.label || r.value}: ${c.label || c.value}`}
                        disabled={disabled}
                        checked={grid[r.value] === c.value}
                        onChange={() => onChange({ ...grid, [r.value]: c.value })}
                        className="size-5 accent-brand"
                      />
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )
    }
    case 'ranking': {
      const given = Array.isArray(value)
      const base = given ? (value as string[]) : order(q.options).map((o) => o.value)
      const byValue = new Map(q.options.map((o) => [o.value, o]))
      const move = (i: number, d: -1 | 1) => {
        const next = [...base]
        const j = i + d
        if (j < 0 || j >= next.length) return
        ;[next[i], next[j]] = [next[j]!, next[i]!]
        onChange(next)
      }
      return (
        <div data-testid={`${id}-ranking-box`} className="flex flex-col gap-1.5">
          <ol data-testid={`${id}-ranking`} className="flex flex-col gap-1.5">
            {base.map((v, i) => (
              <li key={v} data-testid={`${id}-rank-${v}`} className="flex items-center gap-2 rounded-xl border border-border px-3 py-1.5">
                <span data-testid={`${id}-rank-${v}-n`} className="w-5 text-caption font-semibold tabular-nums text-fg-muted">
                  {i + 1}
                </span>
                <span data-testid={`${id}-rank-${v}-label`} dir="auto" className="min-w-0 flex-1 break-words">
                  {byValue.get(v)?.label || v}
                </span>
                <IconButton testId={`${id}-rank-${v}-up`} label={t('surveys.builder.moveUp')} icon="chevronUp" size="sm" disabled={disabled || i === 0} onClick={() => move(i, -1)} />
                <IconButton testId={`${id}-rank-${v}-down`} label={t('surveys.builder.moveDown')} icon="chevronDown" size="sm" disabled={disabled || i === base.length - 1} onClick={() => move(i, 1)} />
              </li>
            ))}
          </ol>
          {!given && (
            <button type="button" data-testid={`${id}-rank-keep`} disabled={disabled} onClick={() => onChange(base)} className="min-h-11 self-start text-body-sm font-medium text-accent">
              {t('surveys.form.keepOrder')}
            </button>
          )}
        </div>
      )
    }
    default:
      return null
  }
}
