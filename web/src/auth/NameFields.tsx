import { useI18n } from '../i18n/i18n-context'
import { Input } from '../ui/Input'
import type { NameErrors } from './name-errors'

interface NameFieldsProps {
  /** Prefix of the data-testids: `${testId}` (the Latin field, as before the Arabic one existed) and `${testId}-ar`. */
  testId: string
  latin: string
  arabic: string
  onLatin: (value: string) => void
  onArabic: (value: string) => void
  errors?: NameErrors
  disabled?: boolean
}

/**
 * The account holder's two names (NAMES.md decisions 1 and 3): the interface
 * language's field first (DOM order, so Tab and screen readers follow), the
 * Latin one required and the Arabic one optional. Each keeps its own text
 * direction whatever the page's.
 */
export function NameFields({ testId, latin, arabic, onLatin, onArabic, errors, disabled }: NameFieldsProps) {
  const { t, locale } = useI18n()
  const latinField = (
    <Input
      key="latin"
      testId={testId}
      label={t('names.latin')}
      hint={t('names.latinHint')}
      value={latin}
      dir="ltr"
      autoComplete="name"
      required
      maxLength={200}
      disabled={disabled}
      error={errors?.latin && t(errors.latin)}
      onChange={(e) => onLatin(e.target.value)}
    />
  )
  const arabicField = (
    <Input
      key="arabic"
      testId={`${testId}-ar`}
      label={t('names.arabic')}
      hint={t('names.arabicHint')}
      value={arabic}
      dir="rtl"
      lang="ar"
      autoComplete="off"
      maxLength={200}
      disabled={disabled}
      error={errors?.arabic && t(errors.arabic)}
      onChange={(e) => onArabic(e.target.value)}
    />
  )
  return (
    <div data-testid={`${testId}-fields`} className="flex flex-col gap-4">
      {locale === 'ar' ? [arabicField, latinField] : [latinField, arabicField]}
    </div>
  )
}
