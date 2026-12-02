import type { ReactNode } from 'react'
import { cn } from './cn'

export type StatTone = 'default' | 'danger' | 'success' | 'warning' | 'accent' | 'todo'

const VALUE_TONES: Record<StatTone, string> = {
  default: 'text-fg',
  danger: 'text-danger-fg',
  success: 'text-success-fg',
  warning: 'text-warning-fg',
  accent: 'text-accent',
  // The "À corriger" figure (Quizzes: 7C2D12), the to-do orange of the badges.
  todo: 'text-todo-fg',
}

// The footnote link's text and its 6px dot (Main: "● 3 demandes en attente", 8A4B05 with a D97706 dot).
const NOTE_TONES: Record<Exclude<StatTone, 'default'>, { text: string; dot: string }> = {
  danger: { text: 'text-danger-fg', dot: 'bg-danger' },
  success: { text: 'text-success-fg', dot: 'bg-success' },
  warning: { text: 'text-warning-fg', dot: 'bg-warning' },
  accent: { text: 'text-accent', dot: 'bg-accent' },
  todo: { text: 'text-todo-fg', dot: 'bg-todo-fg' },
}

interface StatCardProps {
  /** data-testid of the card; parts are `${testId}-label`, `-value`, `-unit`, `-note`, `-note-dot`, `-aside`. */
  testId: string
  label: string
  /** The figure as it should read ("13,4", "36 / 38"); format it with the locale. */
  value: ReactNode
  /** After the value, smaller and muted ("/20", " %"). */
  unit?: string
  /** The value's color (MQuizResults draws "Sous 10" in red). */
  tone?: StatTone
  /** The footnote: 12px muted text, or a node (a link) when it acts. */
  note?: ReactNode
  /** A colored footnote with its dot (the link to the pending requests). */
  noteTone?: Exclude<StatTone, 'default'>
  /** Beside the value, at its end (the attendance sparkline). */
  aside?: ReactNode
  className?: string
}

/**
 * The artboards' KPI tile (UX0-T05). Desktop (Main): p16, r14, 1px border;
 * label 13 500 muted; value 8px below, Space Grotesk 32/600, -0.02em, line
 * height 1, with its unit at 18px muted; footnote 10px below, 12px. Phones
 * (MQuizResults, MobileStudentProfile): p 12px 14px, r16; label 12; value
 * 4px below at 22px; footnote 11px. Tabular figures.
 */
export function StatCard({ testId, label, value, unit, tone = 'default', note, noteTone, aside, className }: StatCardProps) {
  const t = noteTone ? NOTE_TONES[noteTone] : undefined
  return (
    <div data-testid={testId} className={cn('min-w-0 rounded-2xl border border-border bg-surface px-3.5 py-3 md:rounded-xl md:p-4', className)}>
      <p data-testid={`${testId}-label`} className="text-caption font-medium text-fg-muted md:text-body-sm">
        {label}
      </p>
      <div data-testid={`${testId}-row`} className="mt-1 flex items-end justify-between gap-2 md:mt-2">
        <p data-testid={`${testId}-value`} className={cn('font-display text-title-1-m tabular-nums md:text-display', VALUE_TONES[tone])}>
          {value}
          {unit && (
            <span data-testid={`${testId}-unit`} className="text-body text-fg-muted md:text-title-3">
              {unit}
            </span>
          )}
        </p>
        {aside && (
          <div data-testid={`${testId}-aside`} className="shrink-0">
            {aside}
          </div>
        )}
      </div>
      {note !== undefined && (
        <div
          data-testid={`${testId}-note`}
          className={cn('text-micro md:mt-2.5 md:text-caption', t ? cn('mt-2 inline-flex items-center gap-1.5 font-semibold', t.text) : 'text-fg-muted')}
        >
          {t && <span data-testid={`${testId}-note-dot`} aria-hidden="true" className={cn('size-1.5 shrink-0 rounded-full', t.dot)} />}
          {note}
        </div>
      )}
    </div>
  )
}

interface StatGridProps {
  testId: string
  /** Accessible name of the group ("Indicateurs"); the grid is a labelled section. */
  label: string
  className?: string
  children: ReactNode
}

/** The KPI grid: auto-fit columns of at least 170px, gap 12 (Main); two columns, gap 10, on phones. */
export function StatGrid({ testId, label, className, children }: StatGridProps) {
  return (
    <section
      data-testid={testId}
      aria-label={label}
      className={cn('grid grid-cols-2 gap-2.5 md:grid-cols-[repeat(auto-fit,minmax(10.625rem,1fr))] md:gap-3', className)}
    >
      {children}
    </section>
  )
}
