// The Discussion screen's right column (UX3-T05): the conversation's card
// (class: online people; DM: the student), the reports summary with
// "Examiner", the pinned messages, the shared files and the two switches.
import { useI18n } from '../i18n/i18n-context'
import { AvatarStack } from '../ui/Avatar'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { Switch } from '../ui/Switch'
import { FormError } from '../admin/period-ui'
import { OnlineStudents } from '../app/ChatLive'
import { PinnedList } from '../app/ChatPinned'
import { SharedFiles } from '../app/ChatFiles'
import { ChatAvatar } from './ChatConversation'

export interface SwitchState {
  checked: boolean
  disabled: boolean
  hint: string
  onChange: (on: boolean) => void
  error: string | null
}

interface Props {
  /** The selected conversation: the class channel or a student's DM. */
  channelId: string | null
  dm: { name: string; memberId: string; online: boolean } | null
  classTitle: string
  onlineIds: string[] | undefined
  names: Map<string, string>
  reports: { open: number } | null
  onExamine: () => void
  onJump: (messageId: string) => void
  classSwitch: SwitchState
  dmSwitch: SwitchState
  /** The phone's details sheet (UX3-T07): the same blocks without the column's border and height. */
  sheet?: boolean
  /** Sheet: "Rechercher dans la conversation" (the thread's search lives here on a phone). */
  onSearch?: () => void
}

export function DiscussionDetails(p: Props) {
  const { t } = useI18n()
  const stack = (p.onlineIds ?? []).flatMap((id) => (p.names.has(id) ? [{ key: id, name: p.names.get(id)! }] : []))
  const status =
    p.classSwitch.checked && p.dmSwitch.checked
      ? 'on'
      : p.classSwitch.checked
        ? 'classOnly'
        : p.dmSwitch.checked
          ? 'dmOnly'
          : 'off'
  return (
    <aside data-testid="class-discussion-details" aria-label={t('discussion.details')} className={cn('min-w-0', p.sheet ? 'pb-2' : 'flex-[1_1_260px] overflow-y-auto border-s border-border p-4.5 md:h-170 md:max-w-75')}>
      <div data-testid="class-discussion-card" className="flex flex-col items-center text-center">
        {p.dm ? (
          <ChatAvatar testId="class-discussion-card-avatar" name={p.dm.name} toneKey={p.dm.memberId} size={72} />
        ) : (
          <span data-testid="class-discussion-card-icon-wrap" className="grid size-16 place-items-center rounded-3xl bg-accent text-brand-fg">
            <Icon testId="class-discussion-card-icon" name="users" size={22} className="size-7.5" />
          </span>
        )}
        <div data-testid="class-discussion-card-name" dir="auto" className="mt-2.5 text-heading font-semibold">
          {p.dm ? p.dm.name : t('discussion.allClass')}
        </div>
        <div data-testid="class-discussion-card-sub" dir="auto" className="text-caption text-fg-muted">
          {p.dm ? t('discussion.dmWith') : p.classTitle}
        </div>
        {!p.dm && p.onlineIds && (
          <div data-testid="class-discussion-card-online" className="mt-2.5 flex flex-col items-center gap-2">
            {stack.length > 0 && (
              <AvatarStack
                testId="class-discussion-online-stack"
                label={t('discussion.onlineLabel')}
                people={stack}
                max={4}
                more={(n) => t('discussion.onlineMore', { count: n })}
              />
            )}
            <OnlineStudents testId="class-chat-online" ids={p.onlineIds} names={p.names} />
          </div>
        )}
      </div>

      {p.onSearch && (
        <button
          type="button"
          data-testid="class-discussion-details-search"
          onClick={p.onSearch}
          className="mt-4 flex min-h-11 w-full items-center gap-2.5 rounded-xl bg-surface-muted px-3 text-start text-body-sm font-semibold focus-visible:shadow-glow focus-visible:outline-hidden"
        >
          <Icon testId="class-discussion-details-search-icon" name="search" size={16} />
          {t('discussion.search.open')}
        </button>
      )}

      {p.reports && (
        <div data-testid="class-discussion-reports" className="mt-5 rounded-xl bg-warning-subtle p-3 text-warning-fg">
          <div data-testid="class-discussion-reports-head" className="flex items-center justify-between gap-2">
            <h2 data-testid="class-discussion-reports-title" className="font-semibold">
              {t('discussion.reports.title')}
            </h2>
            {p.reports.open > 0 && (
              <span data-testid="class-discussion-reports-count" className="inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-orange px-1.5 text-micro font-bold text-brand-fg tabular-nums">
                {p.reports.open}
              </span>
            )}
          </div>
          <p data-testid="class-discussion-reports-summary" className="mt-1 text-caption">
            {p.reports.open > 0 ? t('discussion.reports.summary', { count: p.reports.open }) : t('discussion.reports.none')}
          </p>
          <button type="button" data-testid="class-discussion-reports-examine" onClick={p.onExamine} className={cn('mt-2 text-body-sm font-semibold underline-offset-2 hover:underline focus-visible:shadow-glow focus-visible:outline-hidden', p.sheet && 'inline-flex min-h-11 items-center')}>
            {t('discussion.reports.examine')}
          </button>
        </div>
      )}

      {!p.dm && p.channelId && <PinnedList testId="class-discussion-pins" channelId={p.channelId} onJump={p.onJump} />}
      {p.channelId && <SharedFiles testId="class-discussion-files" channelId={p.channelId} />}

      <section data-testid="class-discussion-settings" aria-labelledby="class-discussion-settings-title" className="mt-4.5 flex flex-col gap-3 border-t border-divider pt-3.5">
        <h2 id="class-discussion-settings-title" data-testid="class-discussion-settings-title" className="text-body-sm font-semibold">
          {t('discussion.settings.title')}
        </h2>
        <Switch testId="class-chat-switch" label={t('chat.switch')} hint={p.classSwitch.hint} checked={p.classSwitch.checked} disabled={p.classSwitch.disabled} onChange={(e) => p.classSwitch.onChange(e.target.checked)} />
        {p.classSwitch.error && <FormError testId="class-chat-switch-error" message={p.classSwitch.error} />}
        <Switch testId="class-dm-switch" label={t('chat.dm.switch')} hint={p.dmSwitch.hint} checked={p.dmSwitch.checked} disabled={p.dmSwitch.disabled} onChange={(e) => p.dmSwitch.onChange(e.target.checked)} />
        {p.dmSwitch.error && <FormError testId="class-dm-switch-error" message={p.dmSwitch.error} />}
        <p data-testid="class-discussion-status" className="flex items-center gap-2 text-caption text-fg-muted">
          <span data-testid="class-discussion-status-dot" aria-hidden="true" className={status === 'off' ? 'size-1.75 rounded-full bg-fg-muted' : 'size-1.75 rounded-full bg-success'} />
          {t(`discussion.settings.${status}`)}
        </p>
      </section>
    </aside>
  )
}
