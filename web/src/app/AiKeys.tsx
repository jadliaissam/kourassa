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
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { aiKeys, aiKeysQuery, DEFAULT_MODEL, deleteAiKey, isAiOff, PROVIDER_NAME, PROVIDERS, putAiKey, type AiKey, type AiKeyInput, type KeyScope, type Provider } from './ai-api'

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
    onSettled: () => qc.invalidateQueries({ queryKey: aiKeys(scope) }),
  })

  const off = keys.isError && isAiOff(keys.error)
  if (keys.isError && ((off && whenOff === 'hide') || (isApiError(keys.error) && keys.error.status === 404))) return null
  const byProvider = new Map(keys.data?.map((k) => [k.provider, k]))
  const current = editing ? byProvider.get(editing) : undefined

  return (
    <section data-testid={testId} className="rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid={`${testId}-title`} className="text-base font-semibold">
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

function KeyRow({ testId, provider, saved, onEdit, onRemove }: { testId: string; provider: Provider; saved?: AiKey; onEdit: () => void; onRemove: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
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
    </li>
  )
}

type Field = 'key' | 'label' | 'model' | 'base_url'
const FIELD_OF: Partial<Record<string, Field>> = {
  invalid_key: 'key',
  key_required: 'key',
  invalid_label: 'label',
  invalid_model: 'model',
  invalid_base_url: 'base_url',
}
const FIELD_ERROR: Partial<Record<string, MessageKey>> = {
  invalid_key: 'ai.keys.error.invalidKey',
  invalid_label: 'ai.keys.error.invalidLabel',
  invalid_model: 'ai.keys.error.invalidModel',
  invalid_base_url: 'ai.keys.error.invalidBaseUrl',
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
    setLocal(null)
    const input: AiKeyInput = { label: label.trim(), model: model.trim() }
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
        {formError && <FormError testId={`${testId}-error`} message={formError} />}
      </form>
    </Modal>
  )
}
