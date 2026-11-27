# App header and icon rail (M1-T01a, replaced by UX1-T01)

Owner requirement, Round 80: a small header with the org switcher, theme, language and the current user as an icon with initials. UX1-T01 (UX decisions 3 and 5) replaced the collapsible sidebar and the drawer by Main's header and its 64 px icon rail, and by Mobile's bottom nav on phones.

Code: `web/src/layouts/AppShell.tsx`, `web/src/app/SignedInShell.tsx`, `web/src/app/HeaderControls.tsx`, `web/src/app/NotificationBell.tsx`, `web/src/app/initials.ts`, `web/src/workspace/ProfessorShell.tsx`, `web/src/ui/Menu.tsx`, `MobileBottomNav.tsx`.

## Header (`${shell}-topbar`)
- White bar, bottom border, no blur. From 768 px (`md`): 61 px high (`12px 24px` around 36 px controls), sticky below the impersonation banner (`--banner-h` on `<html>`), gap 20 px. Phones: 53 px high, `12px` side padding, not sticky (the pages' own sticky headers take the top).
- **Brand** (`-topbar-brand`, a link to the first nav entry; `/` without entries): a 32 px r9 `inverse` tile with "K" (`-topbar-brand-logo`) and the "Kourassa" wordmark (`-topbar-brand-name`; on phones it is only the link's accessible name).
- **Start** (`-topbar-start`): the org button (professors, `prof-shell-topbar-org`): h36 r10, bordered, a building icon, the current org's name (cut with an ellipsis, 9 rem on phones) and a chevron. With 2+ orgs it is a `Menu` (`-topbar-org-option-${id}`, the current one checked; accessible name "Établissement : name"); choosing one opens its workspace. With one org, or during a read-only impersonation (the server refuses a switch), it is a plain label (`-topbar-org-label`).
- **Search** (`-topbar-search`): a slot (`search` prop, flex 1, 420 px at most). Nothing is drawn until UX1-T02 fills it.
- **Actions** at the end (`-topbar-actions`, gap 4 px):
  - **Language** (`-topbar-language`): a text button named in the other language ("العربية" / "Français"), switching at once (lang, dir, font).
  - **Theme** (`-topbar-theme`): a 36 px icon button of the current choice opening light / dark / system (`menuitemradio`).
  - **Notifications** (`-topbar-bell`, M7-T01b; students and professors, not the admin): a 36 px icon button. Unread: an 8 px `danger` dot with a 2 px surface ring (`-topbar-bell-badge`, decorative); the count is in the button's name ("Notifications, 3 non lues"). Panel: see [`notifications.md`](notifications.md).
  - **Account** (`-topbar-user`): the 34 px `Avatar` in the accent (`self`) tone with the initials (`-topbar-user-initials`), opening a menu with the name and address, "Mon compte" (`/account`), "Envoyer un avis" (professors) and "Se déconnecter".
- Initials take whole graphemes (`Intl.Segmenter`, NFC), skip the Arabic article (الجدلي → ج).

- **Org logo (MD-T01s data, MD-T03 display):** the professor's org button and switcher read each org's logo from `GET /app/me/orgs` (`logo_url`); the student header reads `GET /app/me` (`active_org_logo_url`, and the home `active_org_banner_url`); see [`files.md`](files.md) "Logos and banners".
  Professors: a 20 px logo replaces the building icon of the org button (the icon stays without one) and shows before each org in the switcher. Students: a 32 px logo tile after the brand (`-topbar-org-logo`), without the org's name, which no student answer carries.

## Rail (from 768 px) and bottom nav (phones)
- `${shell}-rail` (`<nav aria-label>`): a 64 px column on the inline start, `20px 0` padding, gap 6, sticky under the header (and the banner), `z-10` (above the page, under the header). Items (`-rail-item-${id}`, + `-icon`, `-label`, `-badge`): 44 px r12 tiles with a 20 px icon; inactive `fg-muted` with a hover tint; the active one is a white tile with a 1 px border and an accent icon (`aria-current="page"`).
- The label is a tooltip beside the tile on hover and keyboard focus, and stays the link's accessible name. A count (`NavItem.badge`: the chat's unread) is a pill on the tile's top-end corner; the link's name says it in words ("Classes 3 messages non lus").
- Below 768 px the rail is hidden and `MobileBottomNav` (`${shell}-tabbar`, `-tabbar-item-${id}`) shows the same entries (a badge becomes the accent count pill; the name is "Classes, 3 messages non lus"). It is sticky at the bottom, publishes `--bottom-bar-height` while it shows (toasts and sticky action bars sit above it), and is a flow-column grid, so RTL mirrors it.
- Entries: professors Classes, Calendrier, Cours, Grilles (owner decision D3); students Classes, Grades, Calendar, Me; the admin its console pages. A shell without entries (the org picker) has neither.
- The sidebar, its toggle, auto-collapse, the phone drawer and `localStorage` `kourassa.sidebar` no longer exist.

## Menu (ui kit)
`Menu` (button + popover; the optional header — a name, an address — sits outside the `role="menu"` list) and `MenuItem`: opens on click or ArrowDown; opened from the keyboard (Enter, Space, ArrowDown) it focuses the first item, opened with a pointer the focus stays on the button and ArrowDown/ArrowUp enter the list (M8-T07); ArrowUp/Down, Home, End move; Escape closes and returns focus to the button; Tab, an outside click or an outside focus closes. Items close the menu, then act. `menuItemClass` styles router links used as items.

## Tests
- `layouts.test.tsx`: the rail (entries, active state, tooltip, badge name, routing), the header slots, the search slot, the phone bottom nav (badge, `--bottom-bar-height`), no entries, the skip link, no sidebar left.
- `app/HeaderControls.test.tsx`: initials, language switch, theme menu, account menu, and Main's header (logo, org label, language text, theme, bell dot, accent avatar).
- `app/NotificationBell.test.tsx`: the dot and the count in the name. `pages/InvitePage.test.tsx`, `Impersonation.test.tsx`: the org menu with 2 orgs, the label with 1 org and during an impersonation.
- `e2e/tests/header.spec.ts` (admin; 1280×800 and 360×740): the 64 px rail, tooltip on hover and focus, links, the logo, theme and language, the account menu; on a phone the bottom nav, no sideways scroll.

## Page width
Main sits beside the rail, padded `20px 28px 40px` (16 px sides on phones), its content in the 1400 px column (UX decision 5, superseding Round 81's full width).
