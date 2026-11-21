// The files shared in a conversation (UX3-T05), for the details panel:
// newest first, "Voir plus" reads the next page (keyset). The bytes are the
// existing GET /app/files/{id}. Kept right by the chat events (chat-api.ts
// invalidates ['chat', 'files', channel] on a message or a delete).
import { useInfiniteQuery } from '@tanstack/react-query'
import { fileUrl } from '../api/files'
import { formatBytes } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { chatSharedFilesInfiniteQuery } from './chat-search-api'

export function SharedFiles({ testId, channelId }: { testId: string; channelId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const files = useInfiniteQuery(chatSharedFilesInfiniteQuery(channelId))
  const rows = files.data?.pages.flatMap((p) => p.files) ?? []
  return (
    <section data-testid={testId} aria-labelledby={`${testId}-title`}>
      <h2 id={`${testId}-title`} data-testid={`${testId}-title`} className="mt-4.5 mb-2 text-body-sm font-semibold">
        {t('discussion.files.title')}
      </h2>
      {files.isPending ? (
        <SkeletonText testId={`${testId}-loading`} lines={2} />
      ) : files.isError ? (
        <p data-testid={`${testId}-error`} role="alert" className="text-caption text-danger-fg">
          {t('discussion.files.error')}
        </p>
      ) : rows.length === 0 ? (
        <p data-testid={`${testId}-empty`} className="text-caption text-fg-muted">
          {t('discussion.files.empty')}
        </p>
      ) : (
        <>
          <ul data-testid={`${testId}-list`} className="flex flex-col">
            {rows.map((f) => (
              <li key={f.message_id} data-testid={`${testId}-item-${f.message_id}`}>
                <a
                  data-testid={`${testId}-item-${f.message_id}-link`}
                  href={fileUrl(f.file.id)}
                  target="_blank"
                  rel="noopener noreferrer"
                  aria-label={t('chat.download', { name: f.file.name })}
                  className="flex items-center gap-2.5 py-2 text-body-sm text-fg no-underline hover:text-accent focus-visible:shadow-glow focus-visible:outline-hidden"
                >
                  <span data-testid={`${testId}-item-${f.message_id}-icon-wrap`} className="grid size-8 shrink-0 place-items-center rounded-lg bg-surface-muted text-fg-muted">
                    <Icon testId={`${testId}-item-${f.message_id}-icon`} name="file" size={16} />
                  </span>
                  <span data-testid={`${testId}-item-${f.message_id}-text`} className="min-w-0 flex-1">
                    <bdi data-testid={`${testId}-item-${f.message_id}-name`} className="block truncate">
                      {f.file.name}
                    </bdi>
                    <span data-testid={`${testId}-item-${f.message_id}-meta`} className="text-micro text-fg-muted">
                      {formatBytes(fmt, f.file.size)} · {fmt.relativeCompact(f.created_at)}
                    </span>
                  </span>
                </a>
              </li>
            ))}
          </ul>
          {files.hasNextPage && (
            <Button testId={`${testId}-more`} variant="ghost" size="sm" loading={files.isFetchingNextPage} onClick={() => void files.fetchNextPage()}>
              {t('discussion.files.more')}
            </Button>
          )}
        </>
      )}
    </section>
  )
}
