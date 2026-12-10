// The wording of a survey screen depends on its scope: a class's surveys are
// "polls" (fr) and the professor-level ones "sondages" (docs/plans/SURVEYS-GLOBAL.md §4,
// Naming). The class text lives under `surveys.*`; a global variant, when the
// wording differs, lives under `gsurveys.*` (same key after the prefix).
import { useI18n } from '../i18n/i18n-context'
import { dictionaries, type MessageKey } from '../i18n/messages'
import type { TranslateFn } from '../i18n/translate'
import type { SurveyScope } from '../workspace/surveys-api'

/** The key to read for a scope: the `gsurveys.*` variant for global surveys when it exists. */
export function scopedKey(scope: SurveyScope, key: MessageKey): MessageKey {
  if (scope.kind !== 'global' || !key.startsWith('surveys.')) return key
  const g = `g${key}`
  return g in dictionaries.fr ? (g as MessageKey) : key
}

/** `t()` that picks the scope's wording. */
export function useSurveyT(scope: SurveyScope): TranslateFn {
  const { t } = useI18n()
  return (key, params) => t(scopedKey(scope, key), params)
}
