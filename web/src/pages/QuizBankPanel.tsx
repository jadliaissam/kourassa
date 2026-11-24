// The course bank as the quiz builder's panel (UX8-T03, QuizDetail "Banque du
// cours"): the tag chips with their counts, a type filter, a search over the
// loaded rows, "Ajouter" per question, and "Tirer N au hasard" which adds a
// draw (M10-T01c) of the questions of the chosen tag. A question already in
// the quiz leaves the list; a retired one is never offered (the bank's default
// list leaves them out). The draws' own picker keeps BankPicker.
import { keepPreviousData, useInfiniteQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { Menu, MenuItem } from '../ui/Menu'
import { SearchField } from '../ui/SearchField'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { bankQuery, excerptText, QUESTION_KINDS, type QuestionKind } from '../workspace/questions-api'
import type { BankRow } from './QuizBankPicker'
import { KIND_ICON, KIND_TONE, TILE_TONE } from './question-kind-ui'

const norm = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/** How many questions a draw from the panel picks, at most. */
const DRAW_PICK = 3

export function QuizBankPanel({
  testPrefix = 'quiz-bank',
  courseId,
  taken,
  full,
  drawFull,
  onAdd,
  onDraw,
  heading = true,
}: {
  testPrefix?: string
  courseId: string
  taken: string[]
  /** The quiz holds as many questions as it can. */
  full: boolean
  /** The quiz holds as many draws as it can. */
  drawFull: boolean
  onAdd: (row: BankRow) => void
  /** With a tag chosen: a draw of every question of the bank with that tag not yet in the quiz; returns how many it holds. */
  onDraw: (rows: BankRow[], tag: string) => number
  /** The "Banque du cours" heading (the phone's sheet has its own). */
  heading?: boolean
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  const [tag, setTag] = useState('')
  const [kind, setKind] = useState<QuestionKind | ''>('')
  const [search, setSearch] = useState('')
  const [drawing, setDrawing] = useState(false)
  const [drawError, setDrawError] = useState<unknown>(null)
  // The list stays while another filter's loads.
  const bank = useInfiniteQuery({ ...bankQuery(courseId, { tag: tag || undefined, kind: kind || undefined }), placeholderData: keepPreviousData })
  const first = bank.data?.pages[0]
  const tags = first?.tags ?? []
  const counts = first?.counts
  const countOf = (name: string) => counts?.tags.find((c) => c.tag === name)?.count
  const loaded = useMemo(() => (bank.data?.pages.flatMap((p) => p.questions) ?? []).filter((q) => !taken.includes(q.id)), [bank.data, taken])
  const rows = useMemo(() => {
    const needle = norm(search.trim())
    return needle ? loaded.filter((q) => norm(excerptText(q.excerpt)).includes(needle)) : loaded
  }, [loaded, search])
  // The draw's size: what the tag holds when the server counted it, else what is loaded.
  const tagTotal = tag ? (countOf(tag) ?? loaded.length) : 0
  const pick = Math.min(DRAW_PICK, Math.max(tagTotal, 1))
  const draw = async () => {
    setDrawing(true)
    setDrawError(null)
    try {
      // Every page of the tag, not only the ones on screen.
      let res: { data: typeof bank.data; hasNextPage: boolean } = bank
      while (res.hasNextPage) res = await bank.fetchNextPage()
      const all = (res.data?.pages.flatMap((p) => p.questions) ?? []).filter((q) => !taken.includes(q.id))
      const n = all.length > 0 ? onDraw(all, tag) : 0
      toast.push({ kind: n > 0 ? 'success' : 'info', message: n > 0 ? t('qbuild.bank.drawn', { count: Math.min(DRAW_PICK, n), total: n }) : t('qbuild.bank.drawNone') })
    } catch (e) {
      setDrawError(e)
    } finally {
      setDrawing(false)
    }
  }
  const kindLabel = kind ? t(`questions.kind.${kind}`) : t('qbuild.bank.type')
  return (
    <section data-testid={testPrefix} aria-labelledby={heading ? `${testPrefix}-title` : undefined} aria-label={heading ? undefined : t('quizzes.fromBank')} className={cn('flex flex-col gap-3', heading && 'rounded-2xl border border-border bg-surface p-4.5 shadow-sm')}>
      <div data-testid={`${testPrefix}-bar`} className="flex flex-wrap items-center gap-2.5">
        {heading && (
          <h2 id={`${testPrefix}-title`} data-testid={`${testPrefix}-title`} className="text-title-3">
            {t('quizzes.fromBank')}
          </h2>
        )}
        {counts && (
          <span data-testid={`${testPrefix}-count`} className="text-body-sm text-fg-muted">
            {t('qbuild.bank.count', { count: fmt.number(counts.active) })}
          </span>
        )}
        <span data-testid={`${testPrefix}-spacer`} className="flex-1" />
        <div data-testid={`${testPrefix}-search-wrap`} className="min-w-0 flex-[0_1_15rem] max-md:basis-full max-md:flex-1">
          <SearchField testId={`${testPrefix}-search`} label={t('qbuild.bank.search')} placeholder={t('qbuild.bank.searchPlaceholder')} value={search} onChange={setSearch} />
        </div>
      </div>
      <ChipRow testId={`${testPrefix}-tags`} label={t('qbuild.bank.tags')} className="max-md:px-0">
        <FilterChip testId={`${testPrefix}-tag-all`} pressed={tag === ''} count={counts?.active} onClick={() => setTag('')}>
          {t('qbuild.bank.all')}
        </FilterChip>
        {tags.map((name, i) => (
          <FilterChip key={name} testId={`${testPrefix}-tag-${i}`} pressed={tag === name} count={countOf(name)} onClick={() => setTag(tag === name ? '' : name)}>
            {name}
          </FilterChip>
        ))}
        <Menu
          testId={`${testPrefix}-type`}
          label={t('qbuild.bank.type')}
          triggerClassName={cn(
            'inline-flex min-h-8.5 shrink-0 items-center gap-1 rounded-pill border px-3 text-body-sm font-medium whitespace-nowrap',
            kind ? 'border-inverse bg-inverse text-inverse-fg' : 'border-border bg-surface text-fg hover:border-border-strong hover:bg-surface-subtle',
          )}
          trigger={
            <>
              {kindLabel}
              <Icon testId={`${testPrefix}-type-caret`} name="chevronDown" size={14} />
            </>
          }
        >
          {(close) => (
            <>
              <MenuItem close={close} testId={`${testPrefix}-type-all`} checked={kind === ''} onSelect={() => setKind('')}>
                {t('qbuild.bank.typeAll')}
              </MenuItem>
              {QUESTION_KINDS.map((k) => (
                <MenuItem key={k} close={close} testId={`${testPrefix}-type-${k}`} checked={kind === k} onSelect={() => setKind(k)}>
                  {t(`questions.kind.${k}`)}
                </MenuItem>
              ))}
            </>
          )}
        </Menu>
      </ChipRow>
      {drawError != null && <FormError testId={`${testPrefix}-add-error`} message={t(errorMessageKey(drawError))} />}
      {bank.isPending ? (
        <SkeletonText testId={`${testPrefix}-loading`} lines={3} />
      ) : bank.isError ? (
        <FormError testId={`${testPrefix}-error`} message={t(errorMessageKey(bank.error))} />
      ) : rows.length === 0 ? (
        <p data-testid={`${testPrefix}-empty`} className="text-body-sm text-fg-muted">
          {t(search.trim() ? 'qbuild.bank.noMatch' : 'quizzes.bankEmpty')}
        </p>
      ) : (
        <ul data-testid={`${testPrefix}-list`} className="flex flex-col">
          {rows.map((q) => {
            const id = `${testPrefix}-q-${q.id}`
            const text = excerptText(q.excerpt) || t('questions.untitled')
            return (
              <li key={q.id} data-testid={id} className="flex min-h-13.5 items-center gap-3 border-t border-divider py-1.5">
                <span data-testid={`${id}-tile`} aria-hidden="true" className={cn('flex size-7.5 shrink-0 items-center justify-center rounded-lg', TILE_TONE[KIND_TONE[q.kind]])}>
                  <Icon testId={`${id}-tile-icon`} name={KIND_ICON[q.kind]} size={15} />
                </span>
                <span data-testid={`${id}-main`} className="flex min-w-0 flex-1 flex-col">
                  <span data-testid={`${id}-text`} dir="auto" className="truncate text-body-sm">
                    {text}
                  </span>
                  <span data-testid={`${id}-meta`} className="truncate text-micro text-fg-muted">
                    <span data-testid={`${id}-kind`}>{t(`questions.kind.${q.kind}`)}</span>
                    {' · '}
                    <span data-testid={`${id}-points`}>{t('questions.pointsValue', { points: fmt.number(q.points) })}</span>
                    {q.tags[0] && ` · ${q.tags[0]}`}
                  </span>
                </span>
                <Button testId={`${id}-add`} variant="secondary" size="sm" icon="plus" disabled={full} aria-label={t('quizzes.addOf', { title: text })} onClick={() => onAdd(q)}>
                  {t('quizzes.add')}
                </Button>
              </li>
            )
          })}
        </ul>
      )}
      {bank.hasNextPage && (
        <div data-testid={`${testPrefix}-more`} className="flex justify-center">
          <Button testId={`${testPrefix}-load-more`} variant="secondary" size="sm" loading={bank.isFetchingNextPage} onClick={() => void bank.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
      <div data-testid={`${testPrefix}-footer`} className="flex justify-end border-t border-divider pt-3">
        <Button testId={`${testPrefix}-draw`} variant="secondary" size="sm" disabled={tag === '' || drawFull || tagTotal === 0 || bank.isPending} loading={drawing} onClick={() => void draw()}>
          {t('qbuild.bank.draw', { count: pick })}
        </Button>
      </div>
    </section>
  )
}
