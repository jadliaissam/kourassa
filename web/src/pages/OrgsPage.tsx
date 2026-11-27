import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { orgSaveError } from '../admin/org-form'
import { createOrg, orgKeys, orgsListQuery, slugify, timeZones, type Org, type OrgStatus } from '../admin/orgs-api'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { MediaImage } from '../ui/MediaImage'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { Skeleton } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { useToast } from '../ui/toast-context'

const route = getRouteApi('/admin/orgs/')

export function OrgsPage() {
  const { t } = useI18n()
  const status = route.useSearch().status ?? 'active'
  const navigate = useNavigate()
  const [creating, setCreating] = useState(false)
  const list = useInfiniteQuery(orgsListQuery(status))
  const orgs = list.data?.pages.flatMap((p) => p.orgs) ?? []

  return (
    <AdminShell active="orgs">
      <PageHeader
        testId="orgs-header"
        title={t('orgs.title')}
        description={t('orgs.description')}
        actions={
          <Button testId="orgs-new" onClick={() => setCreating(true)}>
            <Icon testId="orgs-new-icon" name="plus" className="size-4" />
            {t('orgs.new')}
          </Button>
        }
      />
      <div data-testid="orgs-toolbar" className="mb-4 max-w-48">
        <Select
          testId="orgs-status"
          label={t('orgs.status.label')}
          value={status}
          onChange={(e) => void navigate({ to: '/admin/orgs', search: { status: e.target.value as OrgStatus } })}
          options={(['active', 'archived', 'all'] as const).map((s) => ({ value: s, label: t(`orgs.status.${s}`) }))}
        />
      </div>

      {list.isPending ? (
        <div data-testid="orgs-loading" className="rounded-xl border border-border bg-surface p-4">
          <Skeleton testId="orgs-loading-line" className="h-8 w-full" />
        </div>
      ) : list.isError ? (
        <p data-testid="orgs-error" role="alert" className="rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg">
          {t(errorMessageKey(list.error))}
        </p>
      ) : (
        <Table<Org>
          testId="orgs-table"
          caption={t('orgs.caption')}
          rows={orgs}
          rowKey={(o) => o.slug}
          empty={
            <EmptyState
              testId="orgs-empty"
              icon="building"
              title={t(status === 'archived' ? 'orgs.emptyArchived.title' : 'orgs.empty.title')}
              description={status === 'archived' ? undefined : t('orgs.empty.description')}
            />
          }
          columns={[
            {
              key: 'name',
              header: t('orgs.col.name'),
              cell: (o) => (
                <span data-testid={`orgs-name-${o.slug}`} className="inline-flex items-center gap-2">
                  <MediaImage testId={`orgs-logo-${o.slug}`} url={o.logo_url} queryKey={orgKeys.list(status)} lazy className="size-7" />
                  <Link
                    data-testid={`orgs-link-${o.slug}`}
                    to="/admin/orgs/$orgId"
                    params={{ orgId: o.id }}
                    className="font-medium text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                  >
                    {o.name}
                  </Link>
                </span>
              ),
            },
            {
              key: 'slug',
              header: t('orgs.col.slug'),
              cell: (o) => (
                <code data-testid={`orgs-slug-${o.slug}`} dir="ltr" className="font-mono text-xs text-fg-muted">
                  {o.slug}
                </code>
              ),
            },
            { key: 'timezone', header: t('orgs.col.timezone'), cell: (o) => <bdi data-testid={`orgs-tz-${o.slug}`}>{o.timezone}</bdi> },
            { key: 'language', header: t('orgs.col.language'), cell: (o) => t(`language.${o.locale_default}`) },
            {
              key: 'status',
              header: t('orgs.col.status'),
              cell: (o) =>
                o.archived_at ? (
                  <Badge testId={`orgs-badge-${o.slug}`}>{t('orgs.badge.archived')}</Badge>
                ) : (
                  <Badge testId={`orgs-badge-${o.slug}`} tone="success">
                    {t('orgs.badge.active')}
                  </Badge>
                ),
            },
          ]}
        />
      )}
      {list.hasNextPage && (
        <div data-testid="orgs-more" className="mt-4 flex justify-center">
          <Button testId="orgs-load-more" variant="secondary" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
      <CreateOrgModal open={creating} onClose={() => setCreating(false)} />
    </AdminShell>
  )
}

function CreateOrgModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const toast = useToast()
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  // The slug follows the name until the admin edits it.
  const [slugEdited, setSlugEdited] = useState(false)
  const [timezone, setTimezone] = useState('Africa/Casablanca')
  const [locale, setLocale] = useState<'fr' | 'ar'>('fr')

  const create = useMutation({
    mutationFn: () => createOrg(queryClient, { name: name.trim(), slug: slug.trim(), timezone, locale_default: locale }),
    // Owner rule: after a create, the list without filters.
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('org.create.done') })
      close()
      void navigate({ to: '/admin/orgs', search: {} })
    },
  })
  const error = orgSaveError(create.error)

  function close() {
    setName('')
    setSlug('')
    setSlugEdited(false)
    setTimezone('Africa/Casablanca')
    setLocale('fr')
    create.reset()
    onClose()
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!create.isPending) create.mutate()
  }

  return (
    <Modal
      testId="org-create"
      open={open}
      onClose={close}
      title={t('org.create.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="org-create-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="org-create-submit" type="submit" form="org-create-form" loading={create.isPending}>
            {t('org.create.submit')}
          </Button>
        </>
      }
    >
      <form id="org-create-form" data-testid="org-create-form" onSubmit={submit} className="flex flex-col gap-4">
        <Input
          testId="org-create-name"
          label={t('org.field.name')}
          required
          maxLength={200}
          value={name}
          error={error?.field === 'name' ? t(error.key) : undefined}
          onChange={(e) => {
            setName(e.target.value)
            if (!slugEdited) setSlug(slugify(e.target.value))
          }}
        />
        <Input
          testId="org-create-slug"
          label={t('org.field.slug')}
          hint={t('org.field.slugHint')}
          required
          dir="ltr"
          maxLength={63}
          value={slug}
          error={error?.field === 'slug' ? t(error.key) : undefined}
          onChange={(e) => {
            setSlug(e.target.value.toLowerCase())
            setSlugEdited(true)
          }}
        />
        <Select
          testId="org-create-timezone"
          label={t('org.field.timezone')}
          value={timezone}
          error={error?.field === 'timezone' ? t(error.key) : undefined}
          onChange={(e) => setTimezone(e.target.value)}
          options={timeZones(timezone).map((z) => ({ value: z, label: z }))}
        />
        <Select
          testId="org-create-locale"
          label={t('org.field.locale')}
          value={locale}
          onChange={(e) => setLocale(e.target.value as 'fr' | 'ar')}
          options={[
            { value: 'fr', label: t('language.fr') },
            { value: 'ar', label: t('language.ar') },
          ]}
        />
        {error && !error.field && (
          <p data-testid="org-create-error" role="alert" className="animate-shake rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg motion-reduce:animate-none">
            {t(error.key)}
          </p>
        )}
      </form>
    </Modal>
  )
}
