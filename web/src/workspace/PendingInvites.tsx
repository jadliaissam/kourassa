// The professor's open invitations to other orgs (backend:
// internal/invites/mine.go): an existing professor who left the invite page
// without joining joins from here.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { InfoBanner } from '../ui/InfoBanner'
import { useToast } from '../ui/toast-context'
import { acceptMyInvite, myInvitesQuery, type MyInvite } from './invite-api'
import { myOrgsQuery } from './workspace-api'

const ERRORS: Record<string, MessageKey> = {
  invite_expired: 'inviteAccept.error.expired',
  invite_revoked: 'inviteAccept.error.revoked',
  invite_used: 'inviteAccept.error.used',
  account_disabled: 'inviteAccept.error.account_disabled',
}

/** One banner per open invitation, with its Join button; nothing when there is none or during an impersonation. */
export function PendingInvites({ testId }: { testId: string }) {
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const invites = useQuery({ ...myInvitesQuery, enabled: !impersonating }).data ?? []
  if (impersonating || invites.length === 0) return null
  return (
    <div data-testid={testId} className="mb-4 flex flex-col gap-3">
      {invites.map((i) => (
        <PendingInvite key={i.id} testId={`${testId}-${i.id}`} invite={i} />
      ))}
    </div>
  )
}

function PendingInvite({ testId, invite }: { testId: string; invite: MyInvite }) {
  const { t } = useI18n()
  const toast = useToast()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const join = useMutation({
    mutationFn: () => acceptMyInvite(invite.id),
    onSuccess: async ({ org_id }) => {
      await queryClient.invalidateQueries({ queryKey: myOrgsQuery.queryKey })
      void queryClient.invalidateQueries({ queryKey: myInvitesQuery.queryKey })
      toast.push({ kind: 'success', message: t('myInvites.joined', { org: invite.org_name }) })
      // The workspace route switches the session to the new org.
      void navigate({ to: '/workspace/$orgId', params: { orgId: org_id } })
    },
    onError: (err) => {
      void queryClient.invalidateQueries({ queryKey: myInvitesQuery.queryKey })
      toast.push({ kind: 'error', message: t((isApiError(err) && ERRORS[err.code]) || errorMessageKey(err)) })
    },
  })
  return (
    <InfoBanner
      testId={testId}
      tone="info"
      icon="building"
      actions={
        <Button testId={`${testId}-join`} size="sm" loading={join.isPending} onClick={() => join.mutate()}>
          {t('myInvites.join')}
        </Button>
      }
    >
      {t('myInvites.text', { org: invite.org_name })}
    </InfoBanner>
  )
}
