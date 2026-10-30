import { useI18n } from '../i18n/i18n-context'
import { LanguageToggle } from '../ui/LanguageToggle'
import { ThemeToggle } from '../ui/ThemeToggle'

/** Language and theme switches; ids are `${testId}-language-*` and `${testId}-theme-*`. */
export function Preferences({ testId }: { testId: string }) {
  const { t } = useI18n()
  return (
    <div data-testid={testId} className="flex flex-wrap items-center justify-center gap-3">
      <LanguageToggle
        testId={`${testId}-language`}
        labels={{ group: t('language.group'), fr: t('language.fr'), ar: t('language.ar') }}
      />
      <ThemeToggle
        testId={`${testId}-theme`}
        labels={{ group: t('theme.group'), light: t('theme.light'), dark: t('theme.dark'), system: t('theme.system') }}
      />
    </div>
  )
}
