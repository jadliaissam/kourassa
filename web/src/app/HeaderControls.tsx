import { Link } from '@tanstack/react-router'
import type { Account } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import type { Locale } from '../i18n/messages'
import { personName } from '../i18n/person-name'
import { useThemePref, type ThemePref } from '../theme'
import { Avatar } from '../ui/Avatar'
import { PRESS, TOUCH_TARGET } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { Icon, type IconName } from '../ui/Icon'
import { iconButtonClasses } from '../ui/icon-button-styles'
import { Menu, MenuItem } from '../ui/Menu'
import { menuItemClass } from '../ui/menu-styles'
import { PersonName } from '../ui/PersonName'

/** One text button that switches to the other language, named in that language (Français ↔ العربية). */
export function LanguageSwitch({ testId }: { testId: string }) {
  const { t, locale, setLocale } = useI18n()
  const other: Locale = locale === 'fr' ? 'ar' : 'fr'
  const name = t(`language.${other}`)
  return (
    <button
      type="button"
      data-testid={testId}
      aria-label={t('header.switchLanguage', { language: name })}
      title={t('header.switchLanguage', { language: name })}
      onClick={() => setLocale(other)}
      className={cn(
        'inline-flex h-9 items-center rounded-md px-2 text-body text-fg md:px-2.5',
        TOUCH_TARGET,
        PRESS,
        'hover:bg-surface-muted focus-visible:shadow-glow focus-visible:outline-hidden',
      )}
    >
      <span data-testid={`${testId}-name`} lang={other}>
        {name}
      </span>
    </button>
  )
}

const THEMES: { pref: ThemePref; icon: IconName }[] = [
  { pref: 'light', icon: 'sun' },
  { pref: 'dark', icon: 'moon' },
  { pref: 'system', icon: 'monitor' },
]

/** The theme as an icon (the current choice) opening light / dark / system. */
export function ThemeMenu({ testId }: { testId: string }) {
  const { t } = useI18n()
  const [pref, setPref] = useThemePref()
  const current = THEMES.find((o) => o.pref === pref) ?? THEMES[2]!
  return (
    <Menu
      testId={testId}
      label={t('theme.group')}
      triggerClassName={iconButtonClasses({ size: 'md' })}
      trigger={<Icon testId={`${testId}-icon`} name={current.icon} size={18} />}
    >
      {(close) =>
        THEMES.map((o) => (
          <MenuItem key={o.pref} testId={`${testId}-${o.pref}`} checked={pref === o.pref} close={close} onSelect={() => setPref(o.pref)}>
            <Icon testId={`${testId}-${o.pref}-icon`} name={o.icon} className="size-4" />
            {t(`theme.${o.pref}`)}
          </MenuItem>
        ))
      }
    </Menu>
  )
}

/** The signed-in account as the accent avatar with its initials, opening: name and address, account, sign out. `onFeedback` adds "Send feedback" (professors, M1-T24). */
export function UserMenu({ testId, account, onSignOut, onFeedback }: { testId: string; account: Account; onSignOut: () => void; onFeedback?: () => void }) {
  const { t, locale } = useI18n()
  const shown = personName(locale, account.display_name, account.display_name_ar)
  return (
    <Menu
      testId={testId}
      label={t('header.userMenu', { name: shown })}
      triggerClassName={cn('ms-1.5 rounded-full', TOUCH_TARGET)}
      trigger={<Avatar testId={`${testId}-initials`} name={shown.trim() || account.email} size={34} self />}
      header={
        <>
          <p data-testid={`${testId}-name`} className="truncate font-medium">
            <PersonName testId={`${testId}-name-text`} name={account.display_name} nameAr={account.display_name_ar} />
          </p>
          <p data-testid={`${testId}-email`} className="truncate text-xs text-fg-muted">
            <bdi data-testid={`${testId}-email-text`}>{account.email}</bdi>
          </p>
        </>
      }
    >
      {(close) => (
        <>
          <Link
            data-testid={`${testId}-account`}
            to="/account"
            role="menuitem"
            tabIndex={-1}
            onClick={close}
            // A menu item answers Space like Enter.
            onKeyDown={(e) => {
              if (e.key === ' ') {
                e.preventDefault()
                e.currentTarget.click()
              }
            }}
            className={menuItemClass}
          >
            <Icon testId={`${testId}-account-icon`} name="me" className="size-4" />
            {t('header.account')}
          </Link>
          {onFeedback && (
            <MenuItem testId={`${testId}-feedback`} close={close} onSelect={onFeedback}>
              <Icon testId={`${testId}-feedback-icon`} name="message" className="size-4" />
              {t('feedback.menu')}
            </MenuItem>
          )}
          <MenuItem testId={`${testId}-logout`} close={close} onSelect={onSignOut}>
            <Icon testId={`${testId}-logout-icon`} name="logout" className="size-4 rtl:-scale-x-100" />
            {t('session.logout')}
          </MenuItem>
        </>
      )}
    </Menu>
  )
}
