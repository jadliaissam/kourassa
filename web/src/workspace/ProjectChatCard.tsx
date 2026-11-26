// Project discussion card (M12-T06b), shared by professor and student project pages.
// Reuses chat types, read-mark/typing hooks, link splitting, and file download routes.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type FormEvent, type KeyboardEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { fileUrl } from '../api/files'
import { CHAT_BODY_MAX, chatErrorText, sendTyping, splitLinks, type ChatMessage } from '../app/chat-api'
import { useDocumentVisible, useOnScreen, useReadMark } from '../app/chat-hooks'
import { TypingLine, UnreadBadge } from '../app/ChatLive'
import { formatBytes } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { useSocket } from '../realtime/socket-context'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { Icon } from '../ui/Icon'
import { InfoBanner } from '../ui/InfoBanner'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import {
  deleteProjectChatMessage,
  loadOlderProjectChat,
  myProjectChatQuery,
  projectChatError,
  projectChatQuery,
  sendMyProjectChatMessage,
  sendProjectChatMessage,
  uploadProjectChatAttachment,
} from './projects-api'

interface ProjectChatCardProps {
  projectId: string
  role: 'professor' | 'student'
  testIdPrefix: string
  /** False while the card is mounted but hidden (another tab): it then marks nothing read. */
  active?: boolean
}

function readOnlyKey(reason: string): MessageKey {
  switch (reason) {
    case 'project_archived':
      return 'projects.chat.readOnly.projectArchived'
    case 'org_archived':
      return 'projects.chat.readOnly.orgArchived'
    case 'supervisor_inactive':
      return 'projects.chat.readOnly.supervisorInactive'
    case '':
      return 'projects.chat.readOnly.impersonation'
    default:
      return 'projects.chat.readOnly.disabled'
  }
}

function deletedTextKey(by: NonNullable<ChatMessage['deleted']>['by']): MessageKey {
  switch (by) {
    case 'author':
      return 'chat.deletedByAuthor'
    case 'professor':
      return 'chat.deletedByProfessor'
    case 'account':
      return 'chat.deletedAccount'
    default:
      return 'chat.deletedUnknown'
  }
}

export function ProjectChatCard({ projectId, role, testIdPrefix, active = true }: ProjectChatCardProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const socket = useSocket()
  const toast = useToast()
  const cardRef = useRef<HTMLDivElement>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)

  const profChat = useQuery({ ...projectChatQuery(projectId), enabled: role === 'professor' })
  const stuChat = useQuery({ ...myProjectChatQuery(projectId), enabled: role === 'student' })
  const chat = role === 'professor' ? profChat : stuChat
  const channel = chat.data?.channel
  const channelId = channel?.id ?? ''
  const messages = chat.data?.messages ?? []
  const newest = messages.at(-1)

  const visible = useDocumentVisible()
  const onScreen = useOnScreen(cardRef)
  useReadMark(channelId, newest ? { id: newest.id, mine: newest.mine } : undefined, active && Boolean(channelId) && visible && onScreen)

  const [body, setBody] = useState('')
  const [clientId, setClientId] = useState<string | null>(null)
  const [stagedFile, setStagedFile] = useState<{ file: File; id: string } | null>(null)
  const [uploadPct, setUploadPct] = useState<number | null>(null)
  const [uploadErr, setUploadErr] = useState<string | null>(null)
  const [sendErr, setSendErr] = useState<string | null>(null)
  const [deleting, setDeleting] = useState<ChatMessage | null>(null)

  const older = useMutation({
    mutationFn: () => loadOlderProjectChat(qc, projectId, role),
  })

  const send = useMutation({
    mutationFn: async (vars: { cid: string; text: string; fileId?: string }) => {
      const payload = {
        client_id: vars.cid,
        body: vars.text,
        ...(vars.fileId ? { file_id: vars.fileId } : {}),
      }
      return role === 'professor' ? sendProjectChatMessage(qc, projectId, payload) : sendMyProjectChatMessage(qc, projectId, payload)
    },
    onSuccess: () => {
      setBody('')
      setClientId(null)
      setStagedFile(null)
      setSendErr(null)
    },
    onError: (err) => {
      const msg = chatErrorText(t, err)
      setSendErr(msg || t(projectChatError(err)))
    },
  })

  const remove = useMutation({
    mutationFn: (messageId: string) => deleteProjectChatMessage(qc, projectId, role, messageId),
    onSuccess: () => {
      setDeleting(null)
    },
    onError: (err) => {
      toast.push({ kind: 'error', message: t(projectChatError(err)) })
    },
  })

  const handleFileChange = async (file: File | undefined) => {
    if (!file || !channelId) return
    setUploadErr(null)
    setUploadPct(0)
    try {
      const uploaded = await uploadProjectChatAttachment(channelId, file, undefined, (pct) => {
        setUploadPct(Math.round(pct * 100))
      })
      setStagedFile({ file, id: uploaded.id })
    } catch (err) {
      setUploadErr(t(projectChatError(err)))
    } finally {
      setUploadPct(null)
      if (fileInputRef.current) fileInputRef.current.value = ''
    }
  }

  const submitMessage = (reuseClientId = false) => {
    if (!channel?.can_send || send.isPending || uploadPct !== null) return
    const trimmed = body.trim()
    if (!trimmed && !stagedFile) return
    const cid = reuseClientId && clientId ? clientId : crypto.randomUUID()
    if (!reuseClientId || !clientId) setClientId(cid)
    setSendErr(null)
    send.mutate({ cid, text: trimmed, fileId: stagedFile?.id })
  }

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    submitMessage(Boolean(sendErr && clientId))
  }

  const handleKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault()
      submitMessage(Boolean(sendErr && clientId))
    }
  }

  const canSubmit = Boolean(channel?.can_send) && (body.trim().length > 0 || stagedFile !== null) && uploadPct === null

  return (
    <div ref={cardRef} data-testid={`${testIdPrefix}-wrap`}>
      <Card testId={testIdPrefix} as="section">
      <CardHeader
        testId={`${testIdPrefix}-header`}
        title={t('projects.chat.title')}
        action={channel && channel.unread > 0 ? <UnreadBadge testId={`${testIdPrefix}-unread`} count={channel.unread} /> : undefined}
        className="mb-4"
      />

      {chat.isPending ? (
        <SkeletonText testId={`${testIdPrefix}-loading`} lines={3} />
      ) : chat.isError || !channel ? (
        <FormError testId={`${testIdPrefix}-error`} message={t(projectChatError(chat.error))} />
      ) : (
        <div data-testid={`${testIdPrefix}-body`} className="flex flex-col gap-3">
          {chat.data.more && (
            <div data-testid={`${testIdPrefix}-older-wrap`} className="flex justify-center">
              <Button
                testId={`${testIdPrefix}-older`}
                variant="ghost"
                size="sm"
                loading={older.isPending}
                onClick={() => older.mutate()}
              >
                {t('chat.older')}
              </Button>
            </div>
          )}

          {messages.length === 0 ? (
            <p data-testid={`${testIdPrefix}-empty`} className="text-body-sm text-fg-muted">
              {t('chat.empty')}
            </p>
          ) : (
            <ul data-testid={`${testIdPrefix}-list`} className="flex max-h-96 flex-col gap-2.5 overflow-y-auto pe-1">
              {messages.map((m) => {
                const canDelete = Boolean(!m.deleted && channel.can_send && (m.mine || role === 'professor'))
                return (
                  <li
                    key={m.id}
                    data-testid={`${testIdPrefix}-msg-${m.id}`}
                    className="rounded-lg border border-divider bg-surface-muted/40 p-3"
                  >
                    <div data-testid={`${testIdPrefix}-msg-head-${m.id}`} className="mb-1 flex items-center justify-between gap-2">
                      <div data-testid={`${testIdPrefix}-msg-meta-${m.id}`} className="flex min-w-0 items-baseline gap-2">
                        <bdi data-testid={`${testIdPrefix}-msg-sender-${m.id}`} className="truncate text-body-sm font-medium text-fg">
                          {m.sender?.name ?? t('chat.accountDeleted')}
                        </bdi>
                        <span data-testid={`${testIdPrefix}-msg-time-${m.id}`} className="shrink-0 text-caption tabular-nums text-fg-muted">
                          {fmt.dateTime(m.created_at, 'short')}
                        </span>
                      </div>
                      {canDelete && (
                        <Button
                          testId={`${testIdPrefix}-msg-delete-${m.id}`}
                          variant="ghost"
                          size="sm"
                          aria-label={m.mine ? t('chat.deleteLabel') : t('chat.deleteOther')}
                          onClick={() => setDeleting(m)}
                        >
                          <Icon testId={`${testIdPrefix}-msg-delete-icon-${m.id}`} name="trash" size={14} />
                        </Button>
                      )}
                    </div>

                    {m.deleted ? (
                      <p data-testid={`${testIdPrefix}-msg-deleted-${m.id}`} className="text-body-sm italic text-fg-muted">
                        {t(deletedTextKey(m.deleted.by))}
                      </p>
                    ) : (
                      <div data-testid={`${testIdPrefix}-msg-content-${m.id}`} className="flex flex-col gap-1.5">
                        {m.body && (
                          <p data-testid={`${testIdPrefix}-msg-body-${m.id}`} dir="auto" className="whitespace-pre-wrap break-words text-body-sm text-fg">
                            {splitLinks(m.body).map((part, idx) =>
                              part.href ? (
                                <a
                                  key={idx}
                                  data-testid={`${testIdPrefix}-msg-link-${m.id}-${idx}`}
                                  href={part.href}
                                  target="_blank"
                                  rel="noopener noreferrer"
                                  className="text-accent underline"
                                >
                                  {part.text}
                                </a>
                              ) : (
                                part.text
                              ),
                            )}
                          </p>
                        )}
                        {m.file && (
                          <a
                            data-testid={`${testIdPrefix}-msg-file-${m.id}`}
                            href={fileUrl(m.file.id)}
                            target="_blank"
                            rel="noopener noreferrer"
                            aria-label={t('chat.download', { name: m.file.name })}
                            className="inline-flex w-fit items-center gap-1.5 rounded-md border border-divider bg-surface px-2.5 py-1 text-caption text-fg no-underline hover:text-accent"
                          >
                            <Icon testId={`${testIdPrefix}-msg-file-icon-${m.id}`} name="file" size={14} />
                            <bdi data-testid={`${testIdPrefix}-msg-file-name-${m.id}`}>{m.file.name}</bdi>
                            <span data-testid={`${testIdPrefix}-msg-file-size-${m.id}`} className="tabular-nums text-fg-muted">
                              ({formatBytes(fmt, m.file.size)})
                            </span>
                          </a>
                        )}
                      </div>
                    )}
                  </li>
                )
              })}
            </ul>
          )}

          <TypingLine testId={`${testIdPrefix}-typing`} channelId={channel.id} />

          {!channel.can_send ? (
            <InfoBanner testId={`${testIdPrefix}-readonly`} tone="warning" live="none">
              {t(readOnlyKey(channel.read_only))}
            </InfoBanner>
          ) : (
            <form data-testid={`${testIdPrefix}-form`} onSubmit={handleSubmit} className="flex flex-col gap-2 border-t border-divider pt-3">
              {stagedFile && (
                <div data-testid={`${testIdPrefix}-staged-file`} className="flex items-center justify-between gap-2 rounded-md border border-divider bg-surface-muted/50 px-2.5 py-1.5 text-caption">
                  <span data-testid={`${testIdPrefix}-staged-file-name`} dir="auto" className="truncate text-fg">
                    {stagedFile.file.name}
                  </span>
                  <Button
                    testId={`${testIdPrefix}-staged-file-remove`}
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => setStagedFile(null)}
                  >
                    {t('chat.attachRemove')}
                  </Button>
                </div>
              )}

              {uploadPct !== null && (
                <p data-testid={`${testIdPrefix}-upload-progress`} className="text-caption tabular-nums text-fg-muted">
                  {t('projects.reports.uploading', { pct: uploadPct })}
                </p>
              )}

              {uploadErr && <FormError testId={`${testIdPrefix}-upload-error`} message={uploadErr} />}

              {sendErr && (
                <div data-testid={`${testIdPrefix}-send-error-row`} className="flex items-center justify-between gap-2">
                  <FormError testId={`${testIdPrefix}-send-error`} message={sendErr} />
                  <Button
                    testId={`${testIdPrefix}-retry`}
                    type="button"
                    variant="secondary"
                    size="sm"
                    loading={send.isPending}
                    onClick={() => submitMessage(true)}
                  >
                    {t('chat.retry')}
                  </Button>
                </div>
              )}

              <Textarea
                testId={`${testIdPrefix}-input`}
                label={t('chat.composer')}
                placeholder={t('projects.chat.placeholder')}
                value={body}
                maxLength={CHAT_BODY_MAX}
                rows={2}
                onChange={(e) => {
                  setBody(e.target.value)
                  if (channelId) sendTyping(socket, channelId)
                }}
                onKeyDown={handleKeyDown}
              />

              <div data-testid={`${testIdPrefix}-composer-actions`} className="flex flex-wrap items-center justify-between gap-2">
                <div data-testid={`${testIdPrefix}-composer-left`} className="flex items-center gap-2">
                  <input
                    ref={fileInputRef}
                    data-testid={`${testIdPrefix}-file-input`}
                    type="file"
                    className="hidden"
                    onChange={(e) => void handleFileChange(e.target.files?.[0])}
                  />
                  <Button
                    testId={`${testIdPrefix}-attach`}
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={uploadPct !== null}
                    onClick={() => fileInputRef.current?.click()}
                  >
                    <Icon testId={`${testIdPrefix}-attach-icon`} name="paperclip" size={14} />
                    {t('chat.attach')}
                  </Button>
                  <span data-testid={`${testIdPrefix}-counter`} className="text-caption tabular-nums text-fg-muted">
                    {t('chat.counter', { count: [...body].length, max: CHAT_BODY_MAX })}
                  </span>
                </div>

                <Button
                  testId={`${testIdPrefix}-send`}
                  type="submit"
                  variant="primary"
                  size="sm"
                  disabled={!canSubmit}
                  loading={send.isPending}
                >
                  {send.isPending ? t('chat.sending') : t('chat.send')}
                </Button>
              </div>
            </form>
          )}
        </div>
      )}

      <ConfirmModal
        testId={`${testIdPrefix}-delete-modal`}
        open={deleting !== null}
        title={deleting && !deleting.mine ? t('chat.deleteOtherTitle') : t('chat.deleteTitle')}
        body={
          deleting
            ? deleting.mine
              ? t('chat.deleteBody')
              : t('chat.deleteOtherBody', { name: deleting.sender?.name ?? t('chat.accountDeleted') })
            : ''
        }
        confirmLabel={t('chat.deleteOther')}
        pending={remove.isPending}
        onClose={() => setDeleting(null)}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting.id)
        }}
      />
    </Card>
    </div>
  )
}
