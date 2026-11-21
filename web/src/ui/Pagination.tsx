import { useI18n } from '../i18n/i18n-context'
import { cn } from './cn'
import { IconButton } from './IconButton'

interface PaginationProps {
  /** data-testid of the footer; parts are `${testId}-range`, `-previous`, `-next`. */
  testId: string
  /** 1-based page. */
  page: number
  pageSize: number
  total: number
  onPageChange: (page: number) => void
  /** Overrides the buttons' names ("Étudiant précédent"). */
  labels?: { previous?: string; next?: string }
  className?: string
}

const FOOTER = 'flex flex-wrap items-center justify-between gap-2 border-t border-divider px-4 py-3 text-body-sm text-fg-muted'

/**
 * A table card's paged footer (UX0-T05; Students, StudentsImport): padding
 * 12px 16px, a divider above, 13px muted "1–10 sur 36", then 36px bordered
 * r9 previous and next buttons (gap 6; the chevrons mirror in RTL).
 */
export function Pagination({ testId, page, pageSize, total, onPageChange, labels, className }: PaginationProps) {
  const { t } = useI18n()
  const pages = Math.max(1, Math.ceil(total / pageSize))
  const current = Math.min(Math.max(1, page), pages)
  const from = (current - 1) * pageSize + 1
  const to = Math.min(total, current * pageSize)
  return (
    <nav data-testid={testId} aria-label={t('pagination.label')} className={cn(FOOTER, className)}>
      <span data-testid={`${testId}-range`} aria-live="polite" className="tabular-nums">
        {total === 0 ? t('pagination.shown', { shown: 0, total: 0 }) : t('pagination.range', { from, to, total })}
      </span>
      <div data-testid={`${testId}-buttons`} className="flex gap-1.5 pointer-coarse:gap-3">
        <IconButton
          testId={`${testId}-previous`}
          label={labels?.previous ?? t('pagination.previous')}
          icon="chevronLeft"
          mirror
          variant="secondary"
          iconSize={16}
          className="rounded-control-sm"
          disabled={current <= 1}
          onClick={() => onPageChange(current - 1)}
        />
        <IconButton
          testId={`${testId}-next`}
          label={labels?.next ?? t('pagination.next')}
          icon="chevronRight"
          mirror
          variant="secondary"
          iconSize={16}
          className="rounded-control-sm"
          disabled={current >= pages}
          onClick={() => onPageChange(current + 1)}
        />
      </div>
    </nav>
  )
}

interface ShowAllFooterProps {
  /** data-testid of the footer; parts are `${testId}-count`, `-action`, `-hint`. */
  testId: string
  /** Rows shown and the total ("12 sur 38"). */
  shown: number
  total: number
  /** Called by the link; hidden once everything shows. */
  onShowAll: () => void
  /** "Afficher plus" (QuestionBank: the next batch) instead of "Afficher tout". */
  more?: boolean
  /** A hint at the end of the line (Gradebook's keyboard help; 12px there). */
  hint?: string
  /** `sm` 12px (Gradebook) instead of 13px. */
  size?: 'sm' | 'md'
  className?: string
}

/**
 * A list's truncated footer (Assignment, QuizResults, Gradebook,
 * QuestionBank): "12 sur 38 · Afficher tout", the link 600 in the link color.
 */
export function ShowAllFooter({ testId, shown, total, onShowAll, more = false, hint, size = 'md', className }: ShowAllFooterProps) {
  const { t } = useI18n()
  return (
    <div data-testid={testId} className={cn(FOOTER, size === 'sm' && 'text-caption', className)}>
      <span data-testid={`${testId}-count`} className="tabular-nums">
        {t('pagination.shown', { shown, total })}
        {shown < total && (
          <>
            {' · '}
            <button
              data-testid={`${testId}-action`}
              type="button"
              onClick={onShowAll}
              className="relative font-semibold text-link hover:text-link-hover pointer-coarse:before:absolute pointer-coarse:before:-inset-y-3 pointer-coarse:before:inset-x-0"
            >
              {more ? t('pagination.showMore') : t('pagination.showAll')}
            </button>
          </>
        )}
      </span>
      {hint && <span data-testid={`${testId}-hint`}>{hint}</span>}
    </div>
  )
}
