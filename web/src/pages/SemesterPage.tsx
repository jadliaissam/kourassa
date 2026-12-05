import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { BackLink, ConfirmModal, FormError, PeriodFields, PeriodText } from '../admin/period-ui'
import { deleteSemester, periodError, updateSemester, yearsQuery, type Period, type Semester, type Year } from '../admin/years-api'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'

const route = getRouteApi('/admin/orgs/$orgId/years/$yearId/semesters/$semesterId')

const periodOf = (p: Period): Period => ({ label: p.label, starts_on: p.starts_on, ends_on: p.ends_on })

export function SemesterPage() {
  const { t } = useI18n()
  const { orgId, yearId, semesterId } = route.useParams()
  const years = useQuery(yearsQuery(orgId))
  const year = years.data?.find((y) => y.id === yearId)
  const semester = year?.semesters.find((s) => s.id === semesterId)

  return (
    <AdminShell active="orgs">
      <BackLink testId="semester-back" to="/admin/orgs/$orgId/years/$yearId" params={{ orgId, yearId }}>
        {year?.label ?? t('years.title')}
      </BackLink>
      {years.isPending ? (
        <SkeletonText testId="semester-loading" lines={3} />
      ) : years.isError ? (
        <FormError testId="semester-error" message={t(errorMessageKey(years.error))} />
      ) : !year || !semester ? (
        <EmptyState testId="semester-missing" icon="calendar" title={t('semester.missing')} />
      ) : (
        <SemesterDetail key={semester.id} orgId={orgId} year={year} semester={semester} />
      )}
    </AdminShell>
  )
}

function SemesterDetail({ orgId, year, semester }: { orgId: string; year: Year; semester: Semester }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const toast = useToast()
  const saved = periodOf(semester)
  const [draft, setDraft] = useState(saved)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const dirty = JSON.stringify(draft) !== JSON.stringify(saved)

  // Owner rule: after an edit, the item's detail page (this one).
  const save = useMutation({
    mutationFn: () => updateSemester(queryClient, orgId, year.id, semester.id, { ...draft, label: draft.label.trim() }),
    onSuccess: (s) => {
      setDraft(periodOf(s))
      toast.push({ kind: 'success', message: t('semester.saved') })
    },
  })
  // Owner rule: after a delete, the list (the year page, where semesters are listed).
  const remove = useMutation({
    mutationFn: () => deleteSemester(queryClient, orgId, year.id, semester.id),
    onSuccess: async (finish) => {
      toast.push({ kind: 'success', message: t('semester.deleted') })
      await navigate({ to: '/admin/orgs/$orgId/years/$yearId', params: { orgId, yearId: year.id } })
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
        testId="semester-header"
        title={semester.label}
        description={year.label}
        actions={
          <Button testId="semester-delete" variant="secondary" disabled={dirty} onClick={() => setConfirmDelete(true)}>
            {t('common.delete')}
          </Button>
        }
      />
      <form data-testid="semester-form" onSubmit={submit} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface px-4 py-3.5 md:p-4.5">
        <p data-testid="semester-within" className="text-sm text-fg-muted">
          {t('semester.within', { year: year.label })} <PeriodText testId="semester-year-dates" starts={year.starts_on} ends={year.ends_on} />
        </p>
        <PeriodFields
          testId="semester"
          value={draft}
          onChange={setDraft}
          labelHint={t('semester.labelHint')}
          error={err && { field: err.field, message: t(err.key) }}
        />
        {err && err.field === null && <FormError testId="semester-save-error" message={t(err.key)} />}
        <div data-testid="semester-actions" className="flex justify-end gap-2">
          <Button testId="semester-reset" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setDraft(saved)}>
            {t('common.cancel')}
          </Button>
          <Button testId="semester-save" type="submit" disabled={!dirty} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      </form>
      <ConfirmModal
        testId="semester-delete-confirm"
        open={confirmDelete}
        title={t('semester.delete.title')}
        body={t('semester.delete.body')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        onConfirm={() => remove.mutate()}
        onClose={() => setConfirmDelete(false)}
      />
    </>
  )
}
