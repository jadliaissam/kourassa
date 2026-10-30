import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { orgQuery } from '../admin/orgs-api'
import { BackLink, FormError, PeriodFields, PeriodText } from '../admin/period-ui'
import { createYear, periodError, yearsQuery, type Period, type Year } from '../admin/years-api'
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

const route = getRouteApi('/admin/orgs/$orgId/years/')

const EMPTY: Period = { label: '', starts_on: '', ends_on: '' }

export function YearsPage() {
  const { t } = useI18n()
  const { orgId } = route.useParams()
  const org = useQuery(orgQuery(orgId))
  const years = useQuery(yearsQuery(orgId))
  const [creating, setCreating] = useState(false)

  return (
    <AdminShell active="orgs">
      <BackLink testId="years-back" to="/admin/orgs/$orgId" params={{ orgId }}>
        {org.data?.name ?? t('org.back')}
      </BackLink>
      <PageHeader
        testId="years-header"
        title={t('years.title')}
        description={t('years.description')}
        actions={
          <Button testId="years-new" onClick={() => setCreating(true)}>
            <Icon testId="years-new-icon" name="plus" className="size-4" />
            {t('years.new')}
          </Button>
        }
      />
      {years.isPending ? (
        <SkeletonText testId="years-loading" lines={3} />
      ) : years.isError ? (
        <FormError testId="years-error" message={t(errorMessageKey(years.error))} />
      ) : (
        <Table<Year>
          testId="years-table"
          caption={t('years.title')}
          rows={years.data}
          rowKey={(y) => y.id}
          empty={<EmptyState testId="years-empty" icon="calendar" title={t('years.empty.title')} description={t('years.empty.description')} />}
          columns={[
            {
              key: 'label',
              header: t('years.col.label'),
              cell: (y) => (
                <Link
                  data-testid={`years-link-${y.id}`}
                  to="/admin/orgs/$orgId/years/$yearId"
                  params={{ orgId, yearId: y.id }}
                  className="font-medium text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                >
                  {y.label}
                </Link>
              ),
            },
            { key: 'dates', header: t('years.col.dates'), cell: (y) => <PeriodText testId={`years-dates-${y.id}`} starts={y.starts_on} ends={y.ends_on} /> },
            { key: 'semesters', header: t('years.col.semesters'), align: 'end', cell: (y) => y.semesters.length },
          ]}
        />
      )}
      <CreateYearModal orgId={orgId} open={creating} onClose={() => setCreating(false)} />
    </AdminShell>
  )
}

function CreateYearModal({ orgId, open, onClose }: { orgId: string; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [period, setPeriod] = useState(EMPTY)
  const create = useMutation({
    mutationFn: () => createYear(queryClient, orgId, { ...period, label: period.label.trim() }),
    // Owner rule: after a create, back to the list (this page) without filters.
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('year.created') })
      close()
    },
  })
  const err = periodError(create.error)

  function close() {
    setPeriod(EMPTY)
    create.reset()
    onClose()
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!create.isPending) create.mutate()
  }

  return (
    <Modal
      testId="year-create"
      open={open}
      onClose={close}
      title={t('year.create.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="year-create-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="year-create-submit" type="submit" form="year-create-form" loading={create.isPending}>
            {t('common.create')}
          </Button>
        </>
      }
    >
      <form id="year-create-form" data-testid="year-create-form" onSubmit={submit} className="flex flex-col gap-4">
        <PeriodFields
          testId="year-create"
          value={period}
          onChange={setPeriod}
          labelHint={t('year.labelHint')}
          error={err && { field: err.field, message: t(err.key) }}
        />
        {err && err.field === null && <FormError testId="year-create-error" message={t(err.key)} />}
      </form>
    </Modal>
  )
}
