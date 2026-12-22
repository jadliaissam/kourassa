// The AI connector's "Fournisseurs" tab (MCP-T04; spec docs/specs/mcp.md
// "Accepted AI providers", "As built (MCP-T01)"): the providers allowed to
// connect, each turned on or off (off revokes its connections, after a
// warning), added, edited or deleted (refused once a connection used it:
// turn it off instead).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { errorMessageKey } from '../api/messages'
import { McpProviderLogo } from '../app/McpProviderLogo'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'
import {
  createMcpProvider,
  deleteMcpProvider,
  mcpAdminKeys,
  mcpProvidersQuery,
  updateMcpProvider,
  type MatchKind,
  type McpProvider,
  type ProviderInput,
} from './mcp-api'
import { ConfirmModal, FormError } from './period-ui'

const PROVIDER_ERRORS: Partial<Record<string, MessageKey>> = {
  bad_name: 'mcp.providers.badName',
  bad_logo_url: 'mcp.providers.badLogo',
  bad_matches: 'mcp.providers.badMatches',
  match_taken: 'mcp.providers.matchTaken',
  provider_has_grants: 'mcp.providers.hasGrants',
}

const KIND_TEXT: Record<MatchKind, MessageKey> = { cimd_host: 'mcp.providers.kind.cimd', redirect_host: 'mcp.providers.kind.redirect' }

const inputOf = (p: McpProvider): ProviderInput => ({ name: p.name, logo_url: p.logo_url, enabled: p.enabled, matches: p.matches })

export function McpProvidersTab() {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const list = useQuery(mcpProvidersQuery)
  const [editing, setEditing] = useState<McpProvider | 'new' | null>(null)
  const [turnOff, setTurnOff] = useState<McpProvider | null>(null)
  const [removing, setRemoving] = useState<McpProvider | null>(null)
  const refresh = () => qc.invalidateQueries({ queryKey: mcpAdminKeys.all })
  const toggle = useMutation({
    mutationFn: ({ p, enabled }: { p: McpProvider; enabled: boolean }) => updateMcpProvider(p.id, { ...inputOf(p), enabled }),
    onSuccess: (p) => {
      setTurnOff(null)
      toast.push({ kind: 'success', message: t(p.enabled ? 'mcp.providers.turnedOn' : 'mcp.providers.turnedOff', { name: p.name }) })
    },
    onError: (err) => {
      setTurnOff(null)
      toast.push({ kind: 'error', message: t(errorMessageKey(err, PROVIDER_ERRORS)) })
    },
    onSettled: refresh,
  })
  const remove = useMutation({
    mutationFn: (p: McpProvider) => deleteMcpProvider(p.id),
    onSuccess: () => {
      setRemoving(null)
      toast.push({ kind: 'success', message: t('mcp.providers.deleted') })
    },
    onSettled: refresh,
  })

  return (
    <div data-testid="mcp-providers" className="flex flex-col gap-4">
      <div data-testid="mcp-providers-bar" className="flex flex-wrap items-center justify-end gap-3">
        <Button testId="mcp-providers-add" icon="plus" onClick={() => setEditing('new')}>
          {t('mcp.providers.add')}
        </Button>
      </div>
      {list.isPending ? (
        <SkeletonText testId="mcp-providers-loading" lines={4} />
      ) : list.isError ? (
        <FormError testId="mcp-providers-error" message={t(errorMessageKey(list.error))} />
      ) : list.data.length === 0 ? (
        <EmptyState testId="mcp-providers-empty" icon="sparkles" title={t('mcp.providers.empty')} />
      ) : (
        <ul data-testid="mcp-providers-list" className="flex flex-col gap-3">
          {list.data.map((p) => {
            const id = `mcp-provider-${p.id}`
            return (
              <li key={p.id} data-testid={id} className="flex flex-wrap items-start gap-3 rounded-2xl border border-border bg-surface px-4 py-3.5">
                <McpProviderLogo testId={`${id}-logo`} provider={p} />
                <div data-testid={`${id}-text`} className="min-w-0 flex-1">
                  <p data-testid={`${id}-name`} className="flex flex-wrap items-center gap-2 font-medium">
                    <bdi data-testid={`${id}-name-text`}>{p.name}</bdi>
                    <Badge testId={`${id}-state`} tone={p.enabled ? 'success' : 'neutral'}>
                      {t(p.enabled ? 'mcp.providers.on' : 'mcp.providers.off')}
                    </Badge>
                  </p>
                  <ul data-testid={`${id}-matches`} className="mt-1 flex flex-wrap gap-1.5">
                    {p.matches.map((m) => (
                      <li key={`${m.kind}-${m.value}`} data-testid={`${id}-match-${m.kind}-${m.value.replace(/[^a-z0-9]+/g, '-')}`} className="text-xs text-fg-muted">
                        <Badge testId={`${id}-match-${m.kind}-${m.value.replace(/[^a-z0-9]+/g, '-')}-badge`}>
                          {t(KIND_TEXT[m.kind])} · <bdi data-testid={`${id}-match-${m.kind}-${m.value.replace(/[^a-z0-9]+/g, '-')}-host`} dir="ltr">{m.value}</bdi>
                        </Badge>
                      </li>
                    ))}
                  </ul>
                  <p data-testid={`${id}-professors`} className="mt-1 text-xs text-fg-muted">
                    {t('mcp.providers.professors', { count: p.professors })}
                  </p>
                </div>
                <div data-testid={`${id}-actions`} className="flex flex-wrap items-center gap-2">
                  <div data-testid={`${id}-switch-wrap`} className="min-w-32">
                    <Switch
                      testId={`${id}-enabled`}
                      label={t('mcp.providers.enabled', { name: p.name })}
                      hideLabel
                      checked={p.enabled}
                      disabled={toggle.isPending && toggle.variables?.p.id === p.id}
                      onChange={(e) => (e.target.checked ? toggle.mutate({ p, enabled: true }) : setTurnOff(p))}
                    />
                  </div>
                  <Button testId={`${id}-edit`} variant="secondary" size="sm" onClick={() => setEditing(p)}>
                    {t('common.edit')}
                  </Button>
                  <Button testId={`${id}-delete`} variant="ghost" size="sm" onClick={() => setRemoving(p)}>
                    {t('common.delete')}
                  </Button>
                </div>
              </li>
            )
          })}
        </ul>
      )}
      {editing !== null && <ProviderDialog provider={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
      <ConfirmModal
        testId="mcp-provider-off-confirm"
        open={turnOff !== null}
        title={t('mcp.providers.offTitle', { name: turnOff?.name ?? '' })}
        body={t('mcp.providers.offBody')}
        confirmLabel={t('mcp.providers.offConfirm')}
        pending={toggle.isPending}
        onConfirm={() => turnOff && toggle.mutate({ p: turnOff, enabled: false })}
        onClose={() => setTurnOff(null)}
      />
      <ConfirmModal
        testId="mcp-provider-delete-confirm"
        open={removing !== null}
        title={t('mcp.providers.deleteTitle', { name: removing?.name ?? '' })}
        body={t('mcp.providers.deleteBody')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        disabled={remove.isError}
        error={remove.error ? t(errorMessageKey(remove.error, PROVIDER_ERRORS)) : undefined}
        onConfirm={() => removing && remove.mutate(removing)}
        onClose={() => {
          setRemoving(null)
          remove.reset()
        }}
      />
    </div>
  )
}

let rowSeq = 0
const row = (kind: MatchKind, value: string): MatchRow => ({ key: rowSeq++, kind, value })

interface MatchRow {
  key: number
  kind: MatchKind
  value: string
}

function ProviderDialog({ provider, onClose }: { provider: McpProvider | null; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [name, setName] = useState(provider?.name ?? '')
  const [logo, setLogo] = useState(provider?.logo_url ?? '')
  const [enabled, setEnabled] = useState(provider?.enabled ?? true)
  const [matches, setMatches] = useState<MatchRow[]>(() => (provider?.matches.length ? provider.matches.map((m) => row(m.kind, m.value)) : [row('redirect_host', '')]))
  const save = useMutation({
    mutationFn: () => {
      const body: ProviderInput = {
        name: name.trim(),
        logo_url: logo.trim() || null,
        enabled,
        matches: matches.filter((m) => m.value.trim()).map((m) => ({ kind: m.kind, value: m.value.trim().toLowerCase() })),
      }
      return provider ? updateMcpProvider(provider.id, body) : createMcpProvider(body)
    },
    onSuccess: (p) => {
      toast.push({ kind: 'success', message: t('mcp.providers.saved', { name: p.name }) })
      onClose()
    },
    onSettled: () => qc.invalidateQueries({ queryKey: mcpAdminKeys.all }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!save.isPending) save.mutate()
  }
  const turningOff = provider?.enabled === true && !enabled
  return (
    <Dialog
      testId="mcp-provider-dialog"
      open
      onClose={onClose}
      busy={save.isPending}
      title={t(provider ? 'mcp.providers.editTitle' : 'mcp.providers.add')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="mcp-provider-dialog-cancel" variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="mcp-provider-dialog-submit" type="submit" form="mcp-provider-form" loading={save.isPending}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      <form id="mcp-provider-form" data-testid="mcp-provider-form" noValidate onSubmit={submit} onChange={() => save.error && save.reset()} className="flex flex-col gap-4">
        <Input testId="mcp-provider-name" label={t('mcp.providers.name')} value={name} maxLength={80} onChange={(e) => setName(e.target.value)} />
        <Input
          testId="mcp-provider-logo"
          label={t('mcp.providers.logo')}
          hint={t('mcp.providers.logoHint')}
          dir="ltr"
          value={logo}
          onChange={(e) => setLogo(e.target.value)}
        />
        <Switch testId="mcp-provider-enabled" label={t('mcp.providers.on')} checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
        {turningOff && (
          <p data-testid="mcp-provider-off-warning" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
            {t('mcp.providers.offBody')}
          </p>
        )}
        <fieldset data-testid="mcp-provider-matches" className="flex flex-col gap-2">
          <legend data-testid="mcp-provider-matches-legend" className="mb-1 text-sm font-semibold">
            {t('mcp.providers.matches')}
          </legend>
          <p data-testid="mcp-provider-matches-hint" className="text-xs text-fg-muted">
            {t('mcp.providers.matchesHint')}
          </p>
          {matches.map((m, i) => (
            <div key={m.key} data-testid={`mcp-provider-match-${i}`} className="flex flex-wrap items-end gap-2">
              <div data-testid={`mcp-provider-match-${i}-kind-wrap`} className="w-44">
                <Select
                  testId={`mcp-provider-match-${i}-kind`}
                  label={t('mcp.providers.kind')}
                  value={m.kind}
                  options={[
                    { value: 'redirect_host', label: t(KIND_TEXT.redirect_host) },
                    { value: 'cimd_host', label: t(KIND_TEXT.cimd_host) },
                  ]}
                  onChange={(e) => setMatches(matches.map((x) => (x.key === m.key ? { ...x, kind: e.target.value as MatchKind } : x)))}
                />
              </div>
              <div data-testid={`mcp-provider-match-${i}-host-wrap`} className="min-w-0 flex-1">
                <Input
                  testId={`mcp-provider-match-${i}-host`}
                  label={t('mcp.providers.host')}
                  dir="ltr"
                  placeholder="claude.ai"
                  value={m.value}
                  onChange={(e) => setMatches(matches.map((x) => (x.key === m.key ? { ...x, value: e.target.value } : x)))}
                />
              </div>
              <Button
                testId={`mcp-provider-match-${i}-remove`}
                variant="ghost"
                size="sm"
                disabled={matches.length === 1}
                onClick={() => setMatches(matches.filter((x) => x.key !== m.key))}
              >
                {t('mcp.providers.removeHost')}
              </Button>
            </div>
          ))}
          <Button
            testId="mcp-provider-match-add"
            variant="secondary"
            size="sm"
            className="self-start"
            icon="plus"
            disabled={matches.length >= 20}
            onClick={() => setMatches([...matches, row('redirect_host', '')])}
          >
            {t('mcp.providers.addHost')}
          </Button>
        </fieldset>
        {save.error && <FormError testId="mcp-provider-dialog-error" message={t(errorMessageKey(save.error, PROVIDER_ERRORS))} />}
      </form>
    </Dialog>
  )
}
