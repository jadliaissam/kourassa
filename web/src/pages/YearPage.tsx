import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { BackLink, ConfirmModal, FormError, PeriodFields, PeriodText } from '../admin/period-ui'
import {
  createSemester,
  deleteYear,
  periodError,
  updateYear,
  yearsQuery,
  type Period,
  type Semester,
  type Year,
} from '../admin/years-api'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { useToast } from '../ui/toast-context'

const route = getRouteApi('/admin/orgs/$orgId/years/$yearId')

const periodOf = (p: Period): Period => ({ label: p.label, starts_on: p.starts_on, ends_on: p.ends_on })

export function YearPage() {
  const { t } = useI18n()
  const { orgId, yearId } = route.useParams()
  const years = useQuery(yearsQuery(orgId))
  const year = years.data?.find((y) => y.id === yearId)

  return (
    <AdminShell active="orgs">
      <BackLink testId="year-back" to="/admin/orgs/$orgId/years" params={{ orgId }}>
        {t('years.title')}
      </BackLink>
      {years.isPending ? (
        <SkeletonText testId="year-loading" lines={4} />
      ) : years.isError ? (
        <FormError testId="year-error" message={t(errorMessageKey(years.error))} />
      ) : !year ? (
        <EmptyState testId="year-missing" icon="calendar" title={t('year.missing')} />
      ) : (
        <YearDetail key={year.id} orgId={orgId} year={year} />
      )}
    </AdminShell>
  )
}

function YearDetail({ orgId, year }: { orgId: string; year: Year }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const toast = useToast()
  const saved = periodOf(year)
  const [draft, setDraft] = useState(saved)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [creating, setCreating] = useState(false)
  const dirty = JSON.stringify(draft) !== JSON.stringify(saved)

  // Owner rule: after an edit, the item's detail page (this one).
  const save = useMutation({
    mutationFn: () => updateYear(queryClient, orgId, year.id, { ...draft, label: draft.label.trim() }),
    onSuccess: (y) => {
      setDraft(periodOf(y))
      toast.push({ kind: 'success', message: t('year.saved') })
    },
  })
  // Owner rule: after a delete, the list without filters.
  const remove = useMutation({
    mutationFn: () => deleteYear(queryClient, orgId, year.id),
    onSuccess: async (finish) => {
      toast.push({ kind: 'success', message: t('year.deleted') })
      await navigate({ to: '/admin/orgs/$orgId/years', params: { orgId } })
      finish()
    },
    onError: (err) => {
      setConfirmDelete(false)
      toast.push({ kind: 'error', message: t(periodError(err)!.key) })
    },
  })
  const err = periodError(save.error)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (dirty && !save.isPending) save.mutate()
  }

  return (
    <>
      <PageHeader
        testId="year-header"
        title={year.label}
        actions={
          <Button testId="year-delete" variant="secondary" disabled={dirty} onClick={() => setConfirmDelete(true)}>
            {t('common.delete')}
          </Button>
        }
      />
      <form data-testid="year-form" onSubmit={submit} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
        <PeriodFields
          testId="year"
          value={draft}
          onChange={setDraft}
          labelHint={t('year.labelHint')}
          error={err && { field: err.field, message: t(err.key) }}
        />
        {err && err.field === null && <FormError testId="year-save-error" message={t(err.key)} />}
        <div data-testid="year-actions" className="flex justify-end gap-2">
          <Button testId="year-reset" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setDraft(saved)}>
            {t('common.cancel')}
          </Button>
          <Button testId="year-save" type="submit" disabled={!dirty} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      </form>

      <section data-testid="semesters" className="mt-8">
        <div data-testid="semesters-heading" className="mb-3 flex items-center justify-between gap-3">
          <h2 data-testid="semesters-title" className="text-lg font-semibold tracking-tight">
            {t('semesters.title')}
          </h2>
          <Button testId="semesters-new" size="sm" onClick={() => setCreating(true)}>
            <Icon testId="semesters-new-icon" name="plus" className="size-4" />
            {t('semesters.new')}
          </Button>
        </div>
        <Table<Semester>
          testId="semesters-table"
          caption={t('semesters.title')}
          rows={year.semesters}
          rowKey={(s) => s.id}
          empty={<EmptyState testId="semesters-empty" icon="calendar" title={t('semesters.empty')} />}
          columns={[
            {
              key: 'label',
              header: t('semesters.col.label'),
              cell: (s) => (
                <Link
                  data-testid={`semesters-link-${s.id}`}
                  to="/admin/orgs/$orgId/years/$yearId/semesters/$semesterId"
                  params={{ orgId, yearId: year.id, semesterId: s.id }}
                  className="font-medium text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                >
                  {s.label}
                </Link>
              ),
            },
            { key: 'dates', header: t('years.col.dates'), cell: (s) => <PeriodText testId={`semesters-dates-${s.id}`} starts={s.starts_on} ends={s.ends_on} /> },
          ]}
        />
      </section>

      <ConfirmModal
        testId="year-delete-confirm"
        open={confirmDelete}
        title={t('year.delete.title')}
        body={t(year.semesters.length ? 'period.error.year_has_semesters' : 'year.delete.body')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        disabled={year.semesters.length > 0}
        onConfirm={() => remove.mutate()}
        onClose={() => setConfirmDelete(false)}
      />
      <CreateSemesterModal orgId={orgId} year={year} open={creating} onClose={() => setCreating(false)} />
    </>
  )
}

function CreateSemesterModal({ orgId, year, open, onClose }: { orgId: string; year: Year; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const empty: Period = { label: '', starts_on: '', ends_on: '' }
  const [period, setPeriod] = useState(empty)
  // Owner rule: after a create, the list (the year page, where semesters are listed).
  const create = useMutation({
    mutationFn: () => createSemester(queryClient, orgId, year.id, { ...period, label: period.label.trim() }),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('semester.created') })
      close()
    },
  })
  const err = periodError(create.error)

  function close() {
    setPeriod(empty)
    create.reset()
    onClose()
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!create.isPending) create.mutate()
  }

  return (
    <Modal
      testId="semester-create"
      open={open}
      onClose={close}
      title={t('semester.create.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="semester-create-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="semester-create-submit" type="submit" form="semester-create-form" loading={create.isPending}>
            {t('common.create')}
          </Button>
        </>
      }
    >
      <form id="semester-create-form" data-testid="semester-create-form" onSubmit={submit} className="flex flex-col gap-4">
        <p data-testid="semester-create-within" className="text-sm text-fg-muted">
          {t('semester.within', { year: year.label })} <PeriodText testId="semester-create-year-dates" starts={year.starts_on} ends={year.ends_on} />
        </p>
        <PeriodFields
          testId="semester-create"
          value={period}
          onChange={setPeriod}
          labelHint={t('semester.labelHint')}
          error={err && { field: err.field, message: t(err.key) }}
        />
        {err && err.field === null && <FormError testId="semester-create-error" message={t(err.key)} />}
      </form>
    </Modal>
  )
}
