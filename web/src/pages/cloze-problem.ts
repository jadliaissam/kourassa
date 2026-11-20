// What the cloze form says about a prompt (M10-T03b), shared by the form's
// summary and its save error.
import type { TranslateFn } from '../i18n/translate'
import type { ClozeProblem } from '../workspace/cloze'

/** The syntax, shown as typed (passed as parameters: a brace is also the syntax of a message's placeholder). */
export const EXAMPLE_TYPED = '{{Rabat|الرباط}}'
export const EXAMPLE_LIST = '{{Rabat|~Fès|~Tanger}}'
export const OPEN = '{{'
export const ESCAPED = '\\{\\{'

/** What the server would refuse in a cloze prompt, said for the professor; null when it is fine. */
export function clozeProblemText(t: TranslateFn, problem: ClozeProblem | null): string | null {
  if (!problem) return null
  switch (problem.code) {
    case 'none':
      return t('questions.cloze.none', { example: '{{Rabat}}' })
    case 'unclosed':
      return t('questions.cloze.unclosed', { open: OPEN, close: '}}', near: problem.near })
    case 'tooMany':
      return t('questions.cloze.problem.tooMany')
    default:
      return t('questions.cloze.badBlank', { n: problem.n, reason: t(`questions.cloze.problem.${problem.code}`) })
  }
}

