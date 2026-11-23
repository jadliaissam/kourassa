// A course's question bank (M3-T01): the course page's second tab. The
// questions newest first, narrowed by tag and by type; one opens its form;
// delete after a confirmation, or retire one a quiz needs (M3-T05a).
import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { EmptyState } from '../ui/EmptyState'
import { cn } from '../ui/cn'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { useIsPhone } from '../ui/useIsPhone'
import { bankQuery, deleteQuestion, excerptText, questionUsesKey, questionUsesQuery, setQuestionRetired, QUESTION_ERRORS, QUESTION_KINDS, type BankCounts, type BankFilter, type QuestionKind, type QuestionRow, type QuestionUse } from '../workspace/questions-api'
import { removeQuizItem } from '../workspace/quizzes-api'
import { useCourseAccess } from '../workspace/course-access'
import { AiBankPanel } from './AiDrafts'
import { CopyQuestionsDialog } from './CopyQuestionsDialog'
import { KIND_ICON, KIND_TONE, TILE_TONE } from './question-kind-ui'

type Status = 'active' | 'retired' | 'unused'

export function QuestionBank({ orgId, courseId, courseLanguage, filter }: { orgId: string; courseId: string; courseLanguage?: string; filter: BankFilter }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const phone = useIsPhone()
  // The list stays while another filter's loads, so the counts do not blink.
  const bank = useInfiniteQuery({ ...bankQuery(courseId, filter), placeholderData: keepPreviousData })
  const { owner, canEdit } = useCourseAccess(courseId)
  const [deleting, setDeleting] = useState<QuestionRow | null>(null)
  const [copying, setCopying] = useState(false)
  const retire = useMutation({ mutationFn: (q: QuestionRow) => setQuestionRetired(qc, courseId, q.id, !filter.retired) })
  const setFilter = (next: BankFilter) =>
    void navigate({
      to: '/workspace/$orgId/courses/$courseId',
      params: { orgId, courseId },
      search: { tab: 'questions', tag: next.tag || undefined, kind: next.kind, retired: next.retired || undefined, untagged: next.untagged || undefined, unused: next.unused || undefined },
      replace: true,
    })
  const status: Status = filter.retired ? 'retired' : filter.unused ? 'unused' : 'active'
  const setStatus = (next: Status) => setFilter({ kind: filter.kind, retired: next === 'retired' || undefined, unused: next === 'unused' || undefined })
  const rows = bank.data?.pages.flatMap((p) => p.questions) ?? []
  const counts = bank.data?.pages[0]?.counts
  const filtered = Boolean(filter.tag || filter.kind || filter.untagged)
  // The list's size when nothing but its status narrows it (the counts are of the status, whatever the other filters).
  const total = counts && !filtered ? (status === 'retired' ? counts.retired : status === 'unused' ? counts.never_used : counts.active) : undefined
  const busy = bank.isPlaceholderData
  return (
    <div data-testid="bank-layout" className="grid items-start gap-4 md:grid-cols-[minmax(15rem,17rem)_minmax(0,1fr)]">
      <BankFilters filter={filter} bank={bank.data?.pages[0]} phone={phone} status={status} onFilter={setFilter} onStatus={setStatus} loading={bank.isPending} />
      <section data-testid="bank" aria-label={t('questions.bank')} aria-busy={busy || undefined} className="flex min-w-0 flex-col gap-3 rounded-2xl border border-border bg-surface shadow-sm max-md:rounded-xl">
        <div data-testid="bank-bar" className="flex flex-wrap items-center gap-2 px-4 pt-4 md:px-5 md:pt-5">
          {phone ? (
            total !== undefined && (
              <h2 data-testid="bank-heading" className="min-w-0 flex-1 text-base font-semibold">
                {t(status === 'retired' ? 'qbank.headingRetired' : status === 'unused' ? 'qbank.headingUnused' : 'qbank.headingActive', { count: total })}
              </h2>
            )
          ) : (
            <div data-testid="bank-status-slot" className="min-w-0 flex-1">
              <StatusChips status={status} counts={counts} onStatus={setStatus} />
            </div>
          )}
          {phone && total === undefined && <span data-testid="bank-bar-spacer" className="flex-1" />}
          {owner && (
            <Button testId="bank-copy" variant="secondary" size={phone ? 'sm' : 'md'} onClick={() => setCopying(true)}>
              {t('qcopy.open')}
            </Button>
          )}
          {canEdit && !phone && (
            <NewQuestionLink orgId={orgId} courseId={courseId} />
          )}
        </div>
        {owner && !filter.retired && (
          <div data-testid="bank-ai-slot" className="px-4 md:px-5">
            <AiBankPanel orgId={orgId} courseId={courseId} courseLanguage={courseLanguage} />
          </div>
        )}
        {retire.isError && (
          <div data-testid="bank-action-error-slot" className="px-4 md:px-5">
            <FormError testId="bank-action-error" message={t(errorMessageKey(retire.error, QUESTION_ERRORS))} />
          </div>
        )}
        {bank.isPending ? (
          <div data-testid="bank-loading-slot" className="px-4 pb-4 md:px-5">
            <SkeletonText testId="bank-loading" lines={4} />
          </div>
        ) : bank.isError ? (
          <div data-testid="bank-error-slot" className="px-4 pb-4 md:px-5">
            <FormError testId="bank-error" message={t(errorMessageKey(bank.error))} />
          </div>
        ) : rows.length === 0 ? (
          <div data-testid="bank-empty-slot" className="px-4 pb-4 md:px-5 md:pb-5">
            <EmptyState
              testId="bank-empty"
              icon="inbox"
              title={filtered ? t('questions.noMatch') : status === 'retired' ? t('questions.noRetired') : status === 'unused' ? t('qbank.noUnused') : t('questions.empty')}
              description={filtered ? t('questions.noMatchHint') : status === 'retired' ? t('questions.noRetiredHint') : status === 'unused' ? t('qbank.noUnusedHint') : t('questions.emptyHint')}
              action={
                filtered ? (
                  <Button testId="bank-clear" variant="secondary" onClick={() => setFilter({ retired: filter.retired, unused: filter.unused })}>
                    {t('questions.filter.clear')}
                  </Button>
                ) : undefined
              }
            />
          </div>
        ) : (
          <ul data-testid="bank-list" aria-label={t('qbank.listLabel')} className={cn('flex flex-col divide-y divide-border border-t border-border', busy && 'opacity-60')}>
            {rows.map((q) => {
              const id = `bank-q-${q.id}`
              const text = excerptText(q.excerpt) || t('questions.untitled')
              const tone = KIND_TONE[q.kind]
              const kind = t(`questions.kind.${q.kind}`)
              const points = t('questions.pointsValue', { points: fmt.number(q.points) })
              const uses = q.uses ? (q.uses.quizzes > 0 ? t('qbank.uses', { count: q.uses.quizzes }) : t('qbank.usesNone')) : null
              return (
                <li key={q.id} data-testid={id} className="flex items-center gap-3 px-4 py-3 md:gap-3.5 md:px-5">
                  <span data-testid={`${id}-tile`} aria-hidden="true" className={cn('flex size-9 shrink-0 items-center justify-center rounded-lg', TILE_TONE[tone])}>
                    <Icon testId={`${id}-tile-icon`} name={KIND_ICON[q.kind]} size={phone ? 17 : 18} />
                  </span>
                  <div data-testid={`${id}-main`} className="flex min-w-0 flex-1 flex-col gap-1.5">
                    <Link
                      data-testid={`${id}-open`}
                      to="/workspace/$orgId/courses/$courseId/questions/$questionId"
                      params={{ orgId, courseId, questionId: q.id }}
                      dir="auto"
                      className="line-clamp-2 text-body-sm font-medium break-words hover:text-accent"
                    >
                      {text}
                    </Link>
                    <div data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-x-1.5 gap-y-1 text-caption text-fg-muted">
                      {phone ? (
                        <span data-testid={`${id}-kind`}>{kind} </span>
                      ) : (
                        <Badge testId={`${id}-kind`} tone={tone}>
                          {kind}
                        </Badge>
                      )}
                      <span data-testid={`${id}-points`} className="tabular-nums">
                        {phone ? `· ${points} ` : points}
                      </span>
                      {q.copied_from && (
                        <span data-testid={`${id}-copied-from`} dir="auto">
                          · {t('questions.copiedFrom', { course: q.copied_from.course_title })}{' '}
                        </span>
                      )}
                      {q.tags.map((tag, i) =>
                        phone ? (
                          <span key={tag} data-testid={`${id}-tag-${i}`} dir="auto">
                            · <span data-testid={`${id}-tag-${i}-text`}>{tag}</span>{' '}
                          </span>
                        ) : (
                          <Badge key={tag} testId={`${id}-tag-${i}`}>
                            <span data-testid={`${id}-tag-${i}-text`} dir="auto">
                              {tag}
                            </span>
                          </Badge>
                        ),
                      )}
                      {uses && (
                        <span data-testid={`${id}-uses`} className={cn('tabular-nums', q.uses?.quizzes === 0 && 'italic')}>
                          · {uses}
                        </span>
                      )}
                    </div>
                  </div>
                  {canEdit && (
                    <div data-testid={`${id}-actions`} className="flex shrink-0 items-center gap-0.5">
                      <Button
                        testId={`${id}-retire`}
                        variant="ghost"
                        size="icon"
                        disabled={retire.isPending}
                        title={filter.retired ? t('questions.restore') : t('questions.retire')}
                        aria-label={t(filter.retired ? 'questions.restoreOf' : 'questions.retireOf', { title: text })}
                        onClick={() => {
                          retire.reset()
                          retire.mutate(q)
                        }}
                      >
                        <Icon testId={`${id}-retire-icon`} name="archive" className="size-4" />
                      </Button>
                      <Button testId={`${id}-delete`} variant="ghost" size="icon" aria-label={t('questions.deleteOf', { title: text })} onClick={() => setDeleting(q)}>
                        <Icon testId={`${id}-delete-icon`} name="trash" className="size-4" />
                      </Button>
                    </div>
                  )}
                </li>
              )
            })}
          </ul>
        )}
        {bank.hasNextPage && (
          <div data-testid="bank-more" className="flex items-center gap-2 border-t border-border px-4 py-3 text-body-sm text-fg-muted md:px-5">
            {total !== undefined && (
              <span data-testid="bank-shown" className="tabular-nums">
                {t('qbank.shownOf', { shown: fmt.number(rows.length), total: fmt.number(total) })}
              </span>
            )}
            <Button testId="bank-load-more" variant="secondary" size="sm" loading={bank.isFetchingNextPage} onClick={() => void bank.fetchNextPage()}>
              {t('orgs.loadMore')}
            </Button>
          </div>
        )}
      </section>
      {canEdit && phone && (
        <NewQuestionLink orgId={orgId} courseId={courseId} floating />
      )}
      {deleting && <DeleteQuestion key={deleting.id} orgId={orgId} courseId={courseId} owner={owner} question={deleting} retired={Boolean(filter.retired)} onClose={() => setDeleting(null)} />}
      {owner && <CopyQuestionsDialog courseId={courseId} open={copying} onClose={() => setCopying(false)} />}
    </div>
  )
}

/** "Nouvelle question": in the bar on a desktop, a floating button on a phone (MQuestionBank). */
function NewQuestionLink({ orgId, courseId, floating = false }: { orgId: string; courseId: string; floating?: boolean }) {
  const { t } = useI18n()
  return (
    <Link
      data-testid="bank-new"
      to="/workspace/$orgId/courses/$courseId/questions/new"
      params={{ orgId, courseId }}
      className={floating ? buttonClasses('primary', 'lg', 'fixed end-4 bottom-[calc(var(--bottom-bar-height,0px)+1rem)] z-20 rounded-pill shadow-lg') : buttonClasses()}
    >
      <Icon testId="bank-new-icon" name="plus" className="size-4" />
      {t('questions.new')}
    </Link>
  )
}

/** Actives / Retirées / Jamais utilisées, with the counts of the first page (none while they are unknown). */
function StatusChips({ status, counts, onStatus }: { status: Status; counts?: BankCounts; onStatus: (s: Status) => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  // "Never used" counts the list's own status: shown only for the active view, where it means something.
  const n = (v: number | undefined) => (v === undefined ? undefined : fmt.number(v))
  return (
    <ChipRow testId="bank-status" label={t('qbank.statusLabel')} className="max-md:px-0 max-md:py-0">
      <FilterChip testId="bank-status-active" pressed={status === 'active'} count={n(counts?.active)} onClick={() => onStatus('active')}>
        {t('questions.filter.active')}
      </FilterChip>
      <FilterChip testId="bank-status-retired" pressed={status === 'retired'} count={n(counts?.retired)} onClick={() => onStatus('retired')}>
        {t('questions.filter.retired')}
      </FilterChip>
      <FilterChip testId="bank-status-unused" pressed={status === 'unused'} count={status === 'retired' ? undefined : n(counts?.never_used)} onClick={() => onStatus('unused')}>
        {t('qbank.unused')}
      </FilterChip>
    </ChipRow>
  )
}

/**
 * The bank's filters: on a desktop a sidebar (types with their counts, the
 * tags and "Sans étiquette"), on a phone rows of chips (status, types, tags).
 * The counts are of the first page and do not move while the list is filtered.
 */
function BankFilters({
  filter,
  bank,
  phone,
  status,
  onFilter,
  onStatus,
  loading,
}: {
  filter: BankFilter
  bank?: { tags: string[]; counts?: BankCounts }
  phone: boolean
  status: Status
  onFilter: (f: BankFilter) => void
  onStatus: (s: Status) => void
  loading: boolean
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const counts = bank?.counts
  const num = (v: number | undefined) => (v === undefined ? undefined : fmt.number(v))
  // The kinds the bank holds, else (old answer, no counts) all of them; the chosen kind stays listed so it can be cleared.
  const present = counts ? QUESTION_KINDS.filter((k) => (counts.kinds[k] ?? 0) > 0 || k === filter.kind) : QUESTION_KINDS
  // A filter on a tag no question carries any more stays listed, so it can be seen and cleared.
  const known = counts ? counts.tags : (bank?.tags ?? []).map((tag) => ({ tag, count: undefined as number | undefined }))
  const tags = filter.tag && !known.some((x) => x.tag === filter.tag) ? [{ tag: filter.tag, count: 0 as number | undefined }, ...known] : known
  const untagged = counts ? counts.untagged : undefined
  const base = { retired: filter.retired, unused: filter.unused }
  const pickKind = (kind?: QuestionKind) => onFilter({ ...filter, kind })
  const pickTag = (tag?: string) => onFilter({ ...base, kind: filter.kind, tag })
  const pickUntagged = () => onFilter({ ...base, kind: filter.kind, untagged: filter.untagged ? undefined : true })
  const showUntagged = untagged === undefined ? false : untagged > 0 || Boolean(filter.untagged)
  if (phone) {
    return (
      <div data-testid="bank-chips" className="flex min-w-0 flex-col">
        <StatusChips status={status} counts={counts} onStatus={onStatus} />
        <ChipRow testId="bank-kinds" label={t('qbank.kindsLabel')} className="max-md:px-0 max-md:pb-0">
          <FilterChip testId="bank-kind-all" pressed={!filter.kind} count={num(counts?.total)} onClick={() => pickKind(undefined)}>
            {t('qbank.allKinds')}
          </FilterChip>
          {present.map((k) => (
            <FilterChip key={k} testId={`bank-kind-${k}`} pressed={filter.kind === k} count={num(counts?.kinds[k] ?? (counts ? 0 : undefined))} onClick={() => pickKind(filter.kind === k ? undefined : k)}>
              {t(`questions.kind.${k}`)}
            </FilterChip>
          ))}
        </ChipRow>
        {(tags.length > 0 || showUntagged) && (
          <ChipRow testId="bank-tags" label={t('qbank.tagsLabel')} className="max-md:px-0 max-md:pb-0">
            {tags.map((x, i) => (
              <FilterChip key={x.tag} testId={`bank-tag-${i}`} pressed={filter.tag === x.tag} count={num(x.count)} onClick={() => pickTag(filter.tag === x.tag ? undefined : x.tag)}>
                <span data-testid={`bank-tag-${i}-text`} dir="auto">
                  {x.tag}
                </span>
              </FilterChip>
            ))}
            {showUntagged && (
              <FilterChip testId="bank-tag-none" pressed={Boolean(filter.untagged)} count={num(untagged)} onClick={pickUntagged}>
                {t('qbank.untagged')}
              </FilterChip>
            )}
          </ChipRow>
        )}
      </div>
    )
  }
  const item = (on: boolean) =>
    cn('flex min-h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-start text-body-sm transition-colors motion-reduce:transition-none', on ? 'bg-accent-subtle font-semibold text-accent-fg-strong' : 'text-fg hover:bg-surface-subtle')
  return (
    <aside data-testid="bank-filters" aria-label={t('questions.filter.kind')} className="flex flex-col gap-1 rounded-2xl border border-border bg-surface px-2.5 py-3.5 shadow-sm">
      <h2 data-testid="bank-types-title" className="px-2.5 pb-1.5 text-micro font-semibold tracking-wider text-fg-muted uppercase">
        {t('qbank.types')}
      </h2>
      {loading && !bank ? (
        <SkeletonText testId="bank-filters-loading" lines={5} />
      ) : (
        <>
          <button type="button" data-testid="bank-kind-all" aria-pressed={!filter.kind} className={item(!filter.kind)} onClick={() => pickKind(undefined)}>
            <span data-testid="bank-kind-all-label" className="flex-1">
              {t('qbank.allKinds')}
            </span>
            <span data-testid="bank-kind-all-count" className="text-caption tabular-nums">
              {num(counts?.total)}
            </span>
          </button>
          {present.map((k) => (
            <button key={k} type="button" data-testid={`bank-kind-${k}`} aria-pressed={filter.kind === k} className={item(filter.kind === k)} onClick={() => pickKind(filter.kind === k ? undefined : k)}>
              <span data-testid={`bank-kind-${k}-tile`} aria-hidden="true" className={cn('flex size-6 shrink-0 items-center justify-center rounded-md', TILE_TONE[KIND_TONE[k]])}>
                <Icon testId={`bank-kind-${k}-icon`} name={KIND_ICON[k]} size={13} />
              </span>
              <span data-testid={`bank-kind-${k}-label`} className="flex-1">
                {t(`questions.kind.${k}`)}
              </span>
              <span data-testid={`bank-kind-${k}-count`} className="text-caption font-normal text-fg-muted tabular-nums">
                {num(counts?.kinds[k] ?? (counts ? 0 : undefined))}
              </span>
            </button>
          ))}
          {(tags.length > 0 || showUntagged) && (
            <>
              <h2 data-testid="bank-tags-title" className="mt-3 px-2.5 pb-1.5 text-micro font-semibold tracking-wider text-fg-muted uppercase">
                {t('qbank.tags')}
              </h2>
              <div data-testid="bank-tags" role="group" aria-label={t('qbank.tagsLabel')} className="flex flex-wrap gap-1.5 px-1">
                {tags.map((x, i) => (
                  <FilterChip key={x.tag} testId={`bank-tag-${i}`} pressed={filter.tag === x.tag} count={num(x.count)} onClick={() => pickTag(filter.tag === x.tag ? undefined : x.tag)}>
                    <span data-testid={`bank-tag-${i}-text`} dir="auto">
                  {x.tag}
                </span>
                  </FilterChip>
                ))}
                {showUntagged && (
                  <FilterChip testId="bank-tag-none" pressed={Boolean(filter.untagged)} count={num(untagged)} onClick={pickUntagged}>
                    {t('qbank.untagged')}
                  </FilterChip>
                )}
              </div>
            </>
          )}
        </>
      )}
    </aside>
  )
}

/**
 * Deleting a question: only when no quiz uses it. Otherwise the dialog says
 * which ones do: a quiz not yet open (of this institution) can give it back
 * here; one that has opened keeps it, and the question can be retired.
 */
function DeleteQuestion({ orgId, courseId, owner, question, retired, onClose }: { orgId: string; courseId: string; owner: boolean; question: QuestionRow; retired: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  // The quizzes are the owner's: an editor cannot read the uses and is told by a 409 (question_in_use).
  const uses = useQuery({ ...questionUsesQuery(courseId, question.id), enabled: owner })
  const remove = useMutation({ mutationFn: () => deleteQuestion(qc, courseId, question.id), onSuccess: onClose })
  const retire = useMutation({ mutationFn: () => setQuestionRetired(qc, courseId, question.id, true), onSuccess: onClose })
  const takeOut = useMutation({
    mutationFn: (u: QuestionUse) => removeQuizItem(qc, u.class_id, u.quiz_id, question.id),
    onSettled: () => qc.invalidateQueries({ queryKey: questionUsesKey(courseId, question.id) }),
  })
  const list = uses.data ?? []
  const busy = remove.isPending || retire.isPending || takeOut.isPending
  // One action's error at a time: the latest one.
  const clear = () => {
    remove.reset()
    retire.reset()
    takeOut.reset()
  }
  const failure = remove.error ?? retire.error ?? takeOut.error
  const text = excerptText(question.excerpt).slice(0, 120)
  return (
    <Modal
      testId="bank-delete"
      open
      onClose={onClose}
      busy={busy}
      title={t('questions.deleteTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="bank-delete-cancel" variant="ghost" disabled={busy} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          {list.length > 0 && !retired && (
            <Button testId="bank-delete-retire" variant="secondary" loading={retire.isPending} onClick={() => {
                clear()
                retire.mutate()
              }}>
              {t('questions.retire')}
            </Button>
          )}
          <Button testId="bank-delete-submit" variant="danger" disabled={owner && (uses.isPending || uses.isError || list.length > 0)} loading={remove.isPending} onClick={() => {
              clear()
              remove.mutate()
            }}>
            {t('common.delete')}
          </Button>
        </>
      }
    >
      <p data-testid="bank-delete-message" dir="auto" className="text-sm text-fg-muted">
        {list.length > 0 ? text : `${text} — ${t('questions.deleteBody')}`}
      </p>
      {owner && uses.isPending && <SkeletonText testId="bank-delete-loading" lines={2} />}
      {owner && uses.isError && <FormError testId="bank-delete-uses-error" message={t(errorMessageKey(uses.error))} />}
      {list.length > 0 && (
        <div data-testid="bank-delete-uses" className="mt-3 flex flex-col gap-2">
          <p data-testid="bank-delete-uses-hint" className="text-sm font-medium">
            {t('questions.usedBy')}
          </p>
          <ul data-testid="bank-delete-uses-list" className="flex flex-col divide-y divide-border">
            {list.map((u) => {
              const id = `bank-delete-use-${u.quiz_id}`
              return (
                <li key={u.quiz_id} data-testid={id} className="flex flex-wrap items-center gap-2 py-2">
                  <span data-testid={`${id}-text`} dir="auto" className="min-w-0 flex-1 basis-40 text-sm">
                    {u.title} · {u.class_title}
                  </span>
                  {u.opened ? (
                    <Badge testId={`${id}-opened`} tone="warning">
                      {t('questions.useOpened')}
                    </Badge>
                  ) : u.org_id !== orgId ? (
                    <Badge testId={`${id}-elsewhere`}>{t('questions.useElsewhere')}</Badge>
                  ) : (
                    <Button testId={`${id}-take-out`} variant="secondary" size="sm" disabled={busy} loading={takeOut.isPending && takeOut.variables?.quiz_id === u.quiz_id} onClick={() => {
                        clear()
                        takeOut.mutate(u)
                      }}>
                      {t('questions.takeOut')}
                    </Button>
                  )}
                </li>
              )
            })}
          </ul>
        </div>
      )}
      {failure && <FormError testId="bank-delete-error" message={t(errorMessageKey(failure, QUESTION_ERRORS))} />}
    </Modal>
  )
}
