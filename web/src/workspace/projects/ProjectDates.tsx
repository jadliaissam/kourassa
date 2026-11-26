import { useFormat } from '../../i18n/time-zone'

export function ProjectDates({ testId, startsOn, endsOn }: { testId: string; startsOn: string | null; endsOn: string | null }) {
  const fmt = useFormat()
  if (!startsOn && !endsOn) return null
  const text =
    startsOn && endsOn
      ? `${fmt.date(startsOn, 'medium')} – ${fmt.date(endsOn, 'medium')}`
      : startsOn
        ? fmt.date(startsOn, 'medium')
        : fmt.date(endsOn!, 'medium')
  return (
    <span data-testid={testId} className="whitespace-nowrap tabular-nums">
      {text}
    </span>
  )
}
