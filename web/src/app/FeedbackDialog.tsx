import { useMutation } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { useRef, useState, type ChangeEvent, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { BODY_MAX, SCREENSHOT_MAX_BYTES, SCREENSHOT_TYPES, sendFeedback, uploadScreenshot } from '../workspace/feedback-api'

// The professor's feedback form (M1-T24), from the account menu: the text,
// an optional screenshot, and (sent along, shown) the current page.

const ERRORS: Record<string, MessageKey> = {
  rate_limited: 'feedback.error.rateLimited',
  invalid_body: 'feedback.error.body',
  file_too_large: 'feedback.error.screenshot',
  type_not_allowed: 'feedback.error.screenshot',
  files_not_configured: 'files.error.files_not_configured',
  upload_refused: 'files.error.upload_refused',
  upload_missing: 'files.error.upload_missing',
  upload_mismatch: 'files.error.upload_mismatch',
  invalid_name: 'files.error.invalid_name',
}

export function FeedbackDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const toast = useToast()
  const page = useRouterState({ select: (s) => s.location.href })
  const [body, setBody] = useState('')
  const [shot, setShot] = useState<File | null>(null)
  const [pickError, setPickError] = useState<MessageKey | null>(null)
  // The uploaded screenshot's id: a retry after a refused send reuses it.
  const uploaded = useRef<{ file: File; id: string } | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const send = useMutation({
    mutationFn: async () => {
      if (shot && uploaded.current?.file !== shot) uploaded.current = { file: shot, id: await uploadScreenshot(shot) }
      await sendFeedback({ page, body: body.trim(), fileId: shot ? uploaded.current!.id : undefined })
    },
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('feedback.sent') })
      setBody('')
      setShot(null)
      uploaded.current = null
      close()
    },
  })
  // Closing forgets the errors (the text and screenshot stay for next time).
  const close = () => {
    send.reset()
    setPickError(null)
    onClose()
  }
  const err = send.error ? ((isApiError(send.error) && ERRORS[send.error.code]) || errorMessageKey(send.error)) : null

  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0] ?? null
    e.target.value = ''
    setPickError(null)
    if (!f) return
    const ext = f.name.split('.').pop()?.toLowerCase() ?? ''
    if (!SCREENSHOT_TYPES.includes(ext) || f.size === 0 || f.size > SCREENSHOT_MAX_BYTES) return setPickError('feedback.error.screenshot')
    setShot(f)
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (body.trim()) send.mutate()
  }

  return (
    <Modal
      testId="feedback-modal"
      open={open}
      onClose={close}
      title={t('feedback.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="feedback-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="feedback-submit" type="submit" form="feedback-form" loading={send.isPending} disabled={!body.trim()}>
            {t('feedback.send')}
          </Button>
        </>
      }
    >
      <form id="feedback-form" data-testid="feedback-form" onSubmit={submit} className="flex flex-col gap-4">
        <p data-testid="feedback-intro" className="text-sm text-fg-muted">
          {t('feedback.intro')}
        </p>
        <Textarea
          testId="feedback-body"
          label={t('feedback.body')}
          rows={6}
          maxLength={BODY_MAX}
          value={body}
          onChange={(e) => setBody(e.target.value)}
          hint={t('feedback.bodyHint', { count: BODY_MAX - body.length })}
          required
        />
        <div data-testid="feedback-screenshot" className="flex flex-wrap items-center gap-2">
          <input
            ref={input}
            data-testid="feedback-screenshot-input"
            type="file"
            accept="image/png,image/jpeg,image/webp"
            className="sr-only"
            tabIndex={-1}
            aria-hidden="true"
            onChange={pick}
          />
          <Button testId="feedback-screenshot-choose" variant="secondary" size="sm" onClick={() => input.current?.click()}>
            {t(shot ? 'feedback.screenshotReplace' : 'feedback.screenshotAdd')}
          </Button>
          {shot && (
            <>
              <span data-testid="feedback-screenshot-name" className="max-w-48 truncate text-sm">
                <bdi data-testid="feedback-screenshot-name-text">{shot.name}</bdi>
              </span>
              <Button testId="feedback-screenshot-remove" variant="ghost" size="sm" onClick={() => setShot(null)}>
                {t('feedback.screenshotRemove')}
              </Button>
            </>
          )}
        </div>
        {pickError && <FormError testId="feedback-screenshot-error" message={t(pickError)} />}
        <p data-testid="feedback-page" className="text-xs text-fg-muted">
          {t('feedback.page')} <bdi data-testid="feedback-page-url" dir="ltr" className="font-mono">{page}</bdi>
        </p>
        {err && <FormError testId="feedback-error" message={t(err)} />}
      </form>
    </Modal>
  )
}
