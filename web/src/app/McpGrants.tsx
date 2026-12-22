// The professor's connected AI assistants (MCP-T04; spec docs/specs/mcp.md
// "Grants and revocation"): one row per active grant (provider, client, org,
// access, connected on, last use) with "Déconnecter" after a confirmation;
// with none, how to connect one (this site's /mcp address, to copy). The
// professor's own limits are not exposed by the API yet.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { ACCOUNT_CARD, ACCOUNT_CARD_TITLE } from '../pages/AccountParts'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { McpProviderLogo } from './McpProviderLogo'
import { mcpGrantsKey, mcpGrantsQuery, mcpServerUrl, revokeMcpGrant, SCOPE_WRITE, type McpGrant } from './mcp-api'

export function McpGrants({ testId }: { testId: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const grants = useQuery(mcpGrantsQuery)
  const [confirm, setConfirm] = useState<McpGrant | null>(null)
  const revoke = useMutation({
    mutationFn: (g: McpGrant) => revokeMcpGrant(g.id),
    onSuccess: () => {
      setConfirm(null)
      toast.push({ kind: 'success', message: t('mcp.grants.revoked') })
    },
    onError: (err) => {
      setConfirm(null)
      toast.push({ kind: 'error', message: t(errorMessageKey(err)) })
    },
    onSettled: () => qc.invalidateQueries({ queryKey: mcpGrantsKey }),
  })

  return (
    <section data-testid={testId} className={ACCOUNT_CARD}>
      <h2 data-testid={`${testId}-title`} className={ACCOUNT_CARD_TITLE}>
        {t('mcp.grants.title')}
      </h2>
      <p data-testid={`${testId}-hint`} className="mb-4 mt-1 text-body-sm text-fg-muted">
        {t('mcp.grants.hint')}
      </p>
      {grants.isPending ? (
        <SkeletonText testId={`${testId}-loading`} lines={2} />
      ) : grants.isError ? (
        <FormError testId={`${testId}-error`} message={t(errorMessageKey(grants.error))} />
      ) : grants.data.length === 0 ? (
        <HowToConnect testId={`${testId}-empty`} />
      ) : (
        <>
          <ul data-testid={`${testId}-list`} className="divide-y divide-border">
            {grants.data.map((g) => (
              <GrantRow key={g.id} testId={`${testId}-grant-${g.id}`} grant={g} onRevoke={() => setConfirm(g)} />
            ))}
          </ul>
          <HowToConnect testId={`${testId}-how`} compact />
        </>
      )}
      <ConfirmModal
        testId={`${testId}-confirm`}
        open={confirm !== null}
        title={t('mcp.grants.confirmTitle')}
        body={confirm ? t('mcp.grants.confirmBody', { client: confirm.client.name, org: confirm.org.name }) : ''}
        confirmLabel={t('mcp.grants.revoke')}
        pending={revoke.isPending}
        onConfirm={() => confirm && revoke.mutate(confirm)}
        onClose={() => setConfirm(null)}
      />
    </section>
  )
}

function GrantRow({ testId, grant: g, onRevoke }: { testId: string; grant: McpGrant; onRevoke: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <li data-testid={testId} className="flex flex-wrap items-center gap-3 py-3">
      <McpProviderLogo testId={`${testId}-logo`} provider={g.provider} />
      <div data-testid={`${testId}-text`} className="min-w-0 flex-1">
        <p data-testid={`${testId}-name`} className="flex flex-wrap items-center gap-2 font-medium">
          <bdi data-testid={`${testId}-provider`}>{g.provider.name}</bdi>
          <span data-testid={`${testId}-client`} className="text-sm font-normal text-fg-muted">
            <bdi data-testid={`${testId}-client-name`}>{g.client.name}</bdi>
          </span>
          <Badge testId={`${testId}-scope`} tone={g.scopes.includes(SCOPE_WRITE) ? 'warning' : 'neutral'}>
            {t(g.scopes.includes(SCOPE_WRITE) ? 'mcp.scope.write' : 'mcp.scope.read')}
          </Badge>
        </p>
        <p data-testid={`${testId}-meta`} className="text-sm text-fg-muted">
          {t('mcp.grants.meta', {
            org: g.org.name,
            since: fmt.date(g.created_at),
            used: g.last_used_at ? fmt.relative(g.last_used_at) : t('mcp.grants.neverUsed'),
          })}
        </p>
      </div>
      <Button testId={`${testId}-revoke`} variant="ghost" size="sm" onClick={onRevoke}>
        {t('mcp.grants.revoke')}
      </Button>
    </li>
  )
}

/** The address to give an AI client, with a copy button. */
function HowToConnect({ testId, compact = false }: { testId: string; compact?: boolean }) {
  const { t } = useI18n()
  const toast = useToast()
  const url = mcpServerUrl()
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url)
      toast.push({ kind: 'success', message: t('mcp.grants.copied') })
    } catch {
      toast.push({ kind: 'error', message: t('mcp.grants.copyFailed') })
    }
  }
  return (
    <div data-testid={testId} className={compact ? 'mt-3 flex flex-col gap-2' : 'flex flex-col gap-2 rounded-xl border border-accent/40 bg-accent/5 p-4'}>
      {!compact && (
        <p data-testid={`${testId}-text`} className="text-sm font-medium">
          {t('mcp.grants.empty')}
        </p>
      )}
      <p data-testid={`${testId}-howto`} className="text-sm text-fg-muted">
        {t('mcp.grants.howTo')}
      </p>
      <div data-testid={`${testId}-row`} className="flex flex-wrap items-end gap-2">
        <div data-testid={`${testId}-url-wrap`} className="min-w-0 flex-1">
          <Input testId={`${testId}-url`} label={t('mcp.grants.urlLabel')} value={url} readOnly dir="ltr" onFocus={(e) => e.currentTarget.select()} />
        </div>
        <Button testId={`${testId}-copy`} variant="secondary" onClick={() => void copy()}>
          {t('mcp.grants.copy')}
        </Button>
      </div>
    </div>
  )
}
