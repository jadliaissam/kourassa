import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useRef, useState, type ChangeEvent, type FormEvent, type ReactNode } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { OrgAi } from '../admin/OrgAi'
import { orgSaveError } from '../admin/org-form'
import {
  MAX_UPLOAD_BYTES,
  orgQuery,
  removeOrgLogo,
  setOrgArchived,
  setOrgLogo,
  timeZones,
  updateOrg,
  type Org,
  type OrgSettings,
} from '../admin/orgs-api'
import { fileUrl, uploadFile, usageQuery } from '../api/files'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { buttonClasses } from '../ui/button-styles'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'

const route = getRouteApi('/admin/orgs/$orgId')
const MB = 1024 * 1024
/** The server's logo limits (files.LogoMaxBytes, files.LogoTypes), checked here first. */
const LOGO_MAX_BYTES = 512 * 1024
const LOGO_TYPES = ['png', 'jpg', 'jpeg', 'webp']

const FILE_ERRORS: Partial<Record<string, MessageKey>> = {
  file_too_large: 'files.error.file_too_large',
  type_not_allowed: 'files.error.type_not_allowed',
  files_not_configured: 'files.error.files_not_configured',
  upload_refused: 'files.error.upload_refused',
  upload_missing: 'files.error.upload_missing',
  upload_mismatch: 'files.error.upload_mismatch',
  invalid_size: 'files.error.invalid_size',
  invalid_name: 'files.error.invalid_name',
  org_archived: 'org.logo.archived',
  invalid_image: 'org.logo.invalid_image',
  image_dimensions: 'org.logo.image_dimensions',
}

export function OrgPage() {
  const { t } = useI18n()
  const { orgId } = route.useParams()
  const org = useQuery(orgQuery(orgId))

  return (
    <AdminShell active="orgs">
      <Link
        data-testid="org-back"
        to="/admin/orgs"
        search={{ status: 'active' }}
        className="mb-4 inline-flex items-center gap-1.5 text-sm text-fg-muted transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
      >
        <Icon testId="org-back-icon" name="arrowBack" className="size-4 rtl:-scale-x-100" />
        {t('org.back')}
      </Link>
      {org.isPending ? (
        <SkeletonText testId="org-loading" lines={4} />
      ) : org.isError ? (
        <p data-testid="org-error" role="alert" className="rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg">
          {t(errorMessageKey(org.error))}
        </p>
      ) : (
        // The org's dates in its own zone (M7-T09), as saved.
        <TimeZoneProvider timeZone={org.data.timezone}>
          <OrgSettingsForm key={org.data.id} org={org.data} />
        </TimeZoneProvider>
      )}
    </AdminShell>
  )
}

interface FormState {
  name: string
  slug: string
  timezone: string
  locale: 'fr' | 'ar'
  /** Whole megabytes; '' means the server default. */
  uploadMb: string
  /** Comma-separated extensions; '' means the server default. */
  uploadTypes: string
  gradeEmail: boolean
}

function formOf(o: Org): FormState {
  return {
    name: o.name,
    slug: o.slug,
    timezone: o.timezone,
    locale: o.locale_default,
    // Up to two decimals, so a size set in bytes is shown (and kept) closely.
    uploadMb: o.upload_max_bytes == null ? '' : String(Math.round((o.upload_max_bytes / MB) * 100) / 100),
    uploadTypes: o.upload_types?.join(', ') ?? '',
    gradeEmail: o.grade_email_enabled,
  }
}

function settingsOf(f: FormState, saved: Org): OrgSettings {
  const mb = f.uploadMb.trim()
  // Untouched size: send the stored bytes back, not the rounded MB shown.
  const sizeUntouched = f.uploadMb === formOf(saved).uploadMb
  const types = f.uploadTypes
    .split(/[\s,;]+/)
    .map((s) => s.trim())
    .filter(Boolean)
  return {
    name: f.name.trim(),
    slug: f.slug.trim(),
    timezone: f.timezone,
    locale_default: f.locale,
    // An unparsable size is sent as is (NaN → null would silently clear it);
    // the server answers invalid_upload_max_bytes.
    upload_max_bytes: sizeUntouched
      ? saved.upload_max_bytes
      : mb === ''
        ? null
        : Number.isFinite(Number(mb))
          ? Math.round(Number(mb) * MB)
          : -1,
    upload_types: types.length ? types : null,
    grade_email_enabled: f.gradeEmail,
  }
}

function Section({ testId, title, children }: { testId: string; title: string; children: ReactNode }) {
  return (
    <section data-testid={testId} className="rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid={`${testId}-title`} className="mb-4 text-sm font-semibold tracking-tight text-fg-muted">
        {title}
      </h2>
      <div data-testid={`${testId}-body`} className="grid gap-4 sm:grid-cols-2">
        {children}
      </div>
    </section>
  )
}

function OrgSettingsForm({ org }: { org: Org }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const toast = useToast()
  // The form is the admin's draft; `initial` follows the cached org, so a
  // refetch (focus, another admin's save) never throws the draft away, and
  // Save stays enabled only while the draft differs from what is stored.
  const initial = formOf(org)
  const [form, setForm] = useState(initial)
  const [confirmArchive, setConfirmArchive] = useState(false)
  const set = <K extends keyof FormState>(k: K, v: FormState[K]) => setForm((f) => ({ ...f, [k]: v }))
  const dirty = JSON.stringify(form) !== JSON.stringify(initial)

  const save = useMutation({
    mutationFn: () => updateOrg(queryClient, org.id, settingsOf(form, org)),
    onSuccess: (saved) => {
      setForm(formOf(saved))
      toast.push({ kind: 'success', message: t('org.saved') })
    },
  })
  const archive = useMutation({
    mutationFn: (archived: boolean) => setOrgArchived(queryClient, org.id, archived),
    onSuccess: (o) => {
      setConfirmArchive(false)
      toast.push({ kind: 'success', message: t(o.archived_at ? 'org.archived' : 'org.unarchived') })
    },
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
  })
  const error = orgSaveError(save.error)
  const fieldError = (f: string) => (error?.field === f ? t(error.key) : undefined)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (dirty && !save.isPending) save.mutate()
  }

  return (
    <>
      <PageHeader
        testId="org-header"
        title={org.name}
        description={org.archived_at ? t('org.archivedOn', { date: fmt.date(org.archived_at, 'long') }) : undefined}
        actions={
          <>
            {org.archived_at && <Badge testId="org-badge-archived">{t('orgs.badge.archived')}</Badge>}
            <Link
              data-testid="org-invites"
              to="/admin/orgs/$orgId/invites"
              params={{ orgId: org.id }}
              disabled={dirty}
              aria-disabled={dirty || undefined}
              title={dirty ? t('org.saveFirst') : undefined}
              className={buttonClasses('secondary', 'md', dirty ? 'pointer-events-none opacity-50' : undefined)}
            >
              <Icon testId="org-invites-icon" name="me" className="size-4" />
              {t('invites.title')}
            </Link>
            <Link
              data-testid="org-years"
              to="/admin/orgs/$orgId/years"
              params={{ orgId: org.id }}
              // Leaving would drop the unsaved draft, like archiving.
              disabled={dirty}
              aria-disabled={dirty || undefined}
              title={dirty ? t('org.saveFirst') : undefined}
              className={buttonClasses('secondary', 'md', dirty ? 'pointer-events-none opacity-50' : undefined)}
            >
              <Icon testId="org-years-icon" name="calendar" className="size-4" />
              {t('years.title')}
            </Link>
            <Link
              data-testid="org-student-merge"
              to="/admin/orgs/$orgId/student-merge"
              params={{ orgId: org.id }}
              disabled={dirty}
              aria-disabled={dirty || undefined}
              title={dirty ? t('org.saveFirst') : undefined}
              className={buttonClasses('secondary', 'md', dirty ? 'pointer-events-none opacity-50' : undefined)}
            >
              <Icon testId="org-student-merge-icon" name="userPlus" className="size-4" />
              {t('merge.link')}
            </Link>
            <Link
              data-testid="org-data-requests"
              to="/admin/orgs/$orgId/data-requests"
              params={{ orgId: org.id }}
              disabled={dirty}
              aria-disabled={dirty || undefined}
              title={dirty ? t('org.saveFirst') : undefined}
              className={buttonClasses('secondary', 'md', dirty ? 'pointer-events-none opacity-50' : undefined)}
            >
              <Icon testId="org-data-requests-icon" name="fileText" className="size-4" />
              {t('adminData.link')}
            </Link>
            {org.archived_at ? (
              <Button
                testId="org-unarchive"
                variant="secondary"
                disabled={dirty}
                title={dirty ? t('org.saveFirst') : undefined}
                loading={archive.isPending}
                onClick={() => archive.mutate(false)}
              >
                {t('org.unarchive')}
              </Button>
            ) : (
              <Button
                testId="org-archive"
                variant="secondary"
                disabled={dirty}
                title={dirty ? t('org.saveFirst') : undefined}
                onClick={() => setConfirmArchive(true)}
              >
                {t('org.archive')}
              </Button>
            )}
          </>
        }
      />
      <OrgLogo org={org} />
      <form data-testid="org-form" onSubmit={submit} className="flex flex-col gap-5">
        <Section testId="org-general" title={t('org.section.general')}>
          <Input
            testId="org-name"
            label={t('org.field.name')}
            required
            maxLength={200}
            value={form.name}
            error={fieldError('name')}
            onChange={(e) => set('name', e.target.value)}
          />
          <Input
            testId="org-slug"
            label={t('org.field.slug')}
            hint={t('org.field.slugHint')}
            required
            dir="ltr"
            maxLength={63}
            value={form.slug}
            error={fieldError('slug')}
            onChange={(e) => set('slug', e.target.value.toLowerCase())}
          />
          <Select
            testId="org-timezone"
            label={t('org.field.timezone')}
            hint={t('org.field.timezoneHint')}
            value={form.timezone}
            error={fieldError('timezone')}
            onChange={(e) => set('timezone', e.target.value)}
            options={timeZones(form.timezone).map((z) => ({ value: z, label: z }))}
          />
          <Select
            testId="org-locale"
            label={t('org.field.locale')}
            value={form.locale}
            onChange={(e) => set('locale', e.target.value as 'fr' | 'ar')}
            options={[
              { value: 'fr', label: t('language.fr') },
              { value: 'ar', label: t('language.ar') },
            ]}
          />
        </Section>
        <Section testId="org-uploads" title={t('org.section.uploads')}>
          <Input
            testId="org-upload-max"
            label={t('org.field.uploadMax')}
            hint={t('org.field.uploadMaxHint')}
            type="number"
            inputMode="numeric"
            min={0.01}
            max={MAX_UPLOAD_BYTES / MB}
            step="any"
            dir="ltr"
            value={form.uploadMb}
            error={fieldError('upload_max_bytes')}
            onChange={(e) => set('uploadMb', e.target.value)}
          />
          <Input
            testId="org-upload-types"
            label={t('org.field.uploadTypes')}
            hint={t('org.field.uploadTypesHint')}
            dir="ltr"
            value={form.uploadTypes}
            error={fieldError('upload_types')}
            onChange={(e) => set('uploadTypes', e.target.value)}
          />
        </Section>
        <Section testId="org-notifications" title={t('org.section.notifications')}>
          <Checkbox
            testId="org-grade-email"
            label={t('org.field.gradeEmail')}
            checked={form.gradeEmail}
            onChange={(e) => set('gradeEmail', e.target.checked)}
          />
        </Section>
        {error && !error.field && (
          <p data-testid="org-save-error" role="alert" className="animate-shake rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg motion-reduce:animate-none">
            {t(error.key)}
          </p>
        )}
        <div data-testid="org-actions" className="flex justify-end gap-2">
          <Button testId="org-reset" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setForm(initial)}>
            {t('common.cancel')}
          </Button>
          <Button testId="org-save" type="submit" disabled={!dirty} loading={save.isPending}>
            {t('org.save')}
          </Button>
        </div>
      </form>
      {/* The org's AI keys and the per-class switch (M9-T01b). */}
      <div data-testid="org-ai" className="mt-5 flex flex-col gap-5">
        <OrgAi orgId={org.id} />
      </div>
      <Modal
        testId="org-archive-confirm"
        open={confirmArchive}
        onClose={() => setConfirmArchive(false)}
        title={t('org.archive.title')}
        closeLabel={t('common.close')}
        footer={
          <>
            <Button testId="org-archive-cancel" variant="ghost" onClick={() => setConfirmArchive(false)}>
              {t('common.cancel')}
            </Button>
            <Button testId="org-archive-confirm-submit" variant="danger" loading={archive.isPending} onClick={() => archive.mutate(true)}>
              {t('org.archive')}
            </Button>
          </>
        }
      >
        <p data-testid="org-archive-confirm-body" className="text-sm text-fg-muted">
          {t('org.archive.body')}
        </p>
      </Modal>
    </>
  )
}

/**
 * The logo card: saved as soon as a file is picked (not part of the settings
 * form). The file goes straight to the bucket; the org then points at it.
 */
function OrgLogo({ org }: { org: Org }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const toast = useToast()
  const usage = useQuery(usageQuery)
  const input = useRef<HTMLInputElement>(null)
  const [pickError, setPickError] = useState<MessageKey | null>(null)

  const upload = useMutation({
    mutationFn: async (file: File) => {
      const f = await uploadFile({ purpose: 'org_logo', org_id: org.id, file })
      return setOrgLogo(queryClient, org.id, f.id)
    },
    onSuccess: () => toast.push({ kind: 'success', message: t('org.logo.saved') }),
  })
  const remove = useMutation({
    mutationFn: () => removeOrgLogo(queryClient, org.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('org.logo.removed') }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
  })

  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    // Cleared so that picking the same file again fires a change.
    e.target.value = ''
    if (!file) return
    upload.reset()
    const ext = file.name.includes('.') ? file.name.split('.').pop()!.toLowerCase() : ''
    if (!LOGO_TYPES.includes(ext)) return setPickError('files.error.type_not_allowed')
    if (file.size === 0) return setPickError('files.error.invalid_size')
    if (file.size > LOGO_MAX_BYTES) return setPickError('files.error.file_too_large')
    setPickError(null)
    upload.mutate(file)
  }
  const error = pickError ?? (upload.error ? errorMessageKey(upload.error, FILE_ERRORS) : null)
  const used = usage.data?.orgs.find((u) => u.org_id === org.id)?.bytes ?? 0

  return (
    <section data-testid="org-logo" className="mb-5 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid="org-logo-title" className="mb-4 text-sm font-semibold tracking-tight text-fg-muted">
        {t('org.section.logo')}
      </h2>
      <div data-testid="org-logo-body" className="flex flex-wrap items-center gap-5">
        <div
          data-testid="org-logo-preview"
          className="grid size-20 shrink-0 place-items-center overflow-hidden rounded-xl border border-border bg-canvas"
        >
          {org.logo_file_id ? (
            <img
              key={org.logo_file_id}
              data-testid="org-logo-image"
              src={fileUrl(org.logo_file_id)}
              alt={t('org.logo.alt', { name: org.name })}
              className="size-full object-contain motion-safe:animate-pop-in"
            />
          ) : (
            <Icon testId="org-logo-placeholder" name="building" className="size-8 text-fg-muted" />
          )}
        </div>
        <div data-testid="org-logo-actions" className="flex min-w-0 flex-1 flex-col gap-2">
          <div data-testid="org-logo-buttons" className="flex flex-wrap gap-2">
            <input
              ref={input}
              data-testid="org-logo-input"
              type="file"
              accept="image/png,image/jpeg,image/webp"
              className="sr-only"
              tabIndex={-1}
              aria-hidden="true"
              onChange={pick}
            />
            <Button
              testId="org-logo-choose"
              variant="secondary"
              loading={upload.isPending}
              disabled={remove.isPending}
              onClick={() => input.current?.click()}
            >
              {t(org.logo_file_id ? 'org.logo.replace' : 'org.logo.choose')}
            </Button>
            {org.logo_file_id && (
              <Button
                testId="org-logo-remove"
                variant="ghost"
                loading={remove.isPending}
                disabled={upload.isPending}
                onClick={() => remove.mutate()}
              >
                {t('org.logo.remove')}
              </Button>
            )}
          </div>
          <p data-testid="org-logo-hint" className="text-xs text-fg-muted">
            {t('org.logo.hint')}
          </p>
          {error && (
            <p data-testid="org-logo-error" role="alert" className="animate-shake text-sm text-danger-fg motion-reduce:animate-none">
              {t(error)}
            </p>
          )}
          {usage.isSuccess && (
            <p data-testid="org-logo-usage" className="text-xs text-fg-muted">
              {t('org.logo.usage', { size: fmt.number(used / MB, { style: 'unit', unit: 'megabyte', maximumFractionDigits: 2 }) })}
            </p>
          )}
        </div>
      </div>
    </section>
  )
}
