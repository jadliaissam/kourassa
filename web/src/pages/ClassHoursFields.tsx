import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Input } from '../ui/Input'
import type { ClassSettings } from '../workspace/classes-api'
import { HOURS_FIELDS, hoursText } from '../workspace/hours'
import type { HoursInputs } from '../workspace/use-hours-inputs'

/** The optional hours per type, in the create dialog and the settings form. */
export function HoursFields({ testId, value, hours, serverError, disabled = false }: {
  testId: string
  value: ClassSettings
  hours: HoursInputs
  /** A refused save's message and its field. */
  serverError: { key: MessageKey; field: keyof ClassSettings | null } | null
  disabled?: boolean
}) {
  const { t, locale } = useI18n()
  return (
    <fieldset data-testid={`${testId}-hours`} aria-describedby={`${testId}-hours-note`} className="flex flex-col gap-3">
      <legend data-testid={`${testId}-hours-legend`} className="mb-2 text-sm font-medium">
        {t('class.hours.title')}
      </legend>
      <p data-testid={`${testId}-hours-note`} id={`${testId}-hours-note`} className="text-caption text-fg-muted">
        {t('class.hours.hint')}
      </p>
      <div data-testid={`${testId}-hours-fields`} className="grid items-start gap-4 sm:grid-cols-3">
        {HOURS_FIELDS.map((f) => {
          const error = hours.error(f) ?? (serverError?.field === f ? serverError.key : undefined)
          return (
            <Input
              key={f}
              testId={`${testId}-${f.replaceAll('_', '-')}`}
              label={t(`class.field.${f}`)}
              inputMode="decimal"
              autoComplete="off"
              maxLength={12}
              disabled={disabled}
              value={hours.typed[f] ?? hoursText(value[f], locale)}
              error={error ? t(error) : undefined}
              onChange={(e) => hours.change(f, e.target.value)}
              onBlur={() => hours.blur(f)}
            />
          )
        })}
      </div>
    </fieldset>
  )
}
