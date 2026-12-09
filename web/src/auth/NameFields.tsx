import { useI18n } from '../i18n/i18n-context'
import { Input } from '../ui/Input'
import type { NameErrors } from './name-errors'
import type { NameParts } from './name-parts'

interface NameFieldsProps {
  /** Prefix of the data-testids: `${testId}-first`, `-last`, `-ar-first` and `-ar-last` (and `-fields`). */
  testId: string
  value: NameParts
  onChange: (value: NameParts) => void
  errors?: NameErrors
  /** The parts were guessed from a full name: a hint asks to check them. */
  guessed?: boolean
  disabled?: boolean
}

/**
 * The account holder's four name parts (NAMES.md decisions 1 and 3, NM-T01):
 * the interface language's pair first (DOM order, so Tab and screen readers
 * follow), the Latin pair required and the Arabic pair optional (both or
 * neither). Each keeps its own text direction whatever the page's.
 */
export function NameFields({ testId, value, onChange, errors, guessed, disabled }: NameFieldsProps) {
  const { t, locale } = useI18n()
  const set = (key: keyof NameParts) => (e: { target: { value: string } }) => onChange({ ...value, [key]: e.target.value })
  const latin = (
    <div key="latin" data-testid={`${testId}-latin`} className="flex flex-col gap-4">
      <Input
        testId={`${testId}-first`}
        label={t('names.first')}
        value={value.first}
        dir="ltr"
        autoComplete="given-name"
        required
        maxLength={100}
        disabled={disabled}
        error={errors?.first && t(errors.first)}
        onChange={set('first')}
      />
      <Input
        testId={`${testId}-last`}
        label={t('names.last')}
        hint={t('names.latinHint')}
        value={value.last}
        dir="ltr"
        autoComplete="family-name"
        required
        maxLength={100}
        disabled={disabled}
        error={errors?.last && t(errors.last)}
        onChange={set('last')}
      />
    </div>
  )
  const arabic = (
    <div key="arabic" data-testid={`${testId}-arabic`} className="flex flex-col gap-4">
      <Input
        testId={`${testId}-ar-first`}
        label={t('names.firstAr')}
        value={value.firstAr}
        dir="rtl"
        lang="ar"
        autoComplete="off"
        maxLength={100}
        disabled={disabled}
        error={errors?.firstAr && t(errors.firstAr)}
        onChange={set('firstAr')}
      />
      <Input
        testId={`${testId}-ar-last`}
        label={t('names.lastAr')}
        hint={t('names.arabicHint')}
        value={value.lastAr}
        dir="rtl"
        lang="ar"
        autoComplete="off"
        maxLength={100}
        disabled={disabled}
        error={errors?.lastAr && t(errors.lastAr)}
        onChange={set('lastAr')}
      />
    </div>
  )
  return (
    <div data-testid={`${testId}-fields`} className="flex flex-col gap-4">
      {guessed && (
        <p data-testid={`${testId}-guessed`} role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
          {t('names.guessed')}
        </p>
      )}
      {locale === 'ar' ? [arabic, latin] : [latin, arabic]}
    </div>
  )
}
