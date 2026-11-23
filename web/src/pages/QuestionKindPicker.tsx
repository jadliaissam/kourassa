// The question editor's type picker (UX7-T03, QuestionEditor "1. Type de
// question", MQuestionEditor's chip row): the kinds as icon cards on a
// desktop, as a scrolling row of chips on a phone. Native radios underneath
// (arrow keys, one tab stop); the choice is made on a new question only.
import { useI18n } from '../i18n/i18n-context'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { QUESTION_KINDS, type QuestionKind } from '../workspace/questions-api'
import { KIND_ICON, KIND_TONE, TILE_TONE } from './question-kind-ui'

export function QuestionKindPicker({ value, onChange, phone }: { value: QuestionKind; onChange: (kind: QuestionKind) => void; phone: boolean }) {
  const { t } = useI18n()
  return (
    <fieldset data-testid="question-kind" className="m-0 min-w-0 border-0 p-0">
      <legend data-testid="question-kind-legend" className="sr-only">
        {t('questions.field.kind')}
      </legend>
      <div
        data-testid="question-kind-options"
        className={cn(phone ? 'flex gap-1.5 overflow-x-auto px-4 py-2.5' : 'grid grid-cols-[repeat(auto-fill,minmax(8.75rem,1fr))] gap-2.5')}
      >
        {QUESTION_KINDS.map((k) => {
          const checked = value === k
          const tone = TILE_TONE[KIND_TONE[k]]
          return (
            <label
              key={k}
              data-testid={`question-kind-${k}-option`}
              className={cn(
                'relative flex cursor-pointer border bg-surface transition-[border-color] duration-150 ease-out hover:border-border-strong has-checked:border-2 has-checked:border-accent has-focus-visible:shadow-glow motion-reduce:transition-none',
                phone
                  ? 'h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 has-checked:px-[calc(0.75rem-1px)]'
                  : 'flex-col items-start gap-2 rounded-xl p-3 has-checked:bg-accent-subtle/30 has-checked:p-[calc(0.75rem-1px)]',
                'border-border',
              )}
            >
              <input
                data-testid={`question-kind-${k}`}
                type="radio"
                name="question-kind"
                value={k}
                checked={checked}
                onChange={() => onChange(k)}
                className="peer sr-only"
              />
              {phone ? (
                <span data-testid={`question-kind-${k}-tile`} aria-hidden="true" className={cn('flex', tone.split(' ').find((c) => c.startsWith('text-')))}>
                  <Icon testId={`question-kind-${k}-icon`} name={KIND_ICON[k]} size={15} />
                </span>
              ) : (
                <span data-testid={`question-kind-${k}-tile`} aria-hidden="true" className={cn('flex size-8 items-center justify-center rounded-md', tone)}>
                  <Icon testId={`question-kind-${k}-icon`} name={KIND_ICON[k]} size={17} />
                </span>
              )}
              <span data-testid={`question-kind-${k}-title`} className="text-body-sm font-semibold text-fg">
                {t(`questions.kind.${k}`)}
              </span>
              {!phone && (
                <span data-testid={`question-kind-${k}-description`} className="text-caption leading-snug text-fg-muted">
                  {t(`qeditor.kindHint.${k}`)}
                </span>
              )}
              {checked && !phone && (
                <span
                  data-testid={`question-kind-${k}-check`}
                  aria-hidden="true"
                  className="absolute end-2 top-2 flex size-5 items-center justify-center rounded-full bg-accent text-brand-fg"
                >
                  <Icon testId={`question-kind-${k}-check-icon`} name="check" size={12} />
                </span>
              )}
            </label>
          )
        })}
      </div>
    </fieldset>
  )
}
