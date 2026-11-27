// The settings card of one logo or banner (MD-T02, docs/plans/MEDIA.md):
// preview, Choisir / Remplacer / Retirer, hint and errors. The image is saved
// as soon as it is picked. Imported by lazy pages only.
import { useMutation } from '@tanstack/react-query'
import { useRef, type ChangeEvent, type ReactNode } from 'react'
import { errorMessageKey } from '../api/messages'
import { MEDIA_ACCEPT, MediaError, processMedia, type MediaErrorCode, type MediaSlot } from '../api/media-image'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from './Button'
import { cn } from './cn'
import { useToast } from './toast-context'

/** The browser's refusals and the server's codes, with the words of this slot. */
function errorKeys(slot: MediaSlot): Record<MediaErrorCode, MessageKey> & Partial<Record<string, MessageKey>> {
  return {
    invalid_size: 'files.error.invalid_size',
    invalid_name: 'files.error.invalid_name',
    type_not_allowed: 'files.error.type_not_allowed',
    file_too_large: 'files.error.file_too_large',
    files_not_configured: 'files.error.files_not_configured',
    upload_refused: 'files.error.upload_refused',
    upload_missing: 'files.error.upload_missing',
    upload_mismatch: 'files.error.upload_mismatch',
    source_too_large: 'media.error.source_too_large',
    media_too_small: slot === 'logo' ? 'media.error.too_small.logo' : 'media.error.too_small.banner',
    image_dimensions: slot === 'logo' ? 'media.error.dimensions.logo' : 'media.error.dimensions.banner',
    invalid_image: 'media.error.invalid_image',
    invalid_file_id: 'media.error.invalid_file_id',
    forbidden: 'media.error.forbidden',
    not_found: 'media.error.not_found',
    org_archived: 'media.error.org_archived',
    class_read_only: 'class.error.readOnly',
  }
}

interface MediaCardProps {
  testId: string
  slot: MediaSlot
  /** Whose image: the preview's alt text. */
  name: string
  /** The entity's own image; null: none (or file storage is not configured). */
  url: string | null
  /** An own image is set although it has no URL (file storage not configured). */
  present?: boolean
  /** What shows while there is no own image (a class takes its course's). */
  inherited?: { url: string; name: string; link: ReactNode }
  /** Saves the processed file. Without it and `onRemove`: a read-only preview. */
  onUpload?: (file: File) => Promise<unknown>
  onRemove?: () => Promise<unknown>
  /** No new image can be set (read-only class, archived org); removing stays. */
  locked?: boolean
  /** Why it is locked or read-only. */
  note?: string
}

export function MediaCard({ testId, slot, name, url, present = url !== null, inherited, onUpload, onRemove, locked = false, note }: MediaCardProps) {
  const { t } = useI18n()
  const toast = useToast()
  const input = useRef<HTMLInputElement>(null)
  const upload = useMutation({
    mutationFn: async (file: File) => onUpload?.(await processMedia(file, slot)),
    onSuccess: () => toast.push({ kind: 'success', message: t(`media.saved.${slot}`) }),
  })
  const remove = useMutation({
    mutationFn: async () => onRemove?.(),
    onSuccess: () => toast.push({ kind: 'success', message: t(`media.removed.${slot}`) }),
  })

  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    // Cleared so that picking the same file again fires a change.
    e.target.value = ''
    if (!file) return
    remove.reset()
    upload.mutate(file)
  }
  const failure: unknown = upload.error ?? remove.error
  const keys = errorKeys(slot)
  const error = !failure ? null : failure instanceof MediaError ? keys[failure.code] : errorMessageKey(failure, keys)

  const inheriting = !present && inherited
  const shown = url ? { url, name } : inheriting ? inherited : null

  return (
    <section data-testid={testId} className="flex min-w-0 flex-col gap-3 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 data-testid={`${testId}-title`} className="text-sm font-semibold tracking-tight text-fg-muted">
        {t(`media.slot.${slot}`)}
      </h2>
      {/* The box has its ratio before the image loads; a logo sits on a white tile in both themes. */}
      <div
        data-testid={`${testId}-preview`}
        className={cn(
          'grid shrink-0 place-items-center overflow-hidden rounded-xl border',
          slot === 'logo' ? 'size-24' : 'aspect-[3/1] w-full max-w-120',
          shown ? 'border-border' : 'border-dashed border-border-strong',
          shown && slot === 'logo' && 'bg-qr-light',
        )}
      >
        {shown ? (
          <img
            key={shown.url}
            data-testid={`${testId}-image`}
            src={shown.url}
            alt={t(`media.alt.${slot}`, { name: shown.name })}
            width={slot === 'logo' ? 96 : 480}
            height={slot === 'logo' ? 96 : 160}
            decoding="async"
            className={cn('size-full motion-safe:animate-pop-in', slot === 'logo' ? 'object-contain' : 'object-cover')}
          />
        ) : (
          <span data-testid={`${testId}-placeholder`} className="px-2 text-center text-xs text-fg-muted">
            {t(`media.empty.${slot}`)}
          </span>
        )}
      </div>
      {inheriting && (
        <p data-testid={`${testId}-inherited`} className="flex flex-wrap items-center gap-x-2 text-sm text-fg-muted">
          <span data-testid={`${testId}-inherited-text`}>{t(`media.inherited.${slot}`)}</span>
          {inherited.link}
        </p>
      )}
      {(onUpload || onRemove) && (
        <div data-testid={`${testId}-actions`} className="flex flex-wrap gap-2">
          {onUpload && (
            <>
              <input
                ref={input}
                data-testid={`${testId}-input`}
                type="file"
                accept={MEDIA_ACCEPT}
                className="sr-only"
                tabIndex={-1}
                aria-hidden="true"
                disabled={locked}
                onChange={pick}
              />
              <Button testId={`${testId}-choose`} variant="secondary" loading={upload.isPending} disabled={locked || remove.isPending} onClick={() => input.current?.click()}>
                {t(present ? 'media.replace' : 'media.choose')}
              </Button>
            </>
          )}
          {onRemove && present && (
            <Button
              testId={`${testId}-remove`}
              variant="ghost"
              loading={remove.isPending}
              disabled={upload.isPending}
              onClick={() => {
                upload.reset()
                remove.mutate()
              }}
            >
              {t('media.remove')}
            </Button>
          )}
        </div>
      )}
      {onUpload && !locked && (
        <p data-testid={`${testId}-hint`} className="text-xs text-fg-muted">
          {t(`media.hint.${slot}`)}
        </p>
      )}
      {note && (
        <p data-testid={`${testId}-note`} className="text-xs text-fg-muted">
          {note}
        </p>
      )}
      {error && (
        <p data-testid={`${testId}-error`} role="alert" className="animate-shake text-sm text-danger-fg motion-reduce:animate-none">
          {t(error)}
        </p>
      )}
    </section>
  )
}
