// The button that opens and closes a compact row's details.
import { Icon } from '../../ui/Icon'

export function ExpandButton({ testId, open, label, onToggle }: { testId: string; open: boolean; label: string; onToggle: () => void }) {
  return (
    <button
      type="button"
      data-testid={testId}
      aria-expanded={open}
      onClick={onToggle}
      className="inline-flex min-h-11 items-center gap-1 rounded-sm text-caption font-medium text-link hover:text-link-hover md:min-h-7"
    >
      <Icon testId={`${testId}-icon`} name={open ? 'chevronUp' : 'chevronDown'} size={14} className="shrink-0" />
      {label}
    </button>
  )
}
