// A presentation in the gradebook (PR-T05, docs/specs/presentations.md,
// "Gradebook"): its marks become a gradebook column on 20 (each assigned
// student's total over the maximum, once every category is marked). Several
// presentations may feed one column, their mean. The column has the
// gradebook's own switches: counted in the averages (FinalSwitch) and
// published to the students, apart from the marks' own publication above.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Checkbox } from '../ui/Checkbox'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'
import { FinalSwitch } from '../workspace/FinalSwitch'
import { COLUMN_TITLE_MAX, GRADEBOOK_ERRORS, gradebookQuery, publishGrades, unpublishGrades } from '../workspace/gradebook-api'
import { gradingQuery } from '../workspace/grading-api'
import {
  PRESENTATION_ERRORS,
  presentationsKey,
  removePresentationGradebook,
  setPresentationGradebook,
  type GradebookInput,
  type Presentation,
} from '../workspace/presentations-api'

const NEW = ''

export function PresentationGradebook({ classId, p, readOnly }: { classId: string; p: Presentation; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const { orgId } = useParams({ strict: false }) as { orgId?: string }
  const grading = useQuery(gradingQuery(classId))
  const book = useQuery(gradebookQuery(classId))
  const categories = grading.data?.categories ?? []
  const link = p.gradebook ?? null
  // The column as the gradebook has it now (its switches change there too).
  const column = link ? book.data?.columns.find((c) => c.id === link.column_id) : undefined
  // The class's other presentation columns, to gather several presentations in one.
  const shared = (book.data?.columns ?? []).filter((c) => c.presentation && c.id !== link?.column_id)
  const [target, setTarget] = useState(NEW)
  const [title, setTitle] = useState(p.title)
  const [category, setCategory] = useState<string | null>(null)
  const [asking, setAsking] = useState<'remove' | 'withdraw' | 'ungraded' | null>(null)
  const picked = category ?? categories[0]?.id ?? ''
  const reread = () => void qc.invalidateQueries({ queryKey: presentationsKey(classId) })

  const add = useMutation({
    mutationFn: () => {
      const input: GradebookInput = target !== NEW ? { column_id: target } : { title: title.trim() || p.title, category_id: picked || null }
      return setPresentationGradebook(qc, classId, p.id, input)
    },
    onSuccess: () => toast.push({ kind: 'success', message: t('presentations.gradebook.added') }),
  })
  const remove = useMutation({
    mutationFn: () => removePresentationGradebook(qc, classId, p.id),
    onSuccess: () => {
      setAsking(null)
      toast.push({ kind: 'success', message: t('presentations.gradebook.removed') })
    },
  })
  const publish = useMutation({
    mutationFn: async ({ on, confirmUngraded }: { on: boolean; confirmUngraded?: boolean }) => {
      if (on) await publishGrades(qc, classId, [link!.column_id], confirmUngraded)
      else await unpublishGrades(qc, classId, [link!.column_id])
      return on
    },
    onSuccess: (on) => {
      setAsking(null)
      reread()
      toast.push({ kind: 'success', message: t(on ? 'presentations.gradebook.publishedToast' : 'presentations.gradebook.withdrawnToast') })
    },
    onError: (err) => {
      if (isApiError(err) && err.code === 'ungraded_work') setAsking('ungraded')
      else {
        setAsking(null)
        toast.push({ kind: 'error', message: t(errorMessageKey(err, GRADEBOOK_ERRORS)) })
      }
    },
  })
  const busy = add.isPending || remove.isPending || grading.isPending || book.isPending
  const published = column ? column.published_at : (link?.published_at ?? null)

  return (
    <Card testId="presentation-gradebook" as="section" aria-labelledby="presentation-gradebook-title" className="flex flex-col gap-3">
      <div data-testid="presentation-gradebook-head" className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="presentation-gradebook-title" data-testid="presentation-gradebook-title" className="text-title-3">
          {t('presentations.gradebook.title')}
        </h3>
        {link && (
          <Badge testId="presentation-gradebook-state" tone={published ? 'success' : 'neutral'}>
            {published ? t('presentations.gradebook.published', { date: fmt.dateTime(published, 'short') }) : t('presentations.gradebook.draft')}
          </Badge>
        )}
      </div>
      <p data-testid="presentation-gradebook-hint" className="text-body-sm text-fg-muted">
        {t('presentations.gradebook.hint')}
      </p>
      {link ? (
        <>
          <p data-testid="presentation-gradebook-column" dir="auto" className="text-body-sm font-medium">
            {t('presentations.gradebook.in', { title: column?.title ?? link.title })}
            {link.presentations > 1 && (
              <span data-testid="presentation-gradebook-shared" className="text-fg-muted">
                {' · '}
                {t('presentations.gradebook.shared', { count: link.presentations })}
              </span>
            )}
          </p>
          <FinalSwitch testId="presentation-gradebook-final" classId={classId} columnId={link.column_id} readOnly={readOnly} onChanged={reread} />
          {column && (
            <Switch
              testId="presentation-gradebook-publish"
              label={t('presentations.gradebook.publish')}
              hint={t('presentations.gradebook.publishHint')}
              checked={published !== null}
              disabled={readOnly || publish.isPending}
              onChange={(e) => {
                if (e.target.checked) publish.mutate({ on: true })
                else setAsking('withdraw')
              }}
            />
          )}
          <div data-testid="presentation-gradebook-foot" className="flex flex-wrap items-center justify-between gap-2">
            {orgId && (
              <p data-testid="presentation-gradebook-where" className="text-body-sm text-fg-muted">
                {t('presentations.gradebook.where')}{' '}
                <Link data-testid="presentation-gradebook-link" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'grades' }} className="font-medium text-accent hover:underline">
                  {t('presentations.gradebook.link')}
                </Link>
              </p>
            )}
            {!readOnly && (
              <Button testId="presentation-gradebook-remove" size="sm" variant="danger-outline" icon="trash" onClick={() => setAsking('remove')}>
                {t('presentations.gradebook.remove')}
              </Button>
            )}
          </div>
        </>
      ) : (
        <>
          <Checkbox
            testId="presentation-gradebook-on"
            label={t('presentations.gradebook.on')}
            checked={false}
            disabled={readOnly || busy || (target === NEW && title.trim() === '')}
            onChange={(e) => {
              add.reset()
              if (e.target.checked) add.mutate()
            }}
          />
          {!readOnly && (
            <div data-testid="presentation-gradebook-fields" className="grid gap-3 sm:grid-cols-2">
              {shared.length > 0 && (
                <Select
                  testId="presentation-gradebook-target"
                  label={t('presentations.gradebook.column')}
                  value={target}
                  disabled={busy}
                  options={[{ value: NEW, label: t('presentations.gradebook.newColumn') }, ...shared.map((c) => ({ value: c.id, label: c.title }))]}
                  onChange={(e) => setTarget(e.target.value)}
                />
              )}
              {target === NEW && (
                <Input
                  testId="presentation-gradebook-name"
                  label={t('presentations.gradebook.columnTitle')}
                  dir="auto"
                  value={title}
                  maxLength={COLUMN_TITLE_MAX}
                  disabled={busy}
                  onChange={(e) => setTitle(e.target.value)}
                />
              )}
              {target === NEW && (
                <Select
                  testId="presentation-gradebook-category"
                  label={t('presentations.gradebook.category')}
                  value={picked}
                  disabled={busy}
                  options={[...categories.map((c) => ({ value: c.id, label: c.name })), { value: '', label: t('presentations.gradebook.noCategory') }]}
                  onChange={(e) => setCategory(e.target.value)}
                />
              )}
            </div>
          )}
        </>
      )}
      {add.isError && <FormError testId="presentation-gradebook-error" message={t(errorMessageKey(add.error, PRESENTATION_ERRORS))} />}
      {(grading.isError || book.isError) && <FormError testId="presentation-gradebook-load-error" message={t(errorMessageKey(grading.error ?? book.error, GRADEBOOK_ERRORS))} />}
      <ConfirmModal
        testId="presentation-gradebook-remove-confirm"
        open={asking === 'remove'}
        title={t('presentations.gradebook.removeTitle', { title: p.title })}
        body={t('presentations.gradebook.removeBody')}
        confirmLabel={t('presentations.gradebook.remove')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, PRESENTATION_ERRORS)) : undefined}
        onConfirm={() => remove.mutate()}
        onClose={() => {
          setAsking(null)
          remove.reset()
        }}
      />
      <ConfirmModal
        testId="presentation-gradebook-publish-confirm"
        open={asking === 'withdraw' || asking === 'ungraded'}
        title={asking === 'withdraw' ? t('gradebook.publish.withdrawTitle', { title: column?.title ?? link?.title ?? '' }) : t('gradebook.publish.open')}
        body={asking === 'withdraw' ? t('gradebook.publish.withdrawBody') : t('gradebook.publish.ungraded')}
        confirmLabel={asking === 'withdraw' ? t('gradebook.publish.withdraw') : t('gradebook.publish.confirmUngraded')}
        pending={publish.isPending}
        onConfirm={() => publish.mutate(asking === 'withdraw' ? { on: false } : { on: true, confirmUngraded: true })}
        onClose={() => setAsking(null)}
      />
    </Card>
  )
}
