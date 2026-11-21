import { useState, type ChangeEvent } from 'react'
import { cn } from './cn'

/** The control's aria-describedby: the caller's ids, then the error (or the hint), then the counter. */
export function describedBy(id: string, prop: string | undefined, hint?: string, error?: string, counter?: string): string | undefined {
  return [prop, error ? `${id}-error` : hint ? `${id}-hint` : undefined, counter !== undefined ? `${id}-counter` : undefined].filter(Boolean).join(' ') || undefined
}

/**
 * The look of a text control (Input, Select, Textarea): white, 1px border,
 * r11; the accent line and halo on keyboard focus; red when invalid. On
 * phones the text is 16px so iOS does not zoom on focus (M8-T08).
 */
export function controlClasses(error: string | undefined, className?: string): string {
  return cn(
    'w-full rounded-control border bg-surface px-3 text-body text-fg max-sm:text-base placeholder:text-fg-muted',
    'transition-[border-color,box-shadow] duration-150 ease-out focus-visible:shadow-glow focus-visible:outline-hidden motion-reduce:transition-none',
    'disabled:cursor-not-allowed disabled:bg-surface-subtle disabled:opacity-60',
    // An invalid field stays red on hover and focus.
    error ? 'border-danger' : 'border-border-input hover:border-border-strong focus-visible:border-ring',
    className,
  )
}

/**
 * The "12 / 2000" counter of a control with a maxLength: from `value` when
 * controlled, else from what was typed. `onChange` must be called by the
 * control's own handler.
 */
export function useCounter<E extends HTMLInputElement | HTMLTextAreaElement>(
  enabled: boolean,
  maxLength: number | undefined,
  value: unknown,
  defaultValue: unknown,
  onChange: ((e: ChangeEvent<E>) => void) | undefined,
) {
  const [typed, setTyped] = useState(() => String(defaultValue ?? '').length)
  const length = value !== undefined && value !== null ? String(value).length : typed
  const counter = enabled && maxLength !== undefined ? `${length} / ${maxLength}` : undefined
  const handle = (e: ChangeEvent<E>) => {
    if (value === undefined) setTyped(e.target.value.length)
    onChange?.(e)
  }
  return { counter, onChange: enabled ? handle : onChange }
}
