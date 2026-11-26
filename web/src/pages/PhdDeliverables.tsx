// PhD publications and conferences (M13-T04b): the card on the student and the
// professor PhD detail pages. The supervisor and the linked student add and
// edit any entry, and each deletes only the entries its own side added; a
// co-supervisor and a read-only record only read.
// Spec: docs/specs/phd.md "Publications and conferences (M13-T04a)".
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { useI18n } from '../i18n/i18n-context'
import { Badge, StatusPill, type BadgeTone } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import {
  MAX_PHD_DELIVERABLES,
  PHD_DELIVERABLE_KINDS,
  PHD_DELIVERABLE_STATUSES,
  createPhdDeliverable,
  deletePhdDeliverable,
  phdDeliverableError,
  phdDeliverableHref,
  phdDeliverablesQuery,
  updatePhdDeliverable,
  type PhdDeliverable,
  type PhdDeliverableField,
  type PhdDeliverableInput,
  type PhdDeliverableKind,
  type PhdDeliverableStatus,
  type PhdParty,
} from '../workspace/phd-api'

const STATUS_TONE: Record<PhdDeliverableStatus, BadgeTone> = {
  draft: 'neutral',
  submitted: 'accent',
  accepted: 'success',
  published: 'success',
}

/** The form's values: everything as text. */
type FormValues = Record<PhdDeliverableField, string>

function formValues(d?: PhdDeliverable): FormValues {
  return {
    kind: d?.kind ?? 'journal',
    title: d?.title ?? '',
    venue: d?.venue ?? '',
    year: d?.year == null ? '' : String(d.year),
    status: d?.status ?? 'draft',
    doi_or_url: d?.doi_or_url ?? '',
    authors_text: d?.authors_text ?? '',
    notes_md: d?.notes_md ?? '',
  }
}

function toInput(v: FormValues): PhdDeliverableInput {
  return {
    ...v,
    kind: v.kind as PhdDeliverableKind,
    status: v.status as PhdDeliverableStatus,
    year: v.year.trim() === '' ? null : Number(v.year),
  }
}

/** A new entry, or the edit of `item`; an edit sends only the fields changed here. */
function DeliverableForm({
  testId,
  side,
  phdId,
  item,
  onClose,
}: {
  testId: string
  side: PhdParty
  phdId: string
  item?: PhdDeliverable
  onClose: () => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  // The entry as it was when the form opened: the other side's later changes are not overwritten.
  const [initial] = useState(() => formValues(item))
  const [values, setValues] = useState(initial)
  const [badYear, setBadYear] = useState(false)

  const save = useMutation({
    mutationFn: () => {
      const input = toInput(values)
      if (!item) return createPhdDeliverable(qc, side, phdId, input)
      const changed = Object.fromEntries(
        Object.entries(input).filter(([k]) => values[k as PhdDeliverableField] !== initial[k as PhdDeliverableField]),
      )
      return updatePhdDeliverable(qc, side, phdId, item.id, changed)
    },
    onSuccess: () => {
      toast.push({ kind: 'success', message: t(item ? 'phd.deliverables.saved' : 'phd.deliverables.created') })
      onClose()
    },
  })
  const err = save.isError ? phdDeliverableError(save.error) : null
  const errFor = (name: PhdDeliverableField) => (err?.field === name ? t(err.key) : undefined)

  const field = (name: PhdDeliverableField, suffix: string) => ({
    testId: `${testId}-${suffix}`,
    value: values[name],
    error: errFor(name),
    onChange: (e: { target: { value: string } }) => {
      const { value } = e.target
      setValues((v) => ({ ...v, [name]: value }))
    },
  })

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (save.isPending || values.title.trim() === '') return
    // Anything but digits would be sent as null and clear the year.
    const invalid = !/^\d*$/.test(values.year.trim())
    setBadYear(invalid)
    if (!invalid) save.mutate()
  }

  return (
    <form
      data-testid={`${testId}-form`}
      noValidate
      onSubmit={onSubmit}
      className="flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4"
    >
      <div data-testid={`${testId}-fields`} className="grid gap-3 sm:grid-cols-2">
        <Select
          {...field('kind', 'kind')}
          label={t('phd.deliverables.field.kind')}
          options={PHD_DELIVERABLE_KINDS.map((k) => ({ value: k, label: t(`phd.deliverables.kind.${k}`) }))}
        />
        <Select
          {...field('status', 'status')}
          label={t('phd.deliverables.field.status')}
          options={PHD_DELIVERABLE_STATUSES.map((s) => ({ value: s, label: t(`phd.deliverables.status.${s}`) }))}
        />
        <div data-testid={`${testId}-title-wrap`} className="sm:col-span-2">
          <Input {...field('title', 'title')} label={t('phd.deliverables.field.title')} dir="auto" required maxLength={300} />
        </div>
        <Input {...field('venue', 'venue')} label={t('phd.deliverables.field.venue')} dir="auto" maxLength={300} />
        <Input
          {...field('year', 'year')}
          label={t('phd.deliverables.field.year')}
          error={badYear ? t('phd.deliverables.error.year') : errFor('year')}
          dir="ltr"
          inputMode="numeric"
          maxLength={4}
        />
        <div data-testid={`${testId}-link-wrap`} className="sm:col-span-2">
          <Input
            {...field('doi_or_url', 'link')}
            label={t('phd.deliverables.field.link')}
            hint={t('phd.deliverables.field.linkHint')}
            dir="ltr"
            maxLength={500}
          />
        </div>
        <div data-testid={`${testId}-authors-wrap`} className="sm:col-span-2">
          <Input {...field('authors_text', 'authors')} label={t('phd.deliverables.field.authors')} dir="auto" maxLength={2000} />
        </div>
        <div data-testid={`${testId}-notes-wrap`} className="sm:col-span-2">
          <Textarea {...field('notes_md', 'notes')} label={t('phd.deliverables.field.notes')} dir="auto" rows={3} maxLength={10000} />
        </div>
      </div>
      {err && err.field === null && <FormError testId={`${testId}-error`} message={t(err.key)} />}
      <div data-testid={`${testId}-actions`} className="flex flex-wrap items-center justify-end gap-2">
        <Button testId={`${testId}-cancel`} type="button" variant="ghost" size="sm" onClick={onClose}>
          {t('phd.deliverables.cancel')}
        </Button>
        <Button
          testId={`${testId}-submit`}
          type="submit"
          variant="primary"
          size="sm"
          disabled={values.title.trim() === ''}
          loading={save.isPending}
        >
          {t(item ? 'phd.deliverables.save' : 'phd.deliverables.create')}
        </Button>
      </div>
    </form>
  )
}

function DeliverableDetails({ prefix, item }: { prefix: string; item: PhdDeliverable }) {
  const { t } = useI18n()
  const id = item.id
  const href = phdDeliverableHref(item.doi_or_url)

  return (
    <div data-testid={`${prefix}-info-${id}`} className="min-w-0 flex-1 space-y-1">
      <div data-testid={`${prefix}-head-${id}`} className="flex flex-wrap items-center gap-2">
        <h3 data-testid={`${prefix}-title-${id}`} dir="auto" className="min-w-0 font-medium wrap-anywhere text-fg">
          {item.title}
        </h3>
        <Badge testId={`${prefix}-kind-${id}`} tone="neutral" shape="tag">
          {t(`phd.deliverables.kind.${item.kind}`)}
        </Badge>
        <StatusPill testId={`${prefix}-status-${id}`} tone={STATUS_TONE[item.status]}>
          {t(`phd.deliverables.status.${item.status}`)}
        </StatusPill>
      </div>
      {item.authors_text && (
        <p data-testid={`${prefix}-authors-${id}`} dir="auto" className="text-body-sm wrap-anywhere text-fg-secondary">
          {item.authors_text}
        </p>
      )}
      {(item.venue || item.year !== null) && (
        <p data-testid={`${prefix}-where-${id}`} className="flex flex-wrap gap-2 text-body-sm text-fg-secondary">
          {item.venue && (
            <span data-testid={`${prefix}-venue-${id}`} dir="auto" className="min-w-0 wrap-anywhere">
              {item.venue}
            </span>
          )}
          {item.year !== null && (
            <span data-testid={`${prefix}-year-${id}`} dir="ltr" className="tabular-nums">
              {item.year}
            </span>
          )}
        </p>
      )}
      {item.doi_or_url && (
        <p data-testid={`${prefix}-link-wrap-${id}`} className="text-body-sm wrap-anywhere text-fg-secondary">
          {href ? (
            <a
              data-testid={`${prefix}-link-${id}`}
              href={href}
              target="_blank"
              rel="noopener noreferrer"
              dir="ltr"
              className="text-link hover:text-link-hover"
            >
              {item.doi_or_url}
            </a>
          ) : (
            <span data-testid={`${prefix}-link-text-${id}`} dir="ltr">
              {item.doi_or_url}
            </span>
          )}
        </p>
      )}
      {item.notes_md && (
        <p data-testid={`${prefix}-notes-${id}`} dir="auto" className="text-body-sm wrap-anywhere whitespace-pre-wrap text-fg-secondary">
          {item.notes_md}
        </p>
      )}
      <p data-testid={`${prefix}-added-by-${id}`} className="text-caption text-fg-muted">
        {t(`phd.deliverables.addedBy.${item.created_by_role}`)}
      </p>
    </div>
  )
}

/** `readOnly`: a co-supervisor, an archived or read-only record, or impersonation. */
export function PhdDeliverablesCard({ side, phdId, readOnly }: { side: PhdParty; phdId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const prefix = side === 'student' ? 'student-phd-deliverable' : 'phd-deliverable'

  const list = useQuery(phdDeliverablesQuery(side, phdId))
  const items = list.data ?? []
  const [creating, setCreating] = useState(false)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<PhdDeliverable | null>(null)
  const atLimit = items.length >= MAX_PHD_DELIVERABLES

  const remove = useMutation({
    mutationFn: (id: string) => deletePhdDeliverable(qc, side, phdId, id),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('phd.deliverables.deleted') })
      setDeleting(null)
    },
  })

  return (
    <Card testId={`${prefix}s-card`} as="section">
      <CardHeader
        testId={`${prefix}s-header`}
        title={t('phd.deliverables.title')}
        action={
          <div data-testid={`${prefix}s-header-actions`} className="flex items-center gap-2">
            <Badge testId={`${prefix}s-count`} tone="neutral">
              {t('phd.deliverables.count', { count: items.length, max: MAX_PHD_DELIVERABLES })}
            </Badge>
            {!readOnly && !atLimit && !creating && list.isSuccess && (
              <Button testId={`${prefix}-new`} variant="secondary" size="sm" icon="plus" onClick={() => setCreating(true)}>
                {t('phd.deliverables.add')}
              </Button>
            )}
          </div>
        }
        className="mb-3"
      />

      {!readOnly && atLimit && (
        <p data-testid={`${prefix}s-limit`} className="mb-3 text-body-sm text-fg-muted">
          {t('phd.deliverables.limitReached')}
        </p>
      )}

      {!readOnly && creating && (
        <div data-testid={`${prefix}-create-wrap`} className="mb-4">
          <DeliverableForm testId={`${prefix}-create`} side={side} phdId={phdId} onClose={() => setCreating(false)} />
        </div>
      )}

      {list.isPending ? (
        <SkeletonText testId={`${prefix}s-loading`} lines={3} />
      ) : list.isError ? (
        <FormError testId={`${prefix}s-error`} message={t(phdDeliverableError(list.error).key)} />
      ) : items.length === 0 ? (
        <p data-testid={`${prefix}s-empty`} className="text-body-sm text-fg-muted">
          {t('phd.deliverables.empty')}
        </p>
      ) : (
        <ul data-testid={`${prefix}s-list`} className="divide-y divide-divider">
          {items.map((d) => (
            <li key={d.id} data-testid={`${prefix}-${d.id}`} className="py-3 first:pt-0 last:pb-0">
              {!readOnly && editingId === d.id ? (
                <DeliverableForm
                  testId={`${prefix}-edit-${d.id}`}
                  side={side}
                  phdId={phdId}
                  item={d}
                  onClose={() => setEditingId(null)}
                />
              ) : (
                <div data-testid={`${prefix}-row-${d.id}`} className="flex flex-col gap-2 sm:flex-row sm:items-start">
                  <DeliverableDetails prefix={prefix} item={d} />
                  {!readOnly && (
                    <div data-testid={`${prefix}-actions-${d.id}`} className="flex shrink-0 items-center gap-1.5">
                      <Button testId={`${prefix}-edit-toggle-${d.id}`} variant="ghost" size="sm" onClick={() => setEditingId(d.id)}>
                        {t('phd.deliverables.edit')}
                      </Button>
                      {d.created_by_role === side && (
                        <Button
                          testId={`${prefix}-delete-${d.id}`}
                          variant="danger"
                          size="sm"
                          onClick={() => {
                            remove.reset()
                            setDeleting(d)
                          }}
                        >
                          {t('phd.deliverables.delete')}
                        </Button>
                      )}
                    </div>
                  )}
                </div>
              )}
            </li>
          ))}
        </ul>
      )}

      <ConfirmModal
        testId={`${prefix}-delete-modal`}
        open={!readOnly && deleting !== null}
        title={t('phd.deliverables.deleteTitle')}
        body={t('phd.deliverables.deleteBody', { title: deleting?.title ?? '' })}
        confirmLabel={t('phd.deliverables.delete')}
        pending={remove.isPending}
        error={remove.isError ? t(phdDeliverableError(remove.error).key) : undefined}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting.id)
        }}
        onClose={() => {
          remove.reset()
          setDeleting(null)
        }}
      />
    </Card>
  )
}
