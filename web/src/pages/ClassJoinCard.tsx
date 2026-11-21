import { useMutation, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useState } from 'react'
import { ConfirmModal } from '../admin/period-ui'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { CodeChars } from '../ui/CodeChars'
import { JoinPanel } from '../ui/JoinPanel'
import { Modal } from '../ui/Modal'
import { Skeleton } from '../ui/Skeleton'
import { useIsPhone } from '../ui/useIsPhone'
import { useToast } from '../ui/toast-context'
import { classError, joinUrl, regenerateJoinCode, type SchoolClass } from '../workspace/classes-api'
import { overviewKey, type OverviewJoin } from '../workspace/overview-api'

// The QR renderer is a lazy chunk (ROADMAP 2.7).
const QrCode = lazy(() => import('../ui/QrCode'))

/**
 * The Overview's join card (UX2-T03; it was the Overview's JoinCodeCard). The
 * code and the two switches come from the class (always current: a settings
 * save or a new code updates it at once); the creation date and the use count
 * from the overview read, which a new code reads again. The switches
 * themselves are settings: they stay in the Réglages tab.
 */
export function ClassJoinCard({ cls, join, joinPending, readOnly }: { cls: SchoolClass; join: OverviewJoin | undefined; joinPending: boolean; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const toast = useToast()
  const [confirming, setConfirming] = useState(false)
  const [enlarged, setEnlarged] = useState(false)
  const regenerate = useMutation({
    mutationFn: () => regenerateJoinCode(queryClient, cls.id),
    onSuccess: () => {
      setConfirming(false)
      // The new code's creation date and its zero uses.
      void queryClient.invalidateQueries({ queryKey: overviewKey(cls.id) })
      toast.push({ kind: 'success', message: t('class.joinCodeRegenerated') })
    },
    onError: (err) => {
      setConfirming(false)
      toast.push({ kind: 'error', message: t(classError(err)!.key) })
    },
  })
  const link = joinUrl(cls.join_code)
  const copy = async (text: string, done: MessageKey) => {
    try {
      await navigator.clipboard.writeText(text)
      toast.push({ kind: 'success', message: t(done) })
    } catch {
      toast.push({ kind: 'error', message: t('class.joinCodeCopyFailed') })
    }
  }
  // Partager (Mobile): the phone's share sheet, only where the browser has one.
  const phone = useIsPhone()
  const canShare = phone && typeof navigator.share === 'function'
  const share = async () => {
    try {
      await navigator.share({ title: cls.title, text: t('overview.join.shareText', { title: cls.title, code: cls.join_code }), url: link })
    } catch (err) {
      // Closing the share sheet is not a failure.
      if (!(err instanceof DOMException && err.name === 'AbortError')) toast.push({ kind: 'error', message: t('class.joinShareFailed') })
    }
  }
  const state = cls.join_enabled ? (cls.join_auto_approve ? 'overview.join.openAuto' : 'overview.join.open') : 'overview.join.closed'
  return (
    <>
      <JoinPanel
        testId="overview-join"
        title={t('overview.join.title')}
        state={t(state)}
        stateTone={cls.join_enabled ? 'open' : 'closed'}
        qr={
          <button
            type="button"
            data-testid="class-join-qr-open"
            aria-label={t('class.joinQrEnlarge')}
            onClick={() => setEnlarged(true)}
            className="block w-full rounded-md focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-projection-ring"
          >
            <Suspense fallback={<Skeleton testId="class-join-qr-loading" className="aspect-square w-full" />}>
              <QrCode testId="class-join-qr" value={link} label={t('class.joinQrLabel')} className="block aspect-square w-full" />
            </Suspense>
          </button>
        }
        caption={t('overview.join.caption')}
        overline={t('overview.join.or')}
        code={<CodeChars testId="class-join-code" code={cls.join_code} label={t('class.joinCode')} group={4} />}
        link={{ text: link.replace(/^https?:\/\//, ''), copyLabel: t('class.joinLinkCopy'), onCopy: () => void copy(link, 'class.joinLinkCopied') }}
        actions={
          <>
            <Button testId="class-join-copy" variant="projection" size="hero" icon="copy" className="gap-2 px-2" onClick={() => void copy(cls.join_code, 'class.joinCodeCopied')}>
              {t('class.joinCodeCopy')}
            </Button>
            {canShare && (
              <Button testId="class-join-share" variant="projection-outline" size="hero" icon="share" className="gap-2 px-2" onClick={() => void share()}>
                {t('overview.join.share')}
              </Button>
            )}
            <Button testId="class-join-project" variant="projection-outline" size="hero" icon="expand" className="gap-2 px-2" onClick={() => setEnlarged(true)}>
              {t(phone ? 'overview.join.fullscreen' : 'overview.join.project')}
            </Button>
          </>
        }
        footer={
          join ? (
            <span data-testid="class-join-created">{t('overview.join.footer', { date: fmt.date(join.created_at, 'medium'), count: join.uses })}</span>
          ) : joinPending ? (
            <Skeleton testId="class-join-created-loading" className="h-4 w-40 bg-projection-fg/10" />
          ) : null
        }
        footerAction={
          <Button
            testId="class-join-regenerate"
            variant="projection-ghost"
            size="sm"
            icon="refresh"
            className="min-h-8 rounded-sm px-2 text-caption"
            disabled={readOnly}
            onClick={() => setConfirming(true)}
          >
            {t('class.joinCodeRegenerate')}
          </Button>
        }
      />
      <ConfirmModal
        testId="class-join-confirm"
        open={confirming}
        title={t('class.joinCodeRegenerate')}
        body={t('class.joinCodeRegenerateBody')}
        confirmLabel={t('class.joinCodeRegenerate')}
        pending={regenerate.isPending}
        onConfirm={() => regenerate.mutate()}
        onClose={() => setConfirming(false)}
      />
      <Modal testId="class-join-qr-modal" open={enlarged} onClose={() => setEnlarged(false)} title={t('class.joinQrTitle')} closeLabel={t('common.close')}>
        <div data-testid="class-join-qr-modal-body" className="flex flex-col items-center gap-4 p-5">
          <div data-testid="class-join-qr-modal-frame" className="w-full max-w-sm rounded-xl bg-qr-light p-3">
            <Suspense fallback={<Skeleton testId="class-join-qr-modal-loading" className="aspect-square w-full" />}>
              <QrCode testId="class-join-qr-large" value={link} label={t('class.joinQrLabel')} className="aspect-square w-full" />
            </Suspense>
          </div>
          <p data-testid="class-join-qr-modal-code" dir="ltr" className="font-mono text-3xl font-semibold tracking-[0.3em] text-accent">
            {cls.join_code}
          </p>
          <p data-testid="class-join-link" dir="ltr" className="break-all text-center text-sm text-fg-muted">
            {link}
          </p>
        </div>
      </Modal>
    </>
  )
}
