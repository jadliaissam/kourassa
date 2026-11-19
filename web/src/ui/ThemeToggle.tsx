import { useThemePref, type ThemePref } from '../theme'
import { Button } from './Button'
import { Icon, type IconName } from './Icon'

const OPTIONS: { pref: ThemePref; icon: IconName }[] = [
  { pref: 'light', icon: 'sun' },
  { pref: 'dark', icon: 'moon' },
  { pref: 'system', icon: 'monitor' },
]

interface ThemeToggleProps {
  /** data-testid of the group; buttons are `${testId}-light|dark|system`. */
  testId: string
  /** Accessible names (the app passes translated strings). */
  labels: { group: string } & Record<ThemePref, string>
}

/** Light / dark / system switch; the choice is stored in this browser and applied at once. */
export function ThemeToggle({ testId, labels }: ThemeToggleProps) {
  const [pref, setPref] = useThemePref()
  return (
    <div
      data-testid={testId}
      role="group"
      aria-label={labels.group}
      className="inline-flex rounded-xl border border-border bg-surface p-0.5 shadow-xs"
    >
      {OPTIONS.map((o) => (
        <Button
          key={o.pref}
          testId={`${testId}-${o.pref}`}
          variant={pref === o.pref ? 'secondary' : 'ghost'}
          size="icon"
          className="size-8 rounded-lg pointer-coarse:size-12"
          aria-label={labels[o.pref]}
          aria-pressed={pref === o.pref}
          onClick={() => setPref(o.pref)}
        >
          <Icon testId={`${testId}-${o.pref}-icon`} name={o.icon}
            // The chosen icon pops when it becomes active.
            className={pref === o.pref ? 'size-4 animate-pop-in motion-reduce:animate-none' : 'size-4'}
          />
        </Button>
      ))}
    </div>
  )
}
