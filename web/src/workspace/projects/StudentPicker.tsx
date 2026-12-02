import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../../admin/period-ui'
import { useI18n } from '../../i18n/i18n-context'
import { AltName } from '../../ui/AltName'
import { Button } from '../../ui/Button'
import { SearchField } from '../../ui/SearchField'
import { SkeletonText } from '../../ui/Skeleton'
import { PROJECT_STUDENT_QUERY_MIN, projectError, searchProjectStudentsQuery, type StudentOption } from '../projects-api'

/** The student search with one action per result. */
export function StudentPicker({
  testId,
  excludeIds,
  actionLabel,
  pending,
  onPick,
}: {
  /** Prefix: parts are `${testId}-student-search`, `-student-option-{id}`, `-student-link-{id}`… */
  testId: string
  excludeIds: ReadonlySet<string>
  actionLabel: string
  pending?: boolean
  onPick: (student: StudentOption) => void
}) {
  const { t } = useI18n()
  const [query, setQuery] = useState('')
  const trimmed = query.trim()
  const tooShort = trimmed.length > 0 && trimmed.length < PROJECT_STUDENT_QUERY_MIN
  const options = useQuery({ ...searchProjectStudentsQuery(query), enabled: !tooShort })
  const available = (options.data ?? []).filter((o) => !excludeIds.has(o.id))

  return (
    <div data-testid={`${testId}-student-search-wrap`} className="flex flex-col gap-3">
      <SearchField
        testId={`${testId}-student-search`}
        label={t('projects.students.search')}
        placeholder={t('projects.students.search')}
        variant="bordered"
        value={query}
        onChange={setQuery}
        // Enter in the search must not submit a surrounding form.
        onKeyDown={(e) => {
          if (e.key === 'Enter') e.preventDefault()
        }}
      />
      {tooShort ? (
        <p data-testid={`${testId}-student-search-hint`} className="text-caption text-fg-muted">
          {t('projects.students.searchHint')}
        </p>
      ) : options.isPending ? (
        <SkeletonText testId={`${testId}-student-search-loading`} lines={2} />
      ) : options.isError ? (
        <FormError testId={`${testId}-student-search-error`} message={t(projectError(options.error).key)} />
      ) : available.length === 0 ? (
        <p data-testid={`${testId}-student-search-empty`} className="text-caption text-fg-muted">
          {t('projects.students.searchEmpty')}
        </p>
      ) : (
        <ul data-testid={`${testId}-student-options`} className="divide-y divide-divider rounded-lg border border-border">
          {available.map((o) => (
            <li
              key={o.id}
              data-testid={`${testId}-student-option-${o.id}`}
              className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
            >
              <div data-testid={`${testId}-student-option-info-${o.id}`} className="min-w-0">
                <p data-testid={`${testId}-student-option-name-${o.id}`} dir="auto" className="text-body-sm font-medium text-fg">
                  {o.display_name}
                </p>
                <AltName name={o.alt_name} testId={`${testId}-student-option-alt-name-${o.id}`} className="block" />
                <p data-testid={`${testId}-student-option-meta-${o.id}`} className="text-caption text-fg-muted">
                  {[o.email, o.institutional_id].filter(Boolean).join(' · ')}
                </p>
              </div>
              <Button
                testId={`${testId}-student-link-${o.id}`}
                variant="secondary"
                size="sm"
                loading={pending}
                onClick={() => onPick(o)}
              >
                {actionLabel}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
