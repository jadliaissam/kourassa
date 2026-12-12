import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useState, type FormEvent, type ReactNode } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { OrgAi } from '../admin/OrgAi'
import { orgSaveError } from '../admin/org-form'
import {
  MAX_UPLOAD_BYTES,
  orgQuery,
  removeOrgMedia,
  setOrgArchived,
  setOrgPublicSurveys,
  setOrgMedia,
  timeZones,
  updateOrg,
  type Org,
  type OrgSettings,
} from '../admin/orgs-api'
import { uploadFile, usageQuery } from '../api/files'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { buttonClasses } from '../ui/button-styles'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { MediaCard } from '../ui/MediaCard'
import { Card } from '../ui/Card'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { Switch } from '../ui/Switch'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'

const route = getRouteApi('/admin/orgs/$orgId')
const MB = 1024 * 1024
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
    <Card testId={testId} as="section">
      <h2 data-testid={`${testId}-title`} className="mb-4 text-heading text-fg">
        {title}
      </h2>
      <div data-testid={`${testId}-body`} className="grid gap-4 sm:grid-cols-2">
        {children}
      </div>
    </Card>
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
  const [confirmPublicOff, setConfirmPublicOff] = useState(false)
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
  const publicSurveys = useMutation({
    mutationFn: (enabled: boolean) => setOrgPublicSurveys(queryClient, org.id, enabled),
    onSuccess: (o) => {
      setConfirmPublicOff(false)
      toast.push({ kind: 'success', message: t(o.public_surveys_enabled ? 'org.publicSurveys.enabled' : 'org.publicSurveys.disabled') })
    },
    onError: (err) => {
      setConfirmPublicOff(false)
      toast.push({ kind: 'error', message: t(errorMessageKey(err)) })
    },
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
              data-testid="org-student-logins"
              to="/admin/orgs/$orgId/student-logins"
              params={{ orgId: org.id }}
              disabled={dirty}
              aria-disabled={dirty || undefined}
              title={dirty ? t('org.saveFirst') : undefined}
              className={buttonClasses('secondary', 'md', dirty ? 'pointer-events-none opacity-50' : undefined)}
            >
              <Icon testId="org-student-logins-icon" name="lock" className="size-4" />
              {t('studentLogins.link')}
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
      <OrgImages org={org} />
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
      <Card testId="org-public-surveys" as="section" className="mt-5">
        <h2 data-testid="org-public-surveys-title" className="mb-2 text-heading text-fg">
          {t('org.publicSurveys.title')}
        </h2>
        <p data-testid="org-public-surveys-body" className="mb-2 text-sm text-fg-muted">
          {t('org.publicSurveys.body')}
        </p>
        <p data-testid="org-public-surveys-anonymity" className="mb-3 text-sm text-fg-muted">
          {t('org.publicSurveys.anonymity')}
        </p>
        <Switch
          testId="org-public-surveys-switch"
          label={t('org.publicSurveys.label')}
          checked={org.public_surveys_enabled}
          disabled={publicSurveys.isPending}
          onChange={(e) => (e.target.checked ? publicSurveys.mutate(true) : setConfirmPublicOff(true))}
        />
      </Card>
      {/* The org's AI keys and the per-class switch (M9-T01b). */}
      <div data-testid="org-ai" className="mt-5 flex flex-col gap-5">
        <OrgAi orgId={org.id} />
      </div>
      <Modal
        testId="org-public-surveys-confirm"
        open={confirmPublicOff}
        onClose={() => setConfirmPublicOff(false)}
        title={t('org.publicSurveys.confirm.title')}
        closeLabel={t('common.close')}
        footer={
          <>
            <Button testId="org-public-surveys-cancel" variant="ghost" onClick={() => setConfirmPublicOff(false)}>
              {t('common.cancel')}
            </Button>
            <Button testId="org-public-surveys-confirm-submit" variant="danger" loading={publicSurveys.isPending} onClick={() => publicSurveys.mutate(false)}>
              {t('org.publicSurveys.confirm.submit')}
            </Button>
          </>
        }
      >
        <p data-testid="org-public-surveys-confirm-body" className="text-sm text-fg-muted">
          {t('org.publicSurveys.confirm.body')}
        </p>
      </Modal>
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
 * The logo and banner cards: each saved as soon as an image is picked (not part
 * of the settings form). The file goes straight to the bucket; the org then
 * points at it. An archived org only lets them be removed.
 */
function OrgImages({ org }: { org: Org }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const usage = useQuery(usageQuery)
  const used = usage.data?.orgs.find((u) => u.org_id === org.id)?.bytes ?? 0
  const archived = org.archived_at !== null

  return (
    <div data-testid="org-media" className="mb-5 flex flex-col gap-2">
      <div data-testid="org-media-cards" className="grid items-start gap-5 xl:grid-cols-2">
        {(['logo', 'banner'] as const).map((slot) => (
          <MediaCard
            key={slot}
            testId={`org-${slot}`}
            slot={slot}
            name={org.name}
            url={org[`${slot}_url`] ?? null}
            present={Boolean(org[`${slot}_file_id`])}
            onUpload={async (file) => {
              const f = await uploadFile({ purpose: `org_${slot}`, org_id: org.id, file })
              await setOrgMedia(queryClient, org.id, slot, f.id)
            }}
            onRemove={() => removeOrgMedia(queryClient, org.id, slot)}
            locked={archived}
            note={archived ? t('media.orgArchived') : undefined}
          />
        ))}
      </div>
      {usage.isSuccess && (
        <p data-testid="org-media-usage" className="text-xs text-fg-muted">
          {t('org.logo.usage', { size: fmt.number(used / MB, { style: 'unit', unit: 'megabyte', maximumFractionDigits: 2 }) })}
        </p>
      )}
    </div>
  )
}
