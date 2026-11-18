# App header and collapsible sidebar (M1-T01a)

Owner requirement, Round 80: "a small header in the top which contains org switcher, theme switcher and language switch, current user as icon with initials. The sidebar can collapse leaving only icons with a toggle button (same UI experience as claude.ai)".

Code: `web/src/layouts/AppShell.tsx` (sidebar variant), `web/src/app/SignedInShell.tsx`, `web/src/app/HeaderControls.tsx`, `web/src/app/initials.ts`, `web/src/workspace/ProfessorShell.tsx`, `web/src/ui/Menu.tsx` + `menu-styles.ts`.

## Header (`${shell}-topbar`, every size)
- Sticky, 3.5 rem, translucent surface with blur. On phones it starts with the menu button (drawer) and the brand; on laptops (≥ 1024 px) the brand lives in the sidebar.
- **Start** (`-topbar-start`, owner rule Round 81): the org switcher, opposite the user controls.
- Actions at its end (`-topbar-actions`):
  - (The **org switcher** is at the start, see above: professors with 2+ orgs; `prof-shell-topbar-org`): a compact select with a building icon, from 640 px. On phones the full switcher is in the drawer (`prof-shell-drawer-org`). Choosing an org opens its workspace (the route switches the session, as before).
  - **Notifications** (`-topbar-bell`, M7-T01b; students and professors, not the admin): the bell with its unread badge and panel, see [`notifications.md`](notifications.md).
  - **Language** (`-topbar-language`): one button named in the other language ("العربية" / "Français"), switching at once (lang, dir, font).
  - **Theme** (`-topbar-theme`): an icon of the current choice opening a menu of light / dark / system (`menuitemradio`, the current one checked).
  - **Account** (`-topbar-user`): a round avatar with up to two initials (first and last word of the display name; the address's first letter otherwise), opening a menu with the name and address, "Mon compte" (`/account`) and "Se déconnecter".
- The sidebar footer (account, logout, language, theme) is gone; the auth pages keep their `Preferences` switches.
- Under the impersonation banner: the banner publishes its height as `--banner-h` on `<html>`, and the header and the sidebar stick below it (`top-[var(--banner-h,0px)]`). A read-only impersonation gets no org switcher (the server refuses a switch).
- Initials take whole graphemes (`Intl.Segmenter`, NFC), skip the Arabic article (الجدلي → ج).

## Sidebar (laptops)
- A toggle at its top (`-sidebar-toggle`, `aria-expanded`, named "Réduire le menu" / "Développer le menu", panel icon mirrored in Arabic) switches between 16 rem and 4 rem (`data-sidebar="expanded|collapsed"` on the shell root). Width animates through Tailwind (`transition-[width,padding]`, 200 ms), none with reduced motion.
- The sidebar is `z-10` (above the page, under the header) so the tooltips are not painted over by positioned page content.
- Collapsed: icons only; each label becomes a tooltip beside its icon on hover and keyboard focus, and stays the link's accessible name. The brand and the footer hide.
- The choice is kept per browser in `localStorage` (`kourassa.sidebar` = `collapsed|expanded`; private mode keeps it until the reload).
- Phones keep the drawer (unchanged).

## Menu (ui kit)
`Menu` (button + popover; the optional header — a name, an address — sits outside the `role="menu"` list) and `MenuItem`: opens on click or ArrowDown; opened from the keyboard (Enter, Space, ArrowDown) it focuses the first item, opened with a pointer the focus stays on the button and ArrowDown/ArrowUp enter the list (M8-T07); ArrowUp/Down, Home, End move; Escape closes and returns focus to the button; Tab, an outside click or an outside focus closes. Items close the menu, then act. `menuItemClass` styles router links used as items.

## Tests
- `layouts.test.tsx`: the top bar shows on every size (only its menu button is phone-only); collapse/expand, accessible names, tooltips, footer hidden, persistence across a remount.
- `app/HeaderControls.test.tsx`: initials (Latin and Arabic names, fallback), language switch (dir/lang), theme menu (keyboard, checked state, `dark` class), account menu (name, account link, Escape returns focus, outside click closes).
- Updated: login, logout and account-link tests use the account menu; the org switcher tests use the header's.
- `e2e/tests/header.spec.ts` (deployed site, admin, 1280×800): collapse, tooltip on hover, kept after a reload, links still navigate, theme and language from the header, the account menu.

## Page width (Round 81)
The main area uses the full width beside the sidebar (padding 1 rem, 2 rem on laptops); no centred max-width column. The student shell's main area is full width too.
