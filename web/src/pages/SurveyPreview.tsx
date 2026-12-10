// "Preview as a student" (SV-T03): the form as it stands in the builder
// (saved or not), page by page, with its rules at work. Nothing is sent or
// saved. The real student form is SV-T04; this one mirrors its structure so
// the professor can check the wording, the order and the logic.
import { lazy, Suspense, useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Checkbox, Radio } from '../ui/Checkbox'
import { Dialog } from '../ui/Dialog'
import { IconButton } from '../ui/IconButton'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Textarea } from '../ui/Textarea'
import type { QuestionType } from '../workspace/surveys-api'
import { allQuestions, shown, type DForm, type DQuestion } from './survey-form'

const Markdown = lazy(() => import('../markdown/Markdown'))

type Answers = Record<string, unknown>

interface Props {
  form: DForm
  title: string
  anonymous: boolean
  publicAccess: boolean
  onClose: () => void
}

export function SurveyPreview({ form, title, anonymous, publicAccess, onClose }: Props) {
  const { t } = useI18n()
  const [answers, setAnswers] = useState<Answers>({})
  const [page, setPage] = useState(0)
  const types: Record<string, QuestionType> = Object.fromEntries(allQuestions(form).map((q) => [q.key, q.type]))
  // The pages a student would see: a page hidden by its rule is skipped.
  const visible = form.pages.map((p, i) => ({ p, i })).filter(({ p }) => shown(p.logic, answers, types))
  const at = Math.min(page, Math.max(visible.length - 1, 0))
  const current = visible[at]
  const set = (key: string, value: unknown) => setAnswers((a) => ({ ...a, [key]: value }))
  return (
    <Dialog
      testId="survey-preview"
      open
      onClose={onClose}
      size="2xl"
      icon="eye"
      title={t('surveys.preview.title')}
      description={t('surveys.preview.hint')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="survey-preview-prev" variant="ghost" disabled={at === 0} onClick={() => setPage(at - 1)}>
            {t('surveys.preview.prev')}
          </Button>
          <span data-testid="survey-preview-step" className="text-body-sm text-fg-muted tabular-nums">
            {t('surveys.preview.step', { page: at + 1, total: Math.max(visible.length, 1) })}
          </span>
          {at < visible.length - 1 ? (
            <Button testId="survey-preview-next" onClick={() => setPage(at + 1)}>
              {t('surveys.preview.next')}
            </Button>
          ) : (
            <Button testId="survey-preview-done" onClick={onClose}>
              {t('surveys.preview.done')}
            </Button>
          )}
        </>
      }
    >
      <div data-testid="survey-preview-content" className="flex flex-col gap-4">
        <h3 data-testid="survey-preview-survey" dir="auto" className="break-words text-title-2">
          {title}
        </h3>
        {(anonymous || publicAccess) && (
          <InfoBanner testId="survey-preview-anonymous" tone="info" live="none">
            {publicAccess ? t('surveys.preview.anonymousPublic') : t('surveys.preview.anonymous')}
          </InfoBanner>
        )}
        {!current ? (
          <p data-testid="survey-preview-empty" className="text-body-sm text-fg-muted">
            {t('surveys.preview.empty')}
          </p>
        ) : (
          <section data-testid={`survey-preview-page-${current.i}`} className="flex flex-col gap-4">
            {current.p.title && (
              <h4 data-testid="survey-preview-page-title" dir="auto" className="break-words text-body font-semibold">
                {current.p.title}
              </h4>
            )}
            {current.p.description && (
              <p data-testid="survey-preview-page-description" dir="auto" className="whitespace-pre-line break-words text-body-sm text-fg-secondary">
                {current.p.description}
              </p>
            )}
            {current.p.questions
              .filter((q) => shown(q.logic, answers, types))
              .map((q) => (
                <PreviewQuestion key={q.uid} q={q} value={answers[q.key]} onChange={(v) => set(q.key, v)} />
              ))}
          </section>
        )}
      </div>
    </Dialog>
  )
}

function PreviewQuestion({ q, value, onChange }: { q: DQuestion; value: unknown; onChange: (v: unknown) => void }) {
  const id = `survey-preview-q-${q.key || q.uid}`
  if (q.type === 'statement') {
    return (
      <div data-testid={id} dir="auto" className="text-body">
        <Suspense fallback={<p data-testid={`${id}-loading`}>{q.label}</p>}>
          <Markdown testId={`${id}-text`} source={q.label} />
        </Suspense>
      </div>
    )
  }
  return (
    <fieldset data-testid={id} className="flex min-w-0 flex-col gap-2">
      <legend data-testid={`${id}-label`} dir="auto" className="break-words text-body font-medium">
        {q.label || '…'}
        {q.required && (
          <span data-testid={`${id}-required`} aria-hidden="true" className="ms-1 text-danger-fg">
            *
          </span>
        )}
      </legend>
      {q.help && (
        <p data-testid={`${id}-help`} dir="auto" className="text-caption text-fg-muted">
          {q.help}
        </p>
      )}
      <Control q={q} id={id} value={value} onChange={onChange} />
    </fieldset>
  )
}

const num = (v: unknown) => (v === undefined || v === '' ? '' : String(v))

function Control({ q, id, value, onChange }: { q: DQuestion; id: string; value: unknown; onChange: (v: unknown) => void }) {
  const { t } = useI18n()
  const st = q.settings
  const common = { testId: `${id}-input`, label: q.label || q.key || '…', placeholder: q.placeholder || undefined }
  switch (q.type) {
    case 'short_text':
    case 'email':
    case 'url':
    case 'phone':
      return <Input {...common} type={q.type === 'short_text' ? 'text' : q.type === 'email' ? 'email' : q.type === 'url' ? 'url' : 'tel'} dir="auto" value={String(value ?? q.default_value ?? '')} onChange={(e) => onChange(e.target.value)} />
    case 'long_text':
      return <Textarea {...common} dir="auto" rows={4} value={String(value ?? q.default_value ?? '')} onChange={(e) => onChange(e.target.value)} />
    case 'number':
      return <Input {...common} type="number" min={st.min as number | undefined} max={st.max as number | undefined} step={(st.step as number | undefined) ?? (st.integer ? 1 : 'any')} value={num(value ?? q.default_value)} onChange={(e) => onChange(e.target.value === '' ? '' : Number(e.target.value))} />
    case 'date':
    case 'time':
    case 'datetime':
      return <Input {...common} type={q.type === 'date' ? 'date' : q.type === 'time' ? 'time' : 'datetime-local'} min={st.min as string | undefined} max={st.max as string | undefined} value={String(value ?? q.default_value ?? '')} onChange={(e) => onChange(e.target.value)} />
    case 'single_choice': {
      const v = String(value ?? q.default_value ?? '')
      if (st.display === 'dropdown') {
        return <Select {...common} value={v} onChange={(e) => onChange(e.target.value)} placeholder={t('surveys.preview.choose')} options={q.options.map((o) => ({ value: o.value, label: o.label || o.value }))} />
      }
      return (
        <div data-testid={`${id}-options`} className="flex flex-col gap-1.5">
          {q.options.map((o) => (
            <Radio key={o.uid} testId={`${id}-option-${o.value}`} name={id} value={o.value} label={o.label || o.value} checked={v === o.value} onChange={() => onChange(o.value)} />
          ))}
          {st.allow_other === true && (
            <Radio testId={`${id}-option-other`} name={id} value="__other" label={t('surveys.preview.other')} checked={v === '__other'} onChange={() => onChange('__other')} />
          )}
        </div>
      )
    }
    case 'multiple_choice': {
      const picked = Array.isArray(value) ? (value as string[]) : []
      return (
        <div data-testid={`${id}-options`} className="flex flex-col gap-1.5">
          {q.options.map((o) => (
            <Checkbox
              key={o.uid}
              testId={`${id}-option-${o.value}`}
              label={o.label || o.value}
              checked={picked.includes(o.value)}
              onChange={(e) => {
                // An exclusive option clears the others; any other clears the exclusive ones.
                const exclusive = new Set(q.options.filter((x) => x.exclusive).map((x) => x.value))
                if (!e.target.checked) return onChange(picked.filter((x) => x !== o.value))
                onChange(o.exclusive ? [o.value] : [...picked.filter((x) => !exclusive.has(x)), o.value])
              }}
            />
          ))}
        </div>
      )
    }
    case 'yes_no': {
      const v = value === undefined ? q.default_value : value === true ? 'yes' : 'no'
      return (
        <div data-testid={`${id}-options`} className="flex flex-wrap gap-4">
          <Radio testId={`${id}-yes`} name={id} value="yes" label={t('surveys.preview.yes')} checked={v === 'yes'} onChange={() => onChange(true)} />
          <Radio testId={`${id}-no`} name={id} value="no" label={t('surveys.preview.no')} checked={v === 'no'} onChange={() => onChange(false)} />
        </div>
      )
    }
    case 'rating': {
      const min = Number(st.min ?? 1)
      const max = Number(st.max ?? 5)
      const v = Number(value ?? q.default_value ?? -1)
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
      const v = Number(value ?? q.default_value ?? min)
      return (
        <div data-testid={`${id}-scale`} className="flex flex-col gap-1.5">
          <input data-testid={`${id}-range`} type="range" aria-label={q.label} min={min} max={max} step={Number(st.step ?? 1)} value={v} onChange={(e) => onChange(Number(e.target.value))} className="w-full accent-brand" />
          <p data-testid={`${id}-ends`} dir="auto" className="flex justify-between gap-3 text-caption text-fg-muted">
            <span data-testid={`${id}-end-min`}>{String(st.min_label ?? min)}</span>
            <output data-testid={`${id}-value`} className="font-semibold tabular-nums text-fg">
              {v}
            </output>
            <span data-testid={`${id}-end-max`}>{String(st.max_label ?? max)}</span>
          </p>
        </div>
      )
    }
    case 'likert': {
      const grid = (value ?? {}) as Record<string, string>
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
              {q.rows.map((r) => (
                <tr key={r.uid} data-testid={`${id}-row-${r.value}`}>
                  <th data-testid={`${id}-row-${r.value}-label`} scope="row" dir="auto" className="py-1 pe-2 text-start font-normal">
                    {r.label || r.value}
                  </th>
                  {q.options.map((c) => (
                    <td key={c.uid} data-testid={`${id}-row-${r.value}-${c.value}-cell`} className="px-2 py-1 text-center">
                      <input
                        data-testid={`${id}-row-${r.value}-${c.value}`}
                        type="radio"
                        name={`${id}-${r.value}`}
                        aria-label={`${r.label || r.value}: ${c.label || c.value}`}
                        checked={grid[r.value] === c.value}
                        onChange={() => onChange({ ...grid, [r.value]: c.value })}
                        className="size-4.5 accent-brand"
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
      const order = Array.isArray(value) ? (value as string[]) : q.options.map((o) => o.value)
      const byValue = new Map(q.options.map((o) => [o.value, o]))
      const move = (i: number, d: -1 | 1) => {
        const next = [...order]
        const j = i + d
        if (j < 0 || j >= next.length) return
        ;[next[i], next[j]] = [next[j]!, next[i]!]
        onChange(next)
      }
      return (
        <ol data-testid={`${id}-ranking`} className="flex flex-col gap-1.5">
          {order.map((v, i) => (
            <li key={v} data-testid={`${id}-rank-${v}`} className="flex items-center gap-2 rounded-xl border border-border px-3 py-1.5">
              <span data-testid={`${id}-rank-${v}-n`} className="w-5 text-caption font-semibold tabular-nums text-fg-muted">
                {i + 1}
              </span>
              <span data-testid={`${id}-rank-${v}-label`} dir="auto" className="min-w-0 flex-1 break-words">
                {byValue.get(v)?.label || v}
              </span>
              <IconButton testId={`${id}-rank-${v}-up`} label={t('surveys.builder.moveUp')} icon="chevronUp" size="sm" disabled={i === 0} onClick={() => move(i, -1)} />
              <IconButton testId={`${id}-rank-${v}-down`} label={t('surveys.builder.moveDown')} icon="chevronDown" size="sm" disabled={i === order.length - 1} onClick={() => move(i, 1)} />
            </li>
          ))}
        </ol>
      )
    }
    default:
      return null
  }
}
