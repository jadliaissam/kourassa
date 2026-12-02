// What a search field shows under it (UX1-T02), for the header's popover and
// the phone page alike: the recent searches or the hint while the text is
// short, the skeleton, the groups of hits, "no results" and the error. The
// rows are the options of the field's combobox (ARIA 1.2 listbox pattern):
// the field keeps the focus and names the active row with aria-activedescendant.
import { useEffect, useRef, type ReactNode } from 'react'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { AltName } from '../ui/AltName'
import { Avatar } from '../ui/Avatar'
import { StatusPill } from '../ui/Badge'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { Icon, type IconName } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { listRowClasses } from '../ui/list-row-styles'
import { ListRowContent } from '../ui/ListRow'
import { Skeleton } from '../ui/Skeleton'
import type { BadgeTone } from '../ui/Badge'
import type { ClassHit, LabHit, MaterialHit, SearchHit, SearchKind, StudentHit, WorkHit } from './search-api'
import { SEARCH_KINDS } from './search-api'
import { optionId, type SearchBox } from './search-box'

type Variant = 'popover' | 'page'

interface SearchResultsProps {
  box: SearchBox
  /** Prefix of the test ids (`-group-${kind}`, `-hit-${kind}-${id}`, `-recent`, `-empty`, `-error`, `-retry`…). */
  testId: string
  /** The id the field's `aria-controls` names (the listbox) and the prefix of the option ids. */
  listId: string
  variant: Variant
}

const KIND_ICON: Record<Exclude<SearchKind, 'students'>, IconName> = {
  assignments: 'fileText',
  quizzes: 'checkSquare',
  labs: 'terminal',
  materials: 'file',
  classes: 'classes',
}
const MATERIAL_ICON: Record<MaterialHit['kind'], IconName> = { page: 'file', link: 'link', video: 'video' }

/** The state a hit shows as a small pill (draft, scheduled, closed, archived); an open work shows none. */
function pillOf(kind: SearchKind, hit: SearchHit): { tone: BadgeTone; label: MessageKey } | null {
  if (kind === 'classes') return (hit as ClassHit).archived ? { tone: 'neutral', label: 'class.archived' } : null
  if (kind === 'materials') return null
  if ((hit as StudentHit | WorkHit).class_archived) return { tone: 'neutral', label: 'search.classArchived' }
  const state = (hit as WorkHit).state
  if (kind === 'assignments') return state === 'draft' ? { tone: 'neutral', label: 'assignments.state.draft' } : null
  if (kind === 'quizzes') {
    if (state === 'draft') return { tone: 'neutral', label: 'quizzes.state.draft' }
    if (state === 'scheduled') return { tone: 'accent', label: 'quizzes.state.scheduled' }
    return state === 'closed' ? { tone: 'neutral', label: 'quizzes.state.closed' } : null
  }
  if (kind === 'labs') {
    if (state === 'draft') return { tone: 'neutral', label: 'labs.state.draft' }
    return state === 'closed' ? { tone: 'neutral', label: 'labs.state.closed' } : null
  }
  return null
}

function IconTile({ testId, name }: { testId: string; name: IconName }) {
  return (
    <span data-testid={testId} aria-hidden="true" className="flex size-9 items-center justify-center rounded-md bg-surface-muted text-fg-muted">
      <Icon testId={`${testId}-icon`} name={name} size={18} />
    </span>
  )
}

/** Primary line, secondary line(s) and the leading image of a hit. */
function describe(kind: SearchKind, hit: SearchHit, id: string): { title: string; alt?: string | null; meta: string[]; leading: ReactNode } {
  switch (kind) {
    case 'students': {
      const h = hit as StudentHit
      return { title: h.name, alt: h.alt_name, meta: [h.email, h.class_title], leading: <Avatar testId={`${id}-avatar`} name={h.name} toneKey={h.id} size={36} /> }
    }
    case 'materials': {
      const h = hit as MaterialHit
      return { title: h.title, meta: [h.course_title, h.section_title], leading: <IconTile testId={`${id}-tile`} name={MATERIAL_ICON[h.kind]} /> }
    }
    case 'classes': {
      const h = hit as ClassHit
      return { title: h.title, meta: h.course_title ? [h.course_title] : [], leading: <IconTile testId={`${id}-tile`} name={KIND_ICON.classes} /> }
    }
    default: {
      const h = hit as WorkHit | LabHit
      return { title: h.title, meta: [h.class_title], leading: <IconTile testId={`${id}-tile`} name={KIND_ICON[kind]} /> }
    }
  }
}

const rowLook = (variant: Variant) =>
  cn(listRowClasses('entity', true), 'min-h-12 rounded-lg border-t-0 px-3 py-2 aria-selected:bg-accent-subtle', variant === 'page' && 'min-h-14 px-4 max-md:px-4')

/** One selectable row: the field keeps the focus, so a press must not take it. */
function Option({
  id,
  testId,
  active,
  variant,
  onChoose,
  onHover,
  children,
}: {
  id: string
  testId: string
  active: boolean
  variant: Variant
  onChoose: () => void
  onHover: () => void
  children: ReactNode
}) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (active) ref.current?.scrollIntoView?.({ block: 'nearest' })
  }, [active])
  return (
    <div
      ref={ref}
      id={id}
      role="option"
      aria-selected={active}
      data-testid={testId}
      onMouseDown={(e) => e.preventDefault()}
      onMouseMove={() => !active && onHover()}
      onClick={onChoose}
      className={rowLook(variant)}
    >
      {children}
    </div>
  )
}

const Heading = ({ id, children, testId }: { id: string; children: ReactNode; testId: string }) => (
  <div id={id} data-testid={testId} aria-hidden="true" className="px-3 pt-3.5 pb-1 text-overline-date font-semibold text-fg-muted uppercase">
    {children}
  </div>
)

function Loading({ testId, variant }: { testId: string; variant: Variant }) {
  return (
    <div data-testid={`${testId}-loading`} aria-hidden="true" className="flex flex-col">
      {[0, 1, 2, 3].map((i) => (
        <div key={i} data-testid={`${testId}-loading-${i}`} className={cn('flex items-center gap-3 px-3 py-2', variant === 'page' && 'px-4')}>
          <Skeleton testId={`${testId}-loading-${i}-avatar`} className="size-9 shrink-0 rounded-full" />
          <div data-testid={`${testId}-loading-${i}-text`} className="flex min-w-0 flex-1 flex-col gap-1.5">
            <Skeleton testId={`${testId}-loading-${i}-title`} className="h-3.5 w-2/5" />
            <Skeleton testId={`${testId}-loading-${i}-meta`} className="h-3 w-3/5" />
          </div>
        </div>
      ))}
    </div>
  )
}

export function SearchResults({ box, testId, listId, variant }: SearchResultsProps) {
  const { t } = useI18n()
  const { view, rows, active } = box

  if (view.name === 'loading') return <Loading testId={testId} variant={variant} />

  if (view.name === 'empty') {
    return <EmptyState testId={`${testId}-empty`} icon="search" title={t('search.empty', { q: view.q })} description={t('search.emptyHint')} />
  }

  if (view.name === 'error') {
    return (
      <div data-testid={`${testId}-error`} role="alert" className="flex flex-col items-center gap-3 px-6 py-8 text-center">
        <p data-testid={`${testId}-error-message`} className="text-body-sm text-danger-fg">
          {view.invalid ? t('search.invalid') : t(errorMessageKey(view.error))}
        </p>
        {!view.invalid && (
          <Button testId={`${testId}-retry`} variant="secondary" size="sm" icon="refresh" onClick={box.retry}>
            {t('search.retry')}
          </Button>
        )}
      </div>
    )
  }

  if (view.name === 'short') {
    const recentsHeading = `${listId}-recent-heading`
    return (
      <div data-testid={`${testId}-short`}>
        {(box.q !== '' || box.recents.length === 0) && (
          <p data-testid={`${testId}-hint`} className="px-4 py-3 text-body-sm text-fg-muted">
            {t('search.hint')}
          </p>
        )}
        {box.recents.length > 0 && (
          <div data-testid={`${testId}-recent`}>
            <div data-testid={`${testId}-recent-head`} className="flex items-center justify-between ps-3 pe-2 pt-3.5 pb-1">
              <span id={recentsHeading} data-testid={`${testId}-recent-heading`} className="text-overline-date font-semibold text-fg-muted uppercase">
                {t('search.recent')}
              </span>
              <Button testId={`${testId}-clear-recent`} variant="ghost" size="sm" className="min-h-7 px-2 text-caption font-semibold text-accent" onMouseDown={(e) => e.preventDefault()} onClick={box.clearRecents}>
                {t('search.recent.clear')}
              </Button>
            </div>
            <div role="listbox" id={listId} aria-label={t('search.list')} data-testid={`${testId}-recent-list`}>
              <div role="group" aria-labelledby={recentsHeading} data-testid={`${testId}-recent-group`}>
                {rows.map((row, i) =>
                  row.type !== 'recent' ? null : (
                    <div key={row.text} role="presentation" data-testid={`${testId}-recent-${i}-line`} className="flex items-center">
                      <Option
                        id={optionId(listId, i)}
                        testId={`${testId}-recent-${i}`}
                        active={i === active}
                        variant={variant}
                        onChoose={() => box.choose(row)}
                        onHover={() => box.setActive(i)}
                      >
                        <ListRowContent
                          testId={`${testId}-recent-${i}-row`}
                          leading={<IconTile testId={`${testId}-recent-${i}-tile`} name="clock" />}
                          title={<bdi data-testid={`${testId}-recent-${i}-text`}>{row.text}</bdi>}
                        />
                      </Option>
                      <IconButton
                        testId={`${testId}-recent-${i}-remove`}
                        label={t('search.recent.remove', { text: row.text })}
                        icon="close"
                        size="xs"
                        tone="muted"
                        tabIndex={-1}
                        className="ms-1 me-1"
                        onMouseDown={(e) => e.preventDefault()}
                        onClick={() => box.removeRecent(row.text)}
                      />
                    </div>
                  ),
                )}
              </div>
            </div>
          </div>
        )}
      </div>
    )
  }

  // The groups of hits, in the order of the answer; a kind without hits is not drawn.
  let at = 0
  return (
    <div data-testid={`${testId}-results`} aria-busy={view.busy || undefined} className={cn('transition-opacity duration-150 motion-reduce:transition-none', view.busy && 'opacity-60')}>
      <div role="listbox" id={listId} aria-label={t('search.list')} data-testid={`${testId}-list`}>
        {SEARCH_KINDS.map((kind) => {
          const hits = view.result[kind] as SearchHit[]
          if (hits.length === 0) return null
          const headingId = `${listId}-heading-${kind}`
          return (
            <div key={kind} role="presentation" data-testid={`${testId}-section-${kind}`}>
              <Heading id={headingId} testId={`${testId}-group-${kind}-heading`}>
                {t(`search.group.${kind}`)} · {hits.length}
              </Heading>
              <div role="group" aria-labelledby={headingId} data-testid={`${testId}-group-${kind}`}>
                {hits.map((hit) => {
                  const i = at++
                  const id = `${testId}-hit-${kind}-${hit.id}`
                  const d = describe(kind, hit, id)
                  const pill = pillOf(kind, hit)
                  const row = rows[i]
                  return (
                    <Option
                      key={hit.id}
                      id={optionId(listId, i)}
                      testId={id}
                      active={i === active}
                      variant={variant}
                      onChoose={() => row && box.choose(row)}
                      onHover={() => box.setActive(i)}
                    >
                      <ListRowContent
                        testId={`${id}-row`}
                        leading={d.leading}
                        title={d.title}
                        meta={
                          (d.alt || d.meta.length > 0) && (
                            <>
                              <AltName name={d.alt} testId={`${id}-alt-name`} className="min-w-0 truncate" />
                              {d.meta.length > 0 && (
                                <bdi data-testid={`${id}-meta-text`} className="min-w-0 truncate">
                                  {d.meta.join(' · ')}
                                </bdi>
                              )}
                            </>
                          )
                        }
                        trailing={
                          pill && (
                            <StatusPill testId={`${id}-pill`} tone={pill.tone}>
                              {t(pill.label)}
                            </StatusPill>
                          )
                        }
                      />
                    </Option>
                  )
                })}
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}

/** The polite announcement of the number of results (visually hidden). */
export function SearchLive({ box, testId }: { box: SearchBox; testId: string }) {
  const { t } = useI18n()
  const n = box.announce
  return (
    <div data-testid={`${testId}-live`} role="status" aria-live="polite" className="sr-only">
      {n === null || !box.expanded ? '' : n === 0 ? t('search.none') : t('search.count', { count: n })}
    </div>
  )
}
