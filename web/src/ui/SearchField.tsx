import { useRef, type ComponentProps, type KeyboardEvent } from 'react'
import { cn } from './cn'
import { Icon } from './Icon'
import { IconButton } from './IconButton'
import { Kbd } from './Kbd'

/**
 * The artboards' search fields (UX0-T04): a 16px search icon, 13px text and
 * no visible label (the accessible name is `label`).
 * - `filled` (default): `surface-muted`, no border (the header, toolbars).
 * - `bordered`: white with a 1px border (inside panels: Students, Classes).
 * Heights 36 (`sm`, r10), 38 (`md`, r10) and 40 (`lg`, r11); `pill` rounds
 * it fully (the discussion search). `shortcut` draws the header's "⌘K" key
 * hint; `clearLabel` adds a clear button while there is text (Escape clears
 * too, unless `onKeyDown` already handled the key). Keyboard focus draws the accent halo around the whole field.
 */
interface SearchFieldProps extends Omit<ComponentProps<'input'>, 'data-testid' | 'type' | 'size' | 'value' | 'onChange' | 'aria-label'> {
  /** data-testid of the <input>; parts are `${testId}-field`, `-icon`, `-shortcut`, `-clear`. */
  testId: string
  /** The accessible name ("Rechercher"). */
  label: string
  value: string
  onChange: (value: string) => void
  variant?: 'filled' | 'bordered'
  size?: 'sm' | 'md' | 'lg'
  pill?: boolean
  /** The key hint at the end ("⌘K"); decorative: the caller binds the shortcut and sets aria-keyshortcuts. */
  shortcut?: string
  /** The clear button's accessible name; without it there is no clear button. */
  clearLabel?: string
}

const SIZES = {
  sm: 'min-h-9 rounded-md',
  md: 'min-h-9.5 rounded-md',
  lg: 'min-h-10 rounded-control',
} as const

export function SearchField({
  testId,
  label,
  value,
  onChange,
  variant = 'filled',
  size = 'sm',
  pill = false,
  shortcut,
  clearLabel,
  className,
  onKeyDown,
  ...rest
}: SearchFieldProps) {
  const input = useRef<HTMLInputElement>(null)
  const clear = () => {
    onChange('')
    input.current?.focus()
  }
  return (
    <div
      data-testid={`${testId}-field`}
      className={cn(
        'flex items-center gap-2 ps-3 pe-1.5 text-fg-muted transition-[background-color,border-color,box-shadow] duration-150 ease-out focus-within:shadow-glow motion-reduce:transition-none',
        SIZES[size],
        pill && 'rounded-pill',
        variant === 'filled' ? 'bg-surface-muted focus-within:bg-surface' : 'border border-border-input bg-surface hover:border-border-strong focus-within:border-ring',
        !clearLabel && !shortcut && 'pe-3',
        className,
      )}
    >
      <Icon testId={`${testId}-icon`} name="search" size={16} />
      <input
        {...rest}
        ref={input}
        data-testid={testId}
        type="search"
        aria-label={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e: KeyboardEvent<HTMLInputElement>) => {
          onKeyDown?.(e)
          // A caller that used the key (closing a popover with it) keeps the text.
          if (e.key === 'Escape' && clearLabel && value && !e.defaultPrevented) {
            e.preventDefault()
            onChange('')
          }
        }}
        className={cn(
          'min-w-0 flex-1 bg-transparent px-0.5 py-1 text-body-sm text-fg outline-hidden placeholder:text-fg-muted max-sm:text-base',
          clearLabel && '[&::-webkit-search-cancel-button]:appearance-none',
        )}
      />
      {clearLabel && value && <IconButton testId={`${testId}-clear`} label={clearLabel} icon="close" size="xs" tone="muted" onClick={clear} />}
      {shortcut && !value && (
        <Kbd testId={`${testId}-shortcut`} decorative className="me-1.5">
          {shortcut}
        </Kbd>
      )}
    </div>
  )
}
