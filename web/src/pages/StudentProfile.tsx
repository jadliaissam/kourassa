import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useRef, useState, type FormEvent, type ReactNode } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { fileUrl } from '../api/files'
import { errorMessageKey } from '../api/messages'
import { STUDENT_DATA_ACTIONS } from '../app/student-data-actions'
import { PHOTO_ACCEPT } from '../api/resize-image'
import {
  cancelInstitutionalCode,
  profileQuery,
  removeInstitutionalEmail,
  removePhoto,
  saveContact,
  saveInstitutionalId,
  savePhoto,
  sendInstitutionalCode,
  verifyInstitutionalEmail,
  type Profile,
  requestDeletion,
} from '../auth/profile-api'
import { forgetSession } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { Badge } from '../ui/Badge'
import { initials } from '../ui/avatar-tone'
import { buttonClasses } from '../ui/button-styles'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'

// The student's profile on the Me tab (M1-T07a): photo, name and phone; the
// Apogee/CNE ID and the institutional email (verified by a code, never a
// login). Spec: docs/specs/profiles.md.

/** Server codes with their own message; anything else uses errorMessageKey. */
const ERRORS: Record<string, string> = {
  invalid_name: 'profile.error.name',
  invalid_phone: 'profile.error.phone',
  invalid_institutional_id: 'profile.error.id',
  invalid_email: 'profile.error.email',
  wrong_code: 'student.error.wrongCode',
  verify_expired: 'student.error.codeExpired',
  verify_locked: 'profile.error.locked',
  rate_limited: 'student.error.resendWait',
  institutional_email_taken: 'profile.error.emailTaken',
  type_not_allowed: 'profile.error.photoType',
  file_too_large: 'profile.error.photoSize',
  codes_exhausted: 'profile.error.codesExhausted',
}

function useErrorText() {
  const { t } = useI18n()
  return (err: unknown) => t(((isApiError(err) && ERRORS[err.code]) || errorMessageKey(err)) as 'profile.error.name')
}

export function StudentProfile() {
  const { t } = useI18n()
  const profile = useQuery(profileQuery)
  if (profile.isPending) return <SkeletonText testId="profile-loading" lines={4} />
  if (profile.isError) return <FormError testId="profile-error" message={t(errorMessageKey(profile.error))} />
  return (
    <div data-testid="profile" className="mb-4 grid gap-4 xl:grid-cols-2">
      <ContactCard p={profile.data} />
      <IdentityCard p={profile.data} />
      {STUDENT_DATA_ACTIONS && (
        <>
          <DataCard />
          <DeletionCard email={profile.data.email} />
        </>
      )}
    </div>
  )
}

function Card({ testId, title, hint, children }: { testId: string; title: string; hint?: string; children: ReactNode }) {
  return (
    <section data-testid={testId} className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid={`${testId}-heading`}>
        <h2 data-testid={`${testId}-title`} className="text-base font-semibold">
          {title}
        </h2>
        {hint && (
          <p data-testid={`${testId}-hint`} className="text-sm text-fg-muted">
            {hint}
          </p>
        )}
      </div>
      {children}
    </section>
  )
}

function ContactCard({ p }: { p: Profile }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const errorText = useErrorText()
  const [name, setName] = useState(p.display_name)
  const [phone, setPhone] = useState(p.phone ?? '')
  const picker = useRef<HTMLInputElement>(null)
  const contact = useMutation({
    mutationFn: () => saveContact(qc, { display_name: name, phone }),
    onSuccess: (saved) => {
      setName(saved.display_name)
      setPhone(saved.phone ?? '')
      toast.push({ kind: 'success', message: t('profile.saved') })
    },
  })
  const photo = useMutation({
    mutationFn: (file: File) => savePhoto(qc, file),
    // A decoding failure (an image the browser cannot read) is not an ApiError.
    onError: (err) => toast.push({ kind: 'error', message: isApiError(err) ? errorText(err) : t('profile.error.photoType') }),
  })
  const dropPhoto = useMutation({
    mutationFn: () => removePhoto(qc),
    onError: (err) => toast.push({ kind: 'error', message: errorText(err) }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    contact.mutate()
  }
  const nameInitials = initials(p.display_name)

  return (
    <Card testId="profile-contact" title={t('profile.title')}>
      <div data-testid="profile-photo" className="flex items-center gap-4">
        {p.photo_file_id ? (
          <img
            data-testid="profile-photo-img"
            src={fileUrl(p.photo_file_id)}
            alt={t('profile.photo')}
            className="size-16 animate-pop-in rounded-full object-cover motion-reduce:animate-none"
          />
        ) : (
          <span data-testid="profile-photo-initials" aria-hidden="true" className="grid size-16 place-items-center rounded-full bg-brand-subtle text-lg font-semibold text-accent">
            {nameInitials}
          </span>
        )}
        <div data-testid="profile-photo-actions" className="flex flex-wrap gap-2">
          <Button testId="profile-photo-choose" variant="secondary" size="sm" loading={photo.isPending} onClick={() => picker.current?.click()}>
            {p.photo_file_id ? t('profile.photoReplace') : t('profile.photoChoose')}
          </Button>
          {p.photo_file_id && (
            <Button testId="profile-photo-remove" variant="ghost" size="sm" loading={dropPhoto.isPending} onClick={() => dropPhoto.mutate()}>
              {t('profile.photoRemove')}
            </Button>
          )}
          <input
            ref={picker}
            data-testid="profile-photo-input"
            type="file"
            accept={PHOTO_ACCEPT}
            className="sr-only"
            tabIndex={-1}
            aria-hidden="true"
            onChange={(e) => {
              const file = e.target.files?.[0]
              e.target.value = ''
              if (!file) return
              if (!file.type.startsWith('image/')) {
                toast.push({ kind: 'error', message: t('profile.error.photoType') })
                return
              }
              photo.mutate(file)
            }}
          />
        </div>
      </div>
      <form data-testid="profile-contact-form" onSubmit={submit} className="flex flex-col gap-4" noValidate>
        <Input testId="profile-name" label={t('student.name')} value={name} autoComplete="name" maxLength={200} onChange={(e) => setName(e.target.value)} />
        <Input
          testId="profile-phone"
          label={t('profile.phone')}
          hint={t('profile.phoneHint')}
          value={phone}
          type="tel"
          dir="ltr"
          autoComplete="tel"
          maxLength={20}
          onChange={(e) => setPhone(e.target.value)}
        />
        {contact.isError && <FormError testId="profile-contact-error" message={errorText(contact.error)} />}
        <div data-testid="profile-contact-actions">
          <Button testId="profile-contact-save" type="submit" loading={contact.isPending}>
            {t('profile.save')}
          </Button>
        </div>
      </form>
    </Card>
  )
}

function IdentityCard({ p }: { p: Profile }) {
  const { t } = useI18n()
  return (
    <Card testId="profile-identity" title={t('profile.identity')} hint={t('profile.identityHint')}>
      <IdField p={p} />
      <EmailField p={p} />
    </Card>
  )
}

function IdField({ p }: { p: Profile }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const errorText = useErrorText()
  const [value, setValue] = useState(p.institutional_id ?? '')
  const save = useMutation({
    mutationFn: () => saveInstitutionalId(qc, value),
    onSuccess: (saved) => {
      setValue(saved.institutional_id ?? '')
      toast.push({ kind: 'success', message: t(saved.review ? 'profile.reviewSent' : 'profile.saved') })
    },
  })
  return (
    <form
      data-testid="profile-id-form"
      className="flex flex-col gap-2"
      noValidate
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <div data-testid="profile-id-row" className="flex items-end gap-2">
        <div data-testid="profile-id-input-wrap" className="flex-1">
          <Input testId="profile-id" label={t('profile.id')} value={value} dir="ltr" maxLength={40} autoComplete="off" onChange={(e) => setValue(e.target.value)} />
        </div>
        <Button testId="profile-id-save" type="submit" variant="secondary" loading={save.isPending}>
          {t('profile.save')}
        </Button>
      </div>
      {p.institutional_id_confirmed && (
        <Badge testId="profile-id-confirmed" tone="success">
          {t('profile.idConfirmed')}
        </Badge>
      )}
      {p.review && (
        <p data-testid="profile-id-review" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
          {p.review.new_institutional_id
            ? t('profile.reviewPending', { id: p.review.new_institutional_id })
            : t('profile.reviewRemoval')}
        </p>
      )}
      {save.isError && <FormError testId="profile-id-error" message={errorText(save.error)} />}
    </form>
  )
}

function EmailField({ p }: { p: Profile }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const errorText = useErrorText()
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [editing, setEditing] = useState(false)
  // One message at a time: the last action's error, cleared by the next action.
  const [error, setError] = useState<unknown>(null)
  const onError = (err: unknown) => {
    setError(err)
    // A spent code (5 wrong tries, expired): the profile no longer has it pending.
    if (isApiError(err) && err.code === 'verify_expired') void qc.invalidateQueries({ queryKey: profileQuery.queryKey })
  }
  const send = useMutation({
    mutationFn: (to: string) => sendInstitutionalCode(qc, to),
    onMutate: () => setError(null),
    onSuccess: () => setCode(''),
    onError,
  })
  const verify = useMutation({
    mutationFn: () => verifyInstitutionalEmail(qc, code),
    onMutate: () => setError(null),
    onSuccess: () => {
      setEditing(false)
      setEmail('')
    },
    onError,
  })
  const remove = useMutation({ mutationFn: () => removeInstitutionalEmail(qc), onMutate: () => setError(null), onError })
  const cancel = useMutation({
    mutationFn: () => cancelInstitutionalCode(qc),
    onMutate: () => setError(null),
    onSuccess: () => setEditing(false),
    onError,
  })

  return (
    <div data-testid="profile-email" className="flex flex-col gap-2">
      {p.institutional_email && !editing && !p.pending_email ? (
        <div data-testid="profile-email-verified" className="flex flex-wrap items-center gap-2">
          <span data-testid="profile-email-label" className="text-sm font-medium">
            {t('profile.email')}
          </span>
          <span data-testid="profile-email-value" dir="ltr" className="text-sm">
            {p.institutional_email}
          </span>
          <Badge testId="profile-email-badge" tone="success">
            <Icon testId="profile-email-badge-icon" name="check" className="me-1 size-3" />
            {t('profile.emailVerified')}
          </Badge>
          <span data-testid="profile-email-actions" className="ms-auto flex gap-1 pointer-coarse:gap-3">
            <Button testId="profile-email-change" variant="ghost" size="sm" onClick={() => setEditing(true)}>
              {t('profile.change')}
            </Button>
            <Button testId="profile-email-remove" variant="ghost" size="sm" loading={remove.isPending} onClick={() => remove.mutate()}>
              {t('profile.remove')}
            </Button>
          </span>
        </div>
      ) : p.pending_email ? (
        <form
          data-testid="profile-email-verify-form"
          className="flex flex-col gap-2"
          noValidate
          onSubmit={(e) => {
            e.preventDefault()
            verify.mutate()
          }}
        >
          <p data-testid="profile-email-sent" role="status" className="text-sm text-fg-muted">
            {t('profile.codeSent', { email: p.pending_email })}
          </p>
          <div data-testid="profile-email-code-row" className="flex items-end gap-2">
            <div data-testid="profile-email-code-wrap" className="flex-1">
              <Input
                testId="profile-email-code"
                label={t('student.code')}
                value={code}
                inputMode="numeric"
                autoComplete="one-time-code"
                dir="ltr"
                maxLength={7}
                onChange={(e) => setCode(e.target.value)}
              />
            </div>
            <Button testId="profile-email-verify" type="submit" loading={verify.isPending}>
              {t('profile.verify')}
            </Button>
          </div>
          <div data-testid="profile-email-code-actions" className="flex flex-wrap gap-2">
            <Button testId="profile-email-resend" variant="ghost" size="sm" loading={send.isPending} onClick={() => send.mutate(p.pending_email!)}>
              {t('student.resend')}
            </Button>
            <Button testId="profile-email-cancel" variant="ghost" size="sm" loading={cancel.isPending} onClick={() => cancel.mutate()}>
              {t('profile.cancel')}
            </Button>
          </div>
        </form>
      ) : (
        <form
          data-testid="profile-email-form"
          className="flex items-end gap-2"
          noValidate
          onSubmit={(e) => {
            e.preventDefault()
            send.mutate(email)
          }}
        >
          <div data-testid="profile-email-input-wrap" className="flex-1">
            <Input
              testId="profile-email-input"
              label={t('profile.email')}
              hint={t('profile.emailHint')}
              type="email"
              dir="ltr"
              autoComplete="off"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
          </div>
          <Button testId="profile-email-send" type="submit" variant="secondary" loading={send.isPending}>
            {t('profile.sendCode')}
          </Button>
          {editing && (
            <Button testId="profile-email-edit-cancel" variant="ghost" onClick={() => setEditing(false)}>
              {t('profile.cancel')}
            </Button>
          )}
        </form>
      )}
      {error != null && <FormError testId="profile-email-error" message={errorText(error)} />}
    </div>
  )
}

/** The student's data export (M1-T23a): a zip of their own data, at once. */
function DataCard() {
  const { t } = useI18n()
  return (
    <Card testId="profile-data" title={t('profile.data')} hint={t('profile.dataHint')}>
      <div data-testid="profile-data-actions" className="flex justify-end">
        <a data-testid="profile-data-export" href="/app/me/export" download className={buttonClasses('secondary', 'sm')}>
          <Icon testId="profile-data-export-icon" name="archive" className="size-4" />
          {t('profile.dataExport')}
        </a>
      </div>
    </Card>
  )
}

/**
 * Account deletion (M1-T23b): the password (a re-authentication), then the
 * email typed; the account is frozen 7 days, signing in cancels.
 */
function DeletionCard({ email }: { email: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const matches = confirm.trim().toLowerCase() === email.toLowerCase()
  const remove = useMutation({
    mutationFn: () => requestDeletion(password, confirm),
    onSuccess: () => {
      forgetSession(qc)
      void navigate({ to: '/login', search: { deleted: true } })
    },
  })
  const close = () => {
    setOpen(false)
    setPassword('')
    setConfirm('')
    remove.reset()
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (password && matches && !remove.isPending) remove.mutate()
  }
  return (
    <Card testId="profile-delete" title={t('profile.delete')} hint={t('profile.deleteHint')}>
      <div data-testid="profile-delete-actions" className="flex justify-end">
        <Button testId="profile-delete-open" variant="danger" size="sm" onClick={() => setOpen(true)}>
          {t('profile.delete')}
        </Button>
      </div>
      <Modal
        testId="profile-delete-dialog"
        open={open}
        onClose={close}
        title={t('profile.delete')}
        closeLabel={t('common.close')}
        footer={
          <>
            <Button testId="profile-delete-cancel" variant="ghost" onClick={close}>
              {t('common.cancel')}
            </Button>
            <Button testId="profile-delete-submit" variant="danger" type="submit" form="profile-delete-form" loading={remove.isPending} disabled={!password || !matches}>
              {t('profile.deleteConfirm')}
            </Button>
          </>
        }
      >
        <form id="profile-delete-form" data-testid="profile-delete-form" className="flex flex-col gap-4" onSubmit={submit}>
          <p data-testid="profile-delete-warning" className="text-sm text-fg-muted">
            {t('profile.deleteWarning')}
          </p>
          <Input
            testId="profile-delete-password"
            label={t('profile.deletePassword')}
            type="password"
            autoComplete="current-password"
            dir="ltr"
            value={password}
            required
            onChange={(e) => setPassword(e.target.value)}
          />
          <Input
            testId="profile-delete-email"
            label={t('profile.deleteEmail', { email })}
            type="email"
            autoComplete="off"
            dir="ltr"
            value={confirm}
            required
            onChange={(e) => setConfirm(e.target.value)}
          />
          {remove.isError && (
            <FormError
              testId="profile-delete-error"
              message={t(
                errorMessageKey(remove.error, {
                  wrong_password: 'profile.deleteWrongPassword',
                  reauth_required: 'profile.deleteWrongPassword',
                  confirm_mismatch: 'profile.deleteEmailMismatch',
                }),
              )}
            />
          )}
        </form>
      </Modal>
    </Card>
  )
}
