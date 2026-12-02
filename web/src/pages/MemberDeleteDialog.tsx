import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { useGoogleReturn, type GoogleReturn } from '../auth/google-return'
import GoogleNotice from '../auth/GoogleNotice'
import { GoogleReauthButton } from '../auth/GoogleSignIn'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { AltName } from '../ui/AltName'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { gradebookExportUrl } from '../workspace/gradebook-api'
import { DELETE_COUNT_KINDS, deleteMember, deletionPreviewQuery, memberDeleteErrorKey, nameMatches } from '../workspace/member-delete-api'

// The professor deletes a student from their class permanently (M10-T07c2; spec
// docs/specs/class-members.md). A "Zone sensible" section on the student's page
// and its dialog: the counts of what goes, the effect on the class, a link to
// export the gradebook first, then the name typed and the password.

/** The section at the end of the student's page; the caller hides it in a read-only class and under impersonation. */
export function MemberDeleteSection({ orgId, classId, memberId, name }: { orgId: string; classId: string; memberId: string; name: string }) {
  const { t } = useI18n()
  // Back from confirming with Google: the dialog opens again.
  const google = useGoogleReturn(true)
  const [open, setOpen] = useState(Boolean(google.result || google.error))
  return (
    <section data-testid="member-delete" aria-labelledby="member-delete-title" className="rounded-2xl border border-danger-fg/40 bg-surface p-5 shadow-sm">
      <h2 data-testid="member-delete-title" id="member-delete-title" className="text-base font-semibold text-danger-fg">
        {t('memberDelete.section')}
      </h2>
      <p data-testid="member-delete-hint" className="mb-3 mt-1 text-sm text-fg-muted">
        {t('memberDelete.hint')}
      </p>
      <Button testId="member-delete-open" variant="danger" onClick={() => setOpen(true)}>
        {t('memberDelete.open')}
      </Button>
      {open && <MemberDeleteDialog orgId={orgId} classId={classId} memberId={memberId} name={name} google={google} onClose={() => setOpen(false)} />}
    </section>
  )
}

interface Props {
  orgId: string
  classId: string
  memberId: string
  name: string
  google?: GoogleReturn
  onClose: () => void
}

/** Mounted only while open: the preview is read each time it opens. */
export function MemberDeleteDialog({ orgId, classId, memberId, name, google, onClose }: Props) {
  const { t, locale } = useI18n()
  const toast = useToast()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const preview = useQuery(deletionPreviewQuery(classId, memberId))
  const [typed, setTyped] = useState('')
  const [password, setPassword] = useState('')
  const useGoogle = useQuery(meQuery).data?.has_password === false
  const p = preview.data
  const shownName = p?.member.display_name ?? name
  const altName = p?.member.alt_name ?? null
  const remove = useMutation({
    mutationFn: () => deleteMember(queryClient, classId, memberId, typed, useGoogle ? null : password),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('memberDelete.done', { name: `⁨${shownName}⁩` }) })
      onClose()
      void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'students' } })
    },
    onError: () => setPassword(''),
  })
  const close = () => {
    if (!remove.isPending) onClose()
  }
  const ready = p !== undefined && !p.read_only && (nameMatches(typed, shownName) || (altName !== null && nameMatches(typed, altName))) && (useGoogle || password !== '')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !remove.isPending) remove.mutate()
  }

  return (
    <Modal
      testId="member-delete-dialog"
      open
      onClose={close}
      title={t('memberDelete.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="member-delete-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="member-delete-submit" type="submit" form="member-delete-form" variant="danger" loading={remove.isPending} disabled={!ready}>
            {t('memberDelete.submit')}
          </Button>
        </>
      }
    >
      {preview.isPending ? (
        <SkeletonText testId="member-delete-loading" lines={4} />
      ) : preview.isError ? (
        <FormError testId="member-delete-preview-error" message={t(memberDeleteErrorKey(preview.error))} />
      ) : (
        <form id="member-delete-form" data-testid="member-delete-form" className="flex flex-col gap-4" onSubmit={submit}>
          <p data-testid="member-delete-who" className="text-sm">
            <bdi data-testid="member-delete-name" className="font-semibold">
              {shownName}
            </bdi>{' '}
            <AltName name={altName} testId="member-delete-alt-name" />{' '}
            <bdi data-testid="member-delete-email" dir="ltr" className="text-fg-muted">
              {preview.data.member.email}
            </bdi>
          </p>
          {preview.data.read_only && <FormError testId="member-delete-read-only" message={t('class.error.readOnly')} />}
          <Counts counts={preview.data.counts} />
          <div data-testid="member-delete-effect" className="rounded-xl bg-danger-subtle p-4 text-sm text-danger-fg">
            <p data-testid="member-delete-effect-body">{t('memberDelete.effect')}</p>
            <p data-testid="member-delete-irreversible" className="mt-1 font-medium">
              {t('memberDelete.irreversible')}
            </p>
          </div>
          <p data-testid="member-delete-alternative" className="text-sm text-fg-muted">
            {t('memberDelete.alternative')}
          </p>
          <a data-testid="member-delete-export" href={gradebookExportUrl(classId, 'xlsx', locale)} download className={`${buttonClasses('secondary', 'md')} self-start`}>
            {t('memberDelete.export')}
          </a>
          <Input
            testId="member-delete-name-input"
            label={t('memberDelete.typeName', { name: `⁨${shownName}⁩` })}
            hint={t('memberDelete.typeNameHint')}
            autoComplete="off"
            value={typed}
            required
            onChange={(e) => setTyped(e.target.value)}
          />
          {useGoogle ? (
            <>
              {google && <GoogleNotice testId="member-delete-google-notice" back={google} />}
              <GoogleReauthButton testId="member-delete-reauth" />
            </>
          ) : (
            <Input
              testId="member-delete-password"
              label={t('memberDelete.password')}
              hint={t('memberDelete.passwordHint')}
              type="password"
              autoComplete="current-password"
              dir="ltr"
              value={password}
              required
              onChange={(e) => setPassword(e.target.value)}
            />
          )}
          {remove.isError && <FormError testId="member-delete-error" message={t(useGoogle && isApiError(remove.error) && remove.error.code === 'reauth_required' ? 'google.reauthNeeded' : memberDeleteErrorKey(remove.error))} />}
        </form>
      )}
    </Modal>
  )
}

function Counts({ counts }: { counts: Record<(typeof DELETE_COUNT_KINDS)[number], number> }) {
  const { t } = useI18n()
  const shown = DELETE_COUNT_KINDS.filter((k) => counts[k] > 0)
  return (
    <div data-testid="member-delete-counts-wrap">
      <h3 data-testid="member-delete-counts-title" className="mb-2 text-sm font-semibold text-fg-muted">
        {t('memberDelete.counts')}
      </h3>
      {shown.length === 0 ? (
        <p data-testid="member-delete-counts-empty" className="text-sm text-fg-muted">
          {t('memberDelete.countsEmpty')}
        </p>
      ) : (
        <ul data-testid="member-delete-counts" className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-2">
          {shown.map((k) => (
            <li key={k} data-testid={`member-delete-count-${k}`} className="flex justify-between gap-3 border-b border-border py-1">
              <span data-testid={`member-delete-count-${k}-label`}>{t(`memberDelete.count.${k}`)}</span>
              <span data-testid={`member-delete-count-${k}-value`} className="tabular-nums font-medium">
                {counts[k]}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
