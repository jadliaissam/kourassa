import { useI18n } from '../i18n/i18n-context'
import { personName } from '../i18n/person-name'

interface PersonNameProps {
  /** The Latin-script name (the shown name already, when the server picked it). */
  name: string
  /** The Arabic-script name, when the payload carries both: the Arabic interface shows it. */
  nameAr?: string | null
  testId: string
  className?: string
}

/**
 * A person's name in a <bdi>, so a Latin name inside Arabic text (and the
 * reverse) keeps its own order and does not reorder the words around it.
 */
export function PersonName({ name, nameAr, testId, className }: PersonNameProps) {
  const { locale } = useI18n()
  return (
    <bdi data-testid={testId} className={className}>
      {personName(locale, name, nameAr)}
    </bdi>
  )
}
