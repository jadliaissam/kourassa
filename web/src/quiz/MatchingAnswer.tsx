// A matching question as a student answers it (M10-T02b): each premise, then
// a native select of the responses with "—" for none. A native select works
// with touch, keyboard, screen readers and right-to-left text on every screen
// size, so there is no drag. A response already chosen for another premise is
// marked "déjà utilisée" and stays selectable (a response may go to two
// premises; only one can be right).
//
// A lazy chunk, like WordBagAnswer: the quiz screen and the professor's form
// preview import it with React.lazy.
import { useI18n } from '../i18n/i18n-context'

type MatchPart = { id: string; text: string }

interface MatchingAnswerProps {
  /** Parts: `-hint`, `-{n}` (a premise, from 0), `-{n}-premise`, `-{n}-select`. */
  testId: string
  premises: MatchPart[]
  responses: MatchPart[]
  /** The response id given to each premise id; a premise left out is unanswered. */
  value: Record<string, string>
  /** The next answer; null when every premise is cleared. */
  onChange: (value: Record<string, string> | null) => void
  disabled?: boolean
}

export default function MatchingAnswer({ testId, premises, responses, value, onChange, disabled = false }: MatchingAnswerProps) {
  const { t } = useI18n()
  const known = new Set(responses.map((r) => r.id))
  const given = (premiseId: string) => (value[premiseId] && known.has(value[premiseId]) ? value[premiseId] : '')
  const change = (premiseId: string, responseId: string) => {
    const next: Record<string, string> = {}
    for (const p of premises) {
      const v = p.id === premiseId ? responseId : given(p.id)
      if (v) next[p.id] = v
    }
    onChange(Object.keys(next).length === 0 ? null : next)
  }
  return (
    <div data-testid={testId} className="flex flex-col gap-3">
      <p data-testid={`${testId}-hint`} className="text-sm text-fg-muted">
        {t('take.matching.hint')}
      </p>
      <ol data-testid={`${testId}-list`} className="flex flex-col gap-3">
        {premises.map((p, i) => {
          const selectId = `${testId}-${i}-select`
          const mine = given(p.id)
          const elsewhere = new Set(
            premises
              .filter((o) => o.id !== p.id)
              .map((o) => given(o.id))
              .filter(Boolean),
          )
          return (
            <li key={p.id} data-testid={`${testId}-${i}`} className="flex flex-col gap-1.5 rounded-xl border border-border bg-surface p-3">
              <label data-testid={`${testId}-${i}-premise`} htmlFor={selectId} dir="auto" className="min-w-0 break-words text-base font-medium">
                {p.text}
              </label>
              <select
                id={selectId}
                data-testid={`${testId}-${i}-select`}
                dir="auto"
                value={mine}
                disabled={disabled}
                onChange={(e) => change(p.id, e.target.value)}
                className="min-h-12 w-full rounded-lg border border-border-strong bg-surface px-3 py-1.5 text-base text-fg shadow-xs transition-[border-color,box-shadow] duration-150 ease-out hover:border-fg-muted/40 focus-visible:border-ring focus-visible:shadow-glow focus-visible:outline-hidden disabled:cursor-default disabled:opacity-70 motion-reduce:transition-none"
              >
                <option data-testid={`${testId}-${i}-option-none`} value="">{t('take.matching.none')}</option>
                {responses.map((r) => (
                  <option key={r.id} data-testid={`${testId}-${i}-option-${r.id}`} value={r.id}>
                    {elsewhere.has(r.id) ? t('take.matching.used', { text: r.text }) : r.text}
                  </option>
                ))}
              </select>
            </li>
          )
        })}
      </ol>
    </div>
  )
}
