// A rubric attached to an assignment or an essay/code question (M5-T03b):
// none (a picker of the professor's rubrics, the link to "Grilles"), or the
// attached snapshot read only (criteria × levels, total, a warning when its
// total differs from the item's points, what became of its library rubric),
// with "Remplacer" and "Retirer" until the item is graded. Spec:
// docs/specs/rubrics.md (Attaching a rubric).
import { useMutation, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState, type FormEvent, type ReactNode } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { RUBRIC_ATTACH_ERRORS, rubricsQuery, type AttachedRubric, type RubricAttachment } from '../workspace/rubrics-api'

export interface RubricAttachProps {
  /** The section's testid; its parts are `${testId}-…`. */
  testId: string
  orgId: string
  item: 'assignment' | 'question'
  rubric: AttachedRubric | null
  /** The item is graded: the rubric is no longer detached or replaced. */
  graded: boolean
  /** The item's points (a question: its default points). */
  itemPoints: number
  readOnly: boolean
  /** Attaches (an id) or detaches (null). */
  onSet: (rubricId: string | null) => Promise<RubricAttachment>
  /** Reads the item again (after a refusal saying it is graded). */
  onStale: () => void
  /** Shown at the section's end (the assignment's "Montrer la grille", M5-T05). */
  children?: ReactNode
}

export function RubricAttach({ testId: p, orgId, item, rubric, graded, itemPoints, readOnly, onSet, onStale, children }: RubricAttachProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  // Replacing: the picker shown over the attached rubric.
  const [picking, setPicking] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const set = useMutation({
    mutationFn: (id: string | null) => onSet(id),
    onSuccess: (_, id) => {
      setPicking(false)
      setConfirming(false)
      toast.push({ kind: 'success', message: t(id === null ? 'rubricAttach.detached' : 'rubricAttach.attached') })
    },
    onError: (err) => {
      setConfirming(false)
      if (isApiError(err) && err.code === 'rubric_in_use') onStale()
    },
  })
  const pts = (n: number) => fmt.number(n, { maximumFractionDigits: 2 })
  const locked = graded && rubric !== null
  return (
    <section data-testid={p} aria-labelledby={`${p}-title`} className="flex flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid={`${p}-heading`} className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id={`${p}-title`} data-testid={`${p}-title`} className="font-semibold">
          {t('rubricAttach.title')}
        </h2>
        {!readOnly && (
          <Link data-testid={`${p}-library`} to="/workspace/$orgId/rubrics" params={{ orgId }} className="text-sm font-medium text-accent hover:underline">
            {t('rubricAttach.library')}
          </Link>
        )}
      </div>
      {rubric === null ? (
        readOnly ? (
          <p data-testid={`${p}-none`} className="text-sm text-fg-muted">
            {t('rubricAttach.none')}
          </p>
        ) : (
          <>
            <p data-testid={`${p}-hint`} className="text-sm text-fg-muted">
              {t(item === 'assignment' ? 'rubricAttach.hint.assignment' : 'rubricAttach.hint.question')}
            </p>
            <Picker testId={p} busy={set.isPending} submitLabel={t('rubricAttach.attach')} onPick={(id) => set.mutate(id)} />
          </>
        )
      ) : (
        <>
          <div data-testid={`${p}-summary`} className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
            <span data-testid={`${p}-name`} dir="auto" className="font-medium">
              {rubric.title}
            </span>
            <span data-testid={`${p}-total`} className="text-sm tabular-nums text-fg-muted">
              {t('rubric.total', { points: pts(rubric.total_points) })}
            </span>
          </div>
          <p data-testid={`${p}-attached-on`} className="text-xs text-fg-muted">
            {t('rubricAttach.attachedOn', { date: fmt.dateTime(rubric.attached_at, 'short') })}
          </p>
          {rubric.description !== '' && (
            <p data-testid={`${p}-description`} dir="auto" className="whitespace-pre-wrap text-sm">
              {rubric.description}
            </p>
          )}
          <Mismatch testId={`${p}-mismatch`} item={item} total={rubric.total_points} points={itemPoints} />
          <ol data-testid={`${p}-criteria`} className="flex flex-col gap-2">
            {rubric.criteria.map((c, i) => {
              const id = `${p}-c${i}`
              const max = c.levels.reduce((m, l) => Math.max(m, l.points), 0)
              return (
                <li key={c.id} data-testid={id} className="flex flex-col gap-2 rounded-xl border border-border p-3">
                  <div data-testid={`${id}-head`} className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
                    <span data-testid={`${id}-title`} dir="auto" className="text-sm font-medium">
                      {c.title}
                    </span>
                    <span data-testid={`${id}-max`} className="text-xs tabular-nums text-fg-muted">
                      {t('rubric.criterion.max', { points: pts(max) })}
                    </span>
                  </div>
                  {c.description !== '' && (
                    <p data-testid={`${id}-description`} dir="auto" className="whitespace-pre-wrap text-xs text-fg-muted">
                      {c.description}
                    </p>
                  )}
                  <ul data-testid={`${id}-levels`} aria-label={t('rubric.levels')} className="flex flex-wrap gap-2">
                    {c.levels.map((l, j) => (
                      <li key={l.id} data-testid={`${id}-l${j}`} className="flex min-w-32 flex-1 flex-col gap-0.5 rounded-lg bg-surface-muted px-3 py-2">
                        <span data-testid={`${id}-l${j}-title`} dir="auto" className="text-sm">
                          {l.title}
                        </span>
                        <span data-testid={`${id}-l${j}-points`} className="text-xs tabular-nums text-fg-muted">
                          {t('rubric.points', { points: pts(l.points) })}
                        </span>
                        {l.description !== '' && (
                          <span data-testid={`${id}-l${j}-description`} dir="auto" className="whitespace-pre-wrap text-xs text-fg-muted">
                            {l.description}
                          </span>
                        )}
                      </li>
                    ))}
                  </ul>
                </li>
              )
            })}
          </ol>
          {rubric.source !== 'same' && (
            <div data-testid={`${p}-source`} className="flex flex-wrap items-center gap-2 text-sm text-fg-muted">
              <span data-testid={`${p}-source-text`}>
                {rubric.source === 'changed'
                  ? t('rubricAttach.source.changed', { date: fmt.dateTime(rubric.attached_at, 'short') })
                  : t('rubricAttach.source.deleted')}
              </span>
              {rubric.source === 'changed' && !readOnly && !locked && (
                <Button testId={`${p}-refresh`} variant="ghost" size="sm" loading={set.isPending && set.variables === rubric.source_id} disabled={set.isPending} onClick={() => set.mutate(rubric.source_id)}>
                  {t('rubricAttach.refresh')}
                </Button>
              )}
            </div>
          )}
          {!readOnly && (
            <>
              {locked && (
                <p data-testid={`${p}-locked`} id={`${p}-locked`} className="text-sm text-fg-muted">
                  {t(item === 'assignment' ? 'rubricAttach.locked.assignment' : 'rubricAttach.locked.question')}
                </p>
              )}
              {picking ? (
                <Picker
                  testId={`${p}-replace`}
                  busy={set.isPending}
                  exclude={rubric.source}
                  current={rubric.source_id}
                  submitLabel={t('rubricAttach.replaceSubmit')}
                  onPick={(id) => set.mutate(id)}
                  onCancel={() => {
                    setPicking(false)
                    set.reset()
                  }}
                />
              ) : (
                <div data-testid={`${p}-actions`} className="flex flex-wrap gap-2">
                  <Button testId={`${p}-replace-open`} variant="secondary" size="sm" disabled={locked || set.isPending} aria-describedby={locked ? `${p}-locked` : undefined} onClick={() => setPicking(true)}>
                    {t('rubricAttach.replace')}
                  </Button>
                  <Button testId={`${p}-detach`} variant="ghost" size="sm" disabled={locked || set.isPending} aria-describedby={locked ? `${p}-locked` : undefined} onClick={() => setConfirming(true)}>
                    {t('rubricAttach.detach')}
                  </Button>
                </div>
              )}
            </>
          )}
          {confirming && (
            <Modal
              testId={`${p}-detach-confirm`}
              open
              busy={set.isPending}
              onClose={() => setConfirming(false)}
              title={t('rubricAttach.detachTitle')}
              closeLabel={t('common.close')}
              footer={
                <>
                  <Button testId={`${p}-detach-cancel`} variant="ghost" disabled={set.isPending} onClick={() => setConfirming(false)}>
                    {t('common.cancel')}
                  </Button>
                  <Button testId={`${p}-detach-submit`} variant="danger" loading={set.isPending} onClick={() => set.mutate(null)}>
                    {t('rubricAttach.detach')}
                  </Button>
                </>
              }
            >
              <p data-testid={`${p}-detach-message`} className="text-sm">
                {t(rubric.source === 'deleted' ? 'rubricAttach.detachDeleted' : 'rubricAttach.detachBody')}
              </p>
            </Modal>
          )}
        </>
      )}
      {set.isError && <FormError testId={`${p}-error`} message={t(errorMessageKey(set.error, RUBRIC_ATTACH_ERRORS))} />}
      {children}
    </section>
  )
}

/** The rubric's total against the item's points: equal, nothing; otherwise what the grade will be. */
function Mismatch({ testId, item, total, points }: { testId: string; item: 'assignment' | 'question'; total: number; points: number }) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (Math.abs(total - points) < 0.005) return null
  const args = { total: fmt.number(total, { maximumFractionDigits: 2 }), points: fmt.number(points, { maximumFractionDigits: 2 }) }
  const key =
    total > points
      ? item === 'assignment'
        ? 'rubricAttach.over.assignment'
        : 'rubricAttach.over.question'
      : item === 'assignment'
        ? 'rubricAttach.under.assignment'
        : 'rubricAttach.under.question'
  return (
    <p data-testid={testId} role="note" className="rounded-lg border border-warning/40 bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
      {t(key, args)}
      {item === 'question' && (
        <span data-testid={`${testId}-quiz`} className="block text-xs">
          {t('rubricAttach.quizPoints')}
        </span>
      )}
    </p>
  )
}

/**
 * The professor's rubrics to pick from (title and total), and the button
 * that attaches the one picked. A replace leaves out the attached rubric
 * while its library version is the same (attaching it again changes
 * nothing).
 */
function Picker({
  testId,
  busy,
  submitLabel,
  onPick,
  onCancel,
  current,
  exclude,
}: {
  testId: string
  busy: boolean
  submitLabel: string
  onPick: (id: string) => void
  onCancel?: () => void
  current?: string
  exclude?: AttachedRubric['source']
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const list = useQuery(rubricsQuery)
  const [choice, setChoice] = useState('')
  if (list.isPending) return <SkeletonText testId={`${testId}-loading`} lines={2} />
  if (list.isError) return <FormError testId={`${testId}-load-error`} message={t(errorMessageKey(list.error))} />
  const options = list.data.filter((r) => !(r.id === current && exclude === 'same'))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (choice !== '' && !busy) onPick(choice)
  }
  return (
    <form data-testid={`${testId}-form`} noValidate onSubmit={submit} className="flex flex-col gap-2">
      {options.length === 0 ? (
        <p data-testid={`${testId}-empty`} className="text-sm text-fg-muted">
          {t('rubricAttach.empty')}
        </p>
      ) : (
        <div data-testid={`${testId}-row`} className="flex flex-wrap items-end gap-2">
          <div data-testid={`${testId}-select`} className="min-w-56 flex-1">
            <Select
              testId={`${testId}-picker`}
              label={t('rubricAttach.pick')}
              placeholder={t('rubricAttach.pickPlaceholder')}
              value={choice}
              disabled={busy}
              options={options.map((r) => ({ value: r.id, label: t('rubricAttach.option', { title: r.title, points: fmt.number(r.total_points, { maximumFractionDigits: 2 }) }) }))}
              onChange={(e) => setChoice(e.target.value)}
            />
          </div>
          <Button testId={`${testId}-submit`} type="submit" size="sm" disabled={choice === '' || busy} loading={busy}>
            {submitLabel}
          </Button>
        </div>
      )}
      {onCancel && (
        <div data-testid={`${testId}-cancel-row`}>
          <Button testId={`${testId}-cancel`} variant="ghost" size="sm" disabled={busy} onClick={onCancel}>
            {t('common.cancel')}
          </Button>
        </div>
      )}
    </form>
  )
}
