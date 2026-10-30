import { useI18n } from '../i18n/i18n-context'
import { LOCALES, type Locale } from '../i18n/messages'
import { Button } from './Button'

interface LanguageToggleProps {
  /** data-testid of the group; buttons are `${testId}-fr|ar`. */
  testId: string
  /** Group name and each language's own name (the app passes translated strings). */
  labels: { group: string } & Record<Locale, string>
}

/** Français / العربية switch; the choice is saved in a cookie and applied at once (lang, dir, font). */
export function LanguageToggle({ testId, labels }: LanguageToggleProps) {
  const { locale, setLocale } = useI18n()
  return (
    <div
      data-testid={testId}
      role="group"
      aria-label={labels.group}
      className="inline-flex rounded-xl border border-border bg-surface p-0.5 shadow-xs"
    >
      {LOCALES.map((l) => (
        <Button
          key={l}
          testId={`${testId}-${l}`}
          variant={locale === l ? 'secondary' : 'ghost'}
          size="sm"
          // Each name is written in its own language and script.
          lang={l}
          aria-pressed={locale === l}
          onClick={() => setLocale(l)}
        >
          {labels[l]}
        </Button>
      ))}
    </div>
  )
}
