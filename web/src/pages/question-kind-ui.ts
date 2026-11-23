// How a question kind is drawn in the bank (UX7-T02, QuestionBank): its icon
// and the tone of its tile and badge (the artboards' kind colours).
import type { BadgeTone } from '../ui/Badge'
import type { IconName } from '../ui/Icon'
import type { QuestionKind } from '../workspace/questions-api'

export const KIND_ICON: Record<QuestionKind, IconName> = {
  single: 'target',
  multiple: 'grades',
  true_false: 'check',
  numeric: 'hash',
  short_text: 'list',
  word_bag: 'cloze',
  matching: 'swap',
  ordering: 'menu',
  cloze: 'brackets',
  essay: 'pencil',
  code: 'code',
}

export const KIND_TONE: Record<QuestionKind, BadgeTone> = {
  single: 'accent',
  multiple: 'blue',
  true_false: 'success',
  numeric: 'warning',
  short_text: 'pink',
  word_bag: 'neutral',
  matching: 'blue',
  ordering: 'accent',
  cloze: 'neutral',
  essay: 'neutral',
  code: 'cyan',
}

/** The tile behind a kind's icon (the Badge tones' fill and ink). */
export const TILE_TONE: Record<BadgeTone, string> = {
  neutral: 'bg-neutral-subtle text-fg-secondary',
  accent: 'bg-accent-subtle text-accent-fg-strong',
  brand: 'bg-accent-subtle text-accent-fg-strong',
  success: 'bg-success-subtle text-success-fg',
  warning: 'bg-warning-subtle text-warning-fg',
  todo: 'bg-todo-subtle text-todo-fg',
  danger: 'bg-danger-subtle text-danger-fg',
  dark: 'bg-inverse text-inverse-fg',
  pink: 'bg-avatar-pink text-avatar-pink-fg',
  blue: 'bg-avatar-blue text-avatar-blue-fg',
  cyan: 'bg-cyan-subtle text-cyan-fg',
}
