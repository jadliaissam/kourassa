/**
 * The text alternative of a chart (UX0-T07): its title and one line per
 * value in a visually hidden list, so a screen reader reads the numbers the
 * bars draw. The drawing itself is aria-hidden.
 */
export function ChartData({ testId, label, lines }: { testId: string; label: string; lines: { key: string; text: string }[] }) {
  return (
    <div data-testid={testId} className="sr-only">
      <p data-testid={`${testId}-label`}>{label}</p>
      <ul data-testid={`${testId}-list`}>
        {lines.map((l) => (
          <li key={l.key} data-testid={`${testId}-${l.key}`}>
            {l.text}
          </li>
        ))}
      </ul>
    </div>
  )
}
