// The AI keys card (M9-T01b; spec docs/specs/ai.md "Keys"), one row per
// provider: a professor's own keys on /account, an org's keys on the admin's
// org page. A key is typed once in a dialog, sent, and never shown again: the
// row shows `•••• last4`, the label, the model and the base URL. Editing
// without typing the key keeps the stored one (label and model only); a new
// base URL needs the key again (the server refuses it otherwise). Off on the
// server (503 ai_unavailable): hidden, or a note for the admin. An
// impersonating admin reads 404: hidden (the caller hides it first anyway).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import {
  aiKeys,
  aiKeysQuery,
  aiRequestQuery,
  DEFAULT_MODEL,
  deleteAiKey,
  isAiOff,
  isSettled,
  parsePrice,
  PROVIDER_NAME,
  PROVIDERS,
  putAiKey,
  testAiKey,
  usageScopeKey,
  type AiKey,
  type AiKeyInput,
  type KeyScope,
  type Provider,
} from './ai-api'

interface AiKeysProps {
  scope: KeyScope
  /** The section's data-testid; rows are `${testId}-${provider}`. */
  testId: string
  title: MessageKey
  hint: MessageKey
  /** AI off on the server: hide the card (professor) or say so (admin). */
  whenOff: 'hide' | 'note'
}

export function AiKeys({ scope, testId, title, hint, whenOff }: AiKeysProps) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const keys = useQuery(aiKeysQuery(scope))
  const [editing, setEditing] = useState<Provider | null>(null)
  const [removing, setRemoving] = useState<Provider | null>(null)
  const remove = useMutation({
    mutationFn: (p: Provider) => deleteAiKey(scope, p),
    onSuccess: (_, p) => {
      setRemoving(null)
      qc.setQueryData<AiKey[]>(aiKeys(scope), (old) => old?.filter((k) => k.provider !== p))
      toast.push({ kind: 'success', message: t('ai.keys.deleted') })
    },
    onError: (err) => {
      setRemoving(null)
      toast.push({ kind: 'error', message: t(errorMessageKey(err)) })
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: aiKeys(scope) })
      // The estimates use the key's current prices.
      void qc.invalidateQueries({ queryKey: usageScopeKey(scope) })
    },
  })

  const off = keys.isError && isAiOff(keys.error)
  if (keys.isError && ((off && whenOff === 'hide') || (isApiError(keys.error) && keys.error.status === 404))) return null
  const byProvider = new Map(keys.data?.map((k) => [k.provider, k]))
  const current = editing ? byProvider.get(editing) : undefined

  return (
    <section data-testid={testId} className="scroll-mt-4 rounded-2xl border border-border bg-surface px-4 py-3.5 md:rounded-3xl md:px-6 md:py-5.5">
      <h2 data-testid={`${testId}-title`} className="text-heading md:text-title-3">
        {t(title)}
      </h2>
      <p data-testid={`${testId}-hint`} className="mb-4 text-sm text-fg-muted">
        {t(hint)}
      </p>
      {keys.isPending ? (
        <SkeletonText testId={`${testId}-loading`} lines={3} />
      ) : off ? (
        <p data-testid={`${testId}-off`} className="rounded-lg bg-surface-muted px-3 py-2 text-sm text-fg-muted">
          {t('ai.keys.unavailable')}
        </p>
      ) : keys.isError ? (
        <FormError testId={`${testId}-error`} message={t(errorMessageKey(keys.error))} />
      ) : (
        <ul data-testid={`${testId}-list`} className="divide-y divide-border">
          {PROVIDERS.map((p) => (
            <KeyRow
              key={p}
              testId={`${testId}-${p}`}
              provider={p}
              saved={byProvider.get(p)}
              scope={scope}
              onEdit={() => setEditing(p)}
              onRemove={() => setRemoving(p)}
            />
          ))}
        </ul>
      )}
      {editing && (
        <KeyDialog
          key={editing}
          testId={`${testId}-dialog`}
          scope={scope}
          provider={editing}
          saved={current}
          onClose={() => setEditing(null)}
        />
      )}
      <ConfirmModal
        testId={`${testId}-confirm`}
        open={removing !== null}
        title={removing ? t('ai.keys.confirmTitle', { provider: t(PROVIDER_NAME[removing]) }) : ''}
        body={t('ai.keys.confirmBody')}
        confirmLabel={t('ai.keys.delete')}
        pending={remove.isPending}
        onConfirm={() => removing && remove.mutate(removing)}
        onClose={() => setRemoving(null)}
      />
    </section>
  )
}

function KeyRow({
  testId,
  provider,
  saved,
  scope,
  onEdit,
  onRemove,
}: {
  testId: string
  provider: Provider
  saved?: AiKey
  /** The key test (M9-T02c; AI-T01 for the org's keys): the same row for both scopes. */
  scope: KeyScope
  onEdit: () => void
  onRemove: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const test = useKeyTest(scope, provider, saved)
  return (
    <li data-testid={testId} className="flex flex-wrap items-center justify-between gap-3 py-3">
      <div data-testid={`${testId}-text`} className="min-w-0">
        <p data-testid={`${testId}-name`} className="flex flex-wrap items-center gap-2 font-medium">
          {t(PROVIDER_NAME[provider])}
          {saved ? (
            <Badge testId={`${testId}-last4`} tone="success">
              {/* The key's end, left to right in both languages. */}
              <bdi data-testid={`${testId}-last4-text`} dir="ltr">
                •••• {saved.last4}
              </bdi>
            </Badge>
          ) : (
            <Badge testId={`${testId}-none`}>{t('ai.keys.none')}</Badge>
          )}
        </p>
        {saved && (
          <p data-testid={`${testId}-meta`} className="text-sm break-words text-fg-muted">
            {saved.label && (
              <>
                <bdi data-testid={`${testId}-label`}>{saved.label}</bdi>
                {' · '}
              </>
            )}
            <bdi data-testid={`${testId}-model`} dir="ltr">
              {saved.model}
            </bdi>
            {saved.base_url && (
              <>
                {' · '}
                <bdi data-testid={`${testId}-base-url`} dir="ltr">
                  {saved.base_url}
                </bdi>
              </>
            )}
            {' · '}
            <span data-testid={`${testId}-updated`}>{t('ai.keys.updated', { when: fmt.relative(saved.updated_at) })}</span>
          </p>
        )}
      </div>
      <div data-testid={`${testId}-actions`} className="flex flex-wrap gap-2">
        {saved ? (
          <>
            <Button testId={`${testId}-test`} variant="secondary" size="sm" loading={test.running} onClick={test.start}>
              {t('ai.test.button')}
            </Button>
            <Button testId={`${testId}-edit`} variant="secondary" size="sm" onClick={onEdit}>
              {t('ai.keys.edit')}
            </Button>
            <Button testId={`${testId}-delete`} variant="ghost" size="sm" onClick={onRemove}>
              {t('ai.keys.delete')}
            </Button>
          </>
        ) : (
          <Button testId={`${testId}-add`} variant="secondary" size="sm" onClick={onEdit}>
            {t('ai.keys.add')}
          </Button>
        )}
      </div>
      {saved && test.shown && <KeyTestResult testId={`${testId}-test-result`} test={test} />}
    </li>
  )
}

// The key test (M9-T02c; docs/specs/ai.md "Key test screen"). The POST
// answers 202 with a request id; the result is read from GET
// /app/ai/requests/{id} (the admin's: /app/admin/ai/requests/{id}), refetched when `ai.request_done` arrives (ai-api).
// A result belongs to the key it tested: once the key is replaced or deleted
// (another `updated_at`), it is no longer shown.

const TEST_REASON: Partial<Record<string, MessageKey>> = {
  ai_key_rejected: 'ai.test.error.keyRejected',
  ai_provider_busy: 'ai.test.error.providerBusy',
  ai_provider_error: 'ai.test.error.providerError',
  ai_bad_output: 'ai.test.error.badOutput',
  ai_address_refused: 'ai.test.error.addressRefused',
  ai_no_key: 'ai.test.error.noKey',
  ai_key_unreadable: 'ai.test.error.keyUnreadable',
  ai_timeout: 'ai.test.error.timeout',
  ai_unsupported: 'ai.test.error.unsupported',
}
const START_ERROR: Partial<Record<string, MessageKey>> = {
  ai_busy: 'ai.test.busy',
  ai_rate_limited: 'ai.usage.rateLimited',
  ai_cap_reached: 'ai.usage.capReached',
  ai_unsupported: 'ai.test.unsupported',
  ai_unavailable: 'ai.keys.unavailable',
}

type KeyTest = ReturnType<typeof useKeyTest>

function useKeyTest(scope: KeyScope, provider: Provider, saved: AiKey | undefined) {
  const qc = useQueryClient()
  const [run, setRun] = useState<{ id: string; keyAt: string } | null>(null)
  const keyAt = saved?.updated_at ?? ''
  // The mutation's variables name the key version it tested.
  const start = useMutation({
    mutationFn: (at: string) => testAiKey(scope, provider).then((r) => ({ ...r, at })),
    onSuccess: (r) => {
      setRun({ id: r.id, keyAt: r.at })
      // The new request counts against the month at once.
      void qc.invalidateQueries({ queryKey: usageScopeKey(scope) })
    },
    onError: (err) => {
      // The key went meanwhile (another tab): the list is read again and the row
      // turns back to "Ajouter une clé" (its result goes with the key).
      if (isApiError(err) && err.status === 404) void qc.invalidateQueries({ queryKey: aiKeys(scope) })
    },
  })
  const current = run !== null && run.keyAt === keyAt ? run.id : null
  const startError = start.isError && start.variables === keyAt ? start.error : null
  const request = useQuery({ ...aiRequestQuery(current ?? '', scope), enabled: current !== null })
  const settled = isSettled(request.data)
  return {
    start: () => {
      if (start.isPending) return
      setRun(null)
      start.mutate(keyAt)
    },
    running: start.isPending || (current !== null && !settled && !request.isError),
    shown: start.isPending || startError !== null || current !== null,
    startError,
    request: current !== null ? request : null,
  }
}

function KeyTestResult({ testId, test }: { testId: string; test: KeyTest }) {
  const { t } = useI18n()
  const r = test.request?.data
  let tone: 'muted' | 'success' | 'danger' = 'muted'
  let text: string
  if (test.startError) {
    tone = 'danger'
    text = t(errorMessageKey(test.startError, START_ERROR))
  } else if (test.request?.isError) {
    tone = 'danger'
    text = t(errorMessageKey(test.request.error))
  } else if (r?.status === 'done') {
    tone = 'success'
    text = t('ai.test.ok')
  } else if (r?.status === 'failed') {
    tone = 'danger'
    text = t('ai.test.failed', { reason: t(TEST_REASON[r.error_code ?? ''] ?? 'ai.test.error.generic') })
  } else {
    text = t('ai.test.running')
  }
  return (
    <div
      data-testid={testId}
      data-state={tone === 'muted' ? 'running' : tone === 'success' ? 'ok' : 'failed'}
      role="status"
      className={cn(
        'basis-full animate-fade-in rounded-lg motion-reduce:animate-none px-3 py-2 text-sm',
        tone === 'success' ? 'bg-success-subtle text-success-fg' : tone === 'danger' ? 'bg-danger-subtle text-danger-fg' : 'bg-surface-muted text-fg-muted',
      )}
    >
      <p data-testid={`${testId}-text`}>{text}</p>
      {r?.status === 'failed' && r.provider_code && (
        <p data-testid={`${testId}-code`} className="mt-1 text-xs">
          {t('ai.test.providerCode')}{' '}
          <bdi data-testid={`${testId}-code-value`} dir="ltr" className="font-mono">
            {r.provider_code}
          </bdi>
        </p>
      )}
    </div>
  )
}

type Field = 'key' | 'label' | 'model' | 'base_url' | 'price_in' | 'price_out'
const FIELD_OF: Partial<Record<string, Field>> = {
  invalid_key: 'key',
  key_required: 'key',
  invalid_label: 'label',
  invalid_model: 'model',
  invalid_base_url: 'base_url',
  invalid_price_in_per_mtok: 'price_in',
  invalid_price_out_per_mtok: 'price_out',
}
const FIELD_ERROR: Partial<Record<string, MessageKey>> = {
  invalid_key: 'ai.keys.error.invalidKey',
  invalid_label: 'ai.keys.error.invalidLabel',
  invalid_model: 'ai.keys.error.invalidModel',
  invalid_base_url: 'ai.keys.error.invalidBaseUrl',
  invalid_price_in_per_mtok: 'ai.keys.error.invalidPrice',
  invalid_price_out_per_mtok: 'ai.keys.error.invalidPrice',
  conflict: 'ai.keys.error.conflict',
  ai_unavailable: 'ai.keys.unavailable',
}

/**
 * Adds or edits one provider's key. Mounted only while open, so the typed key
 * lives in this component's state only and is gone once it closes.
 */
function KeyDialog({ testId, scope, provider, saved, onClose }: { testId: string; scope: KeyScope; provider: Provider; saved?: AiKey; onClose: () => void }) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const [key, setKey] = useState('')
  const [label, setLabel] = useState(saved?.label ?? '')
  const [model, setModel] = useState(saved?.model ?? DEFAULT_MODEL[provider])
  const [baseUrl, setBaseUrl] = useState(saved?.base_url ?? '')
  const [priceIn, setPriceIn] = useState(saved?.price_in_per_mtok != null ? String(saved.price_in_per_mtok) : '')
  const [priceOut, setPriceOut] = useState(saved?.price_out_per_mtok != null ? String(saved.price_out_per_mtok) : '')
  const [local, setLocal] = useState<{ field: Field; message: MessageKey } | null>(null)
  const urlChanged = provider === 'openai' && baseUrl.trim().replace(/\/+$/, '') !== (saved?.base_url ?? '')

  const [shown, setShown] = useState(false)
  const save = useMutation({
    mutationFn: (input: AiKeyInput) => putAiKey(scope, provider, input),
    // The body holds the typed key: dropped from the mutation cache as soon as the dialog is gone.
    gcTime: 0,
    onSuccess: (k) => {
      qc.setQueryData<AiKey[]>(aiKeys(scope), (old) => [...(old ?? []).filter((x) => x.provider !== provider), k])
      void qc.invalidateQueries({ queryKey: aiKeys(scope) })
      void qc.invalidateQueries({ queryKey: usageScopeKey(scope) })
      toast.push({ kind: 'success', message: t('ai.keys.saved') })
      onClose()
    },
  })

  const code = isApiError(save.error) ? save.error.code : null
  const serverField = code ? FIELD_OF[code] : undefined
  const fieldError = (f: Field): string | undefined => {
    if (local?.field === f) return t(local.message)
    if (serverField !== f || !code) return undefined
    if (code === 'key_required') return t(saved ? 'ai.keys.error.keyForUrl' : 'ai.keys.error.keyRequired')
    return t(FIELD_ERROR[code]!)
  }
  const formError = save.error && !serverField ? t(errorMessageKey(save.error, FIELD_ERROR)) : null

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (save.isPending) return
    const typed = key.trim()
    if (!typed && !saved) return setLocal({ field: 'key', message: 'ai.keys.error.keyRequired' })
    if (!typed && urlChanged) return setLocal({ field: 'key', message: 'ai.keys.error.keyForUrl' })
    if (!model.trim()) return setLocal({ field: 'model', message: 'ai.keys.error.modelRequired' })
    const pin = parsePrice(priceIn)
    if (pin === undefined) return setLocal({ field: 'price_in', message: 'ai.keys.error.invalidPrice' })
    const pout = parsePrice(priceOut)
    if (pout === undefined) return setLocal({ field: 'price_out', message: 'ai.keys.error.invalidPrice' })
    setLocal(null)
    // Both prices are always sent: an empty field clears its price.
    const input: AiKeyInput = { label: label.trim(), model: model.trim(), price_in_per_mtok: pin, price_out_per_mtok: pout }
    if (typed) input.key = typed
    if (provider === 'openai') input.base_url = baseUrl.trim() || null
    save.mutate(input)
  }
  const touched = () => {
    if (save.error) save.reset()
    if (local) setLocal(null)
  }
  const name = t(PROVIDER_NAME[provider])

  return (
    <Modal
      testId={testId}
      open
      onClose={onClose}
      busy={save.isPending}
      title={t(saved ? 'ai.keys.dialogEdit' : 'ai.keys.dialogAdd', { provider: name })}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${testId}-cancel`} variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${testId}-submit`} type="submit" form={`${testId}-form`} loading={save.isPending}>
            {t('ai.keys.save')}
          </Button>
        </>
      }
    >
      <form id={`${testId}-form`} data-testid={`${testId}-form`} noValidate onSubmit={submit} onChange={touched} className="grid gap-4">
        {/* A secret for another service, not this site's password: a text field masked
            by CSS, so no browser offers to save it as the Kourassa password. */}
        <Input
          testId={`${testId}-key`}
          type="text"
          label={t('ai.keys.key')}
          hint={saved ? t('ai.keys.keyKeep', { last4: saved.last4 }) : t('ai.keys.keyHint')}
          error={fieldError('key')}
          autoComplete="off"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          data-1p-ignore=""
          data-lpignore="true"
          dir="ltr"
          maxLength={512}
          className={shown ? undefined : '[-webkit-text-security:disc]'}
          value={key}
          onChange={(e) => setKey(e.target.value)}
          end={
            <Button
              testId={`${testId}-key-toggle`}
              variant="ghost"
              size="icon"
              className="size-8 rounded-md"
              aria-label={shown ? t('password.hide') : t('password.show')}
              title={shown ? t('password.hide') : t('password.show')}
              onClick={() => setShown((v) => !v)}
            >
              <Icon testId={`${testId}-key-toggle-icon`} name={shown ? 'eyeOff' : 'eye'} className="size-4" />
            </Button>
          }
        />
        <Input
          testId={`${testId}-label`}
          label={t('ai.keys.label')}
          error={fieldError('label')}
          maxLength={60}
          value={label}
          onChange={(e) => setLabel(e.target.value)}
        />
        <Input
          testId={`${testId}-model`}
          label={t('ai.keys.model')}
          hint={t('ai.keys.modelHint')}
          error={fieldError('model')}
          dir="ltr"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          maxLength={100}
          value={model}
          onChange={(e) => setModel(e.target.value)}
        />
        {provider === 'openai' && (
          <Input
            testId={`${testId}-base-url`}
            type="url"
            label={t('ai.keys.baseUrl')}
            hint={t('ai.keys.baseUrlHint')}
            error={fieldError('base_url')}
            dir="ltr"
            inputMode="url"
            placeholder="https://api.openai.com/v1"
            maxLength={300}
            value={baseUrl}
            onChange={(e) => setBaseUrl(e.target.value)}
          />
        )}
        <fieldset data-testid={`${testId}-prices`} className="grid gap-3 sm:grid-cols-2">
          <legend data-testid={`${testId}-prices-legend`} className="mb-1 text-sm font-medium">
            {t('ai.keys.prices')}
          </legend>
          <p data-testid={`${testId}-prices-hint`} className="text-sm text-fg-muted sm:col-span-2">
            {t('ai.keys.pricesHint')}
          </p>
          <Input
            testId={`${testId}-price-in`}
            label={t('ai.keys.priceIn')}
            error={fieldError('price_in')}
            inputMode="decimal"
            dir="ltr"
            autoComplete="off"
            maxLength={12}
            value={priceIn}
            onChange={(e) => setPriceIn(e.target.value)}
          />
          <Input
            testId={`${testId}-price-out`}
            label={t('ai.keys.priceOut')}
            error={fieldError('price_out')}
            inputMode="decimal"
            dir="ltr"
            autoComplete="off"
            maxLength={12}
            value={priceOut}
            onChange={(e) => setPriceOut(e.target.value)}
          />
        </fieldset>
        {formError && <FormError testId={`${testId}-error`} message={formError} />}
      </form>
    </Modal>
  )
}
