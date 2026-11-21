# Kourassa UI redesign — design spec (from the mockups)

**Source of truth:** the Design canvas "Kourassa — Accueil de classe" (https://claude.ai/artifact/ACzJ3BvbpJFcnBMkNqzC6U), snapshot of 2026-11-20 in `docs/ui-redesign/mockups/` (70 artboards `*.dc.html` + `canvas.json`). Every value below was measured from those files (`grep` tallies over all 70 artboards); when this spec and an artboard disagree, **the artboard wins** and this file is corrected. Plan and tasks: `docs/plans/UX.md`. Screen-by-screen gaps: `docs/ui-redesign/screen-map.md`.

**Reading an artboard:** each `.dc.html` is plain HTML with inline styles; the only template value is `{{accent}}` = `#4F46E5`. `docs/ui-redesign/render.mjs` (UX0-T02) renders any artboard locally at its `$preview` size for side-by-side screenshots. Desktop artboards are 1440 wide (`expand: fill`, i.e. fluid pages), mobile ones 390 wide.

## 1. Foundations

### 1.1 Type
| Family | Use | Weights |
|---|---|---|
| **Inter** | everything by default (body, controls, tables) | 400, 500, 600, 700 |
| **Space Grotesk** | page titles (h1), sheet/dialog titles, KPI numbers, big figures, the brand wordmark, avatar initials in large avatars | 500, 600, 700 |
| **JetBrains Mono** | join/check-in codes, `⌘K` hint, code, file extensions, fixed-width figures | 500, 700 |
| Cairo (existing) | Arabic script, unchanged (mockups are French only) | as today |

Self-hosted woff2 subsets (no Google Fonts request: privacy and CSP), metric-matched fallbacks as today. Inter and Space Grotesk are variable files (`wght` only, Inter at its default optical size, as the artboards' Google Fonts request draws it); JetBrains Mono is two static cuts. Utilities: `font-sans` (Inter, the default), `font-display` (Space Grotesk), `font-mono` (JetBrains Mono). Root: `font-size 14px; line-height 1.45; color fg; background canvas` (set on `body`, so `1rem` stays the OS text size).

Type scale (tallies: 13px ×1689, 12px ×1153, 11px ×782, 14px ×770, 10px ×396, 15px ×172, 16px ×129, 20/22/28/30px headings):
| Token | Size / line | Weight | Family | Use |
|---|---|---|---|---|
| `display` | 32px / 1 | 600, −0.02em | SG | KPI value (desktop) |
| `title-1` | 28px / 1.45 | 600, −0.02em | SG | desktop page h1 |
| `title-1-m` | 22px / 1.45 | 600 | SG | KPI value mobile, account title |
| `title-root` | 24px / 1.45 | 600 | SG | phone root page h1, no back button (MClasses and 7 other phone h1s; UX0-T06) |
| `title-2` | 20px / 1.2 | 600 | SG | mobile page h1 (app header) |
| `title-dialog` | 20px / 1.45 | 600 | SG | desktop dialog title (all four dialog artboards: GradebookPublish, GradebookAddColumn, QuestionGenerate, StudentsImport) |
| `title-3` | 18px / 1.35 | 600 | SG | phone sheet title (the sheets draw 17px: MobileStudentActions, 18px: MobileSections, 19px: MobileReport, MobileSlot; no single value, so 18 is the token and a screen task follows its own artboard) |
| `heading-lg` | 16px / 1.45 | 600 | Inter | panel h2 (32 artboard h2s) |
| `heading` | 15px / 1.45 | 600 | Inter | card/section h2, list item title |
| `body` | 14px / 1.45 | 400–500 | Inter | default text, buttons, tabs |
| `body-sm` | 13px | 400–500 | Inter | secondary text, chips, table cells, links in cards |
| `caption` | 12px | 400–600 | Inter | meta lines, field labels (600), dates |
| `micro` | 11px | 500–600 | Inter | badges, chart labels, hints |
| `overline` | 10px, capitals in the copy | 700, +0.04em | Inter | group labels ("MESSAGES PRIVÉS", "TYPES") |
| `overline-date` | 11px, capitals in the copy | 600, +0.08em | Inter | date chips ("JEU 20 NOV") |

**Corrections from the artboards (UX0-T01):** the 28px and 22px titles declare no line height, so they inherit the root's 1.45 (27 of 27 desktop h1s; 23 of 27 22px figures); the type tokens follow the artboards. The 16px h2 (32 uses) had no token: `heading-lg`. The overline is two styles, not a range: 10px/700/0.04em (114 uses) and 11px/600/0.08em (31). The artboards write the capitals in the copy (no `text-transform`). The title tokens set size, line height, tracking and weight; pair them with `font-display`.

Numbers use `font-variant-numeric: tabular-nums` in tables, KPIs and timers. French formatting: decimal comma (`14,6`), thin space before `%` (`87 %`), `/20` suffix in `fg-muted` at 18px next to a 32px value.

### 1.2 Colors (light; see §1.6 for dark)
Exact hexes and their OKLCH conversions are in §4. Semantic names (the alias layer in `web/src/index.css`, kept as today's names where the role is the same; each exists as a Tailwind color utility, `bg-surface-subtle`, `text-todo-fg`…):

**As built (UX0-T01):** `accent` is accent-colored **text and icons** (and the fill in light); `brand` stays the **fill** of primary controls with `brand-fg` (white) on it, because in dark the accent text becomes lighter (`#A5B4FC`) while the fill must stay `#4F46E5` for white text. `brand-subtle` = `accent-subtle`; `ring` (focus) = `accent`. `fg` as the inverse fill is the alias pair `inverse` / `inverse-fg` (in dark: a light fill with dark text). The `accent-soft` values are two aliases: `accent-soft` (`#E3E1FB`, avatar fill, selected card borders) and `accent-soft-strong` (`#DCDAF9`, chart bars). `danger` is the solid `#DC2626` (fills and dots, white text 4.8:1), `danger-fg` the `#B42318` text (and `danger-hover`); `danger-subtle-alt` is `#FEF3F2` and `danger-border` `#FBD5D1`. `success-soft` is `#D8EFE3`, `warning-bright` `#F59E0B`, `teal-fg` `#0F766E`. The projection has `projection-bg`, `projection-surface`, `projection-fg` (white), `projection-fg-muted` (`#B9B6E6`) and `projection-ring` (`#A5B4FC`), the same in both themes. Also added for frequent artboard colors (UX0-T01 review): `warning-banner` / `warning-banner-fg` / `warning-banner-border` (`#FFFBEB` / `#6B3A04` / `#F3E3B3`, amber callouts; the border was `#FDE68A` until UX0-T05 measured the 12 drawn banner borders), `cyan-fg` / `cyan-subtle` (`#0E7490` / `#CFFAFE`, info tags), `draft` (`#9CA3AF`, the draft status dot: 2.5:1 on white, decorative because the status is also written) and `danger-faint` (`#FEF6F5`, absent cells). Added by the kit additions (UX0-T05): `segmented-track` (`#EDECE8`), `switch-off` and `radio-ring` (`#8E8B84`, §1.6), `switch-on` (the accent; indigo `#6366F1` in dark), `accent-muted` (`#A5B4FC`, stacked progress "in progress"), `count-alert` (`#C2410C` pill with white text, both themes), `danger-banner-fg` (`#7A271A`), `inverse-danger` / `inverse-danger-fg` (`#EF4444` at 18% / `#FECACA`, the selection bar's "Retirer"), `projection-code` (`#C7D2FE`). Avatar tones are `avatar-<tone>` / `avatar-<tone>-fg` (peach, green, indigo, pink, blue, sand); categories `category-cc`, `category-tp`, `category-exam`.

| Alias | Hex | Role |
|---|---|---|
| `canvas` | `#F6F6F3` | page background |
| `surface` | `#FFFFFF` | cards, header, sheets, inputs |
| `surface-muted` | `#F3F2EE` | search field fill, icon tiles, progress track (alt) |
| `surface-subtle` | `#FAFAF8` / `#FBFAF7` | table header rows, hovered rows, inset panels |
| `border` | `#E7E6E1` | card and control borders, header bottom |
| `divider` | `#F0EFEB` | row separators inside cards, progress tracks |
| `border-strong` | `#D6D4CE` | dashed "create" boxes, switch off, sheet grabber |
| `border-input-strong` | `#C9C7C0` | radio/checkbox outlines, disabled/placeholder glyphs |
| `fg` | `#15151A` | primary text; also the **inverse fill** (dark primary buttons, selected chips, selection bar) |
| `fg-secondary` | `#3F3E46` | long secondary text |
| `fg-muted` | `#5F5E66` | meta text, inactive tabs, icons |
| `accent` | `#4F46E5` | primary buttons, active tab underline, active nav, links in UI, toggles on, avatar of the user |
| `accent-hover` / `link` | `#4338CA` | link color; primary hover |
| `link-hover` | `#312E81` | link hover |
| `accent-fg-strong` | `#3730A3` | text on `accent-subtle` |
| `accent-subtle` | `#EEEDFF` | selected rows, info pills, "Prolongé" badge |
| `accent-soft` | `#E3E1FB`, `#DCDAF9`, `#E0DDFB`, `#E4E2FA` | chart bars, avatar fill, selected card borders |
| `accent-bright` | `#6366F1`, `#A5B4FC` | progress (in progress), projection ring |
| `success` | `#16A34A` | solid dots, "rendu" progress, live dot |
| `success-fg` / `success-subtle` | `#0F5B3B` / `#E6F4EC` (`#D8EFE3`, `#F0FDF4`) | "Ouvert", "Présent", "Activé", "Validé" pills |
| `warning` | `#D97706` (`#F59E0B`) | solid dots ("3 demandes"), late |
| `warning-fg` / `warning-subtle` | `#8A4B05` / `#FDF0DC` | "Date passée", "En retard", "Retard · à noter" |
| `todo-fg` / `todo-subtle` | `#7C2D12` / `#FDE7D3` | "11 à noter" (to-grade) pills |
| `danger` | `#B42318` (text), `#DC2626` (solid dot/bar) | below-threshold values, destructive text buttons, unread dot |
| `danger-subtle` | `#FDE8E8`, `#FEF3F2`, `#FEF6F5`; border `#FBD5D1` | "Non rendu", "Absent", sensitive zone, alert banners |
| `orange` | `#C2410C` | accent option / warning icons |
| `teal` | `#0D9488`, `#0F766E` | the "TP" category stripe, accent option |
| `projection-bg` | `#0E0D24` (+ `#17153B`) | full-screen projection mode |

**Avatar palette** (initials avatars; bg / text), cycled by a stable hash of the member id: peach `#FDE7D3/#8A4B05`, green `#D8EFE3/#0F5B3B`, indigo `#E3E1FB/#3730A3`, pink `#FCE1EC/#9D174D`, blue `#DDEBF7/#1E4E79`, sand `#EDE9DF/#5B4A1E`. The signed-in user's avatar is `accent` with white text.

**Category stripes** (gradebook column groups, calendar events): `inset 3px 0 0 <color>` with `accent` (CC), `teal #0D9488` (TP), `fg #15151A` (exam).

### 1.3 Radii (tallies: 999px ×779, 50% ×533, 9px ×435, 12px ×285, 8px/10px ×278, 6px ×177, 11px ×167, 18px ×146, 14px ×107, 16px ×98)
One token per measured value (UX0-T01), so the kit uses no arbitrary radii (`rounded-<token>`):

| Token | Value | Use |
|---|---|---|
| `radius-pill` | 999px | chips, badges, progress bars, toggles |
| `rounded-full` | 50% | avatars, dots (Tailwind's) |
| `radius-4xs` | 2px | 3px-wide stripes, 8px bars (33 uses) |
| `radius-3xs` | 3px | 8–10px squares: legend keys, mini checks (80) |
| `radius-2xs` | 4px | 24px tags; the bubble's pointed corner (47) |
| `radius-code` | 5px | inline code, histogram bar tops (46) |
| `radius-xs` | 6px | chart bars, kbd, small tags |
| `radius-sm` | 8px | menu items, code character boxes |
| `radius-tile-sm` | 7px | 24px icon tiles, 28px inline fields (58) |
| `radius-control-sm` | 9px | small buttons (34px), logo tile |
| `radius-md` | 10px | header controls (36px), segmented track |
| `radius-control` | 11px | buttons 40px and inputs 42px |
| `radius-lg` | 12px | icon buttons 44px, selection bar, banners |
| `radius-control-lg` | 13px | mobile primary 48px |
| `radius-xl` | 14px | KPI cards |
| `radius-2xl` | 16px | section cards (desktop chart cards), all mobile cards |
| `radius-3xl` | 18px | main desktop panels (lists, tables, dashed create box) |
| `radius-dialog` | 22px | desktop dialogs (all four dialog artboards) |
| `radius-sheet` | 24px (top corners: `rounded-t-sheet`) | mobile bottom sheets |
| (bubble, composed) | 4px 18px 18px 18px / 18px 4px 18px 18px | chat bubbles (other / mine). **No token:** a four-value radius is physical and would not mirror in RTL; compose `rounded-3xl rounded-ss-2xs` (other) and `rounded-3xl rounded-se-2xs` (mine). Histogram bars (`5px 5px 2px 2px`) likewise: `rounded-t-code rounded-b-4xs`. |

### 1.4 Spacing and sizes
- Spacing steps used: 2, 4, 6, 8, 10, 12, 14, 16, 18, 20, 24, 28 px (gaps 4/6/8/10 dominate). Tailwind's 4px scale covers them (`gap-1.5` = 6px, `gap-2.5` = 10px, `p-3.5` = 14px, `p-4.5` = 18px).
- Control heights: 22 (badge), 24 (switch), 28, 30 (avatar in lists), 32 (logo), 34 (chip, small button, header avatar), 36 (header controls), 40 (button), 42 (input), 44 (tab, icon button, touch target), 48 (mobile primary / bottom nav item), 56–60 (mobile list rows).
- Page: header `padding 12px 24px`; main `padding 20px 28px 40px` (desktop with rail) or `16px 28px 40px`; content `max-width 1400px; margin 0 auto`. Rail 64px wide, `padding 20px 0`, items 44×44 radius 12, active item = white tile with `border` and `accent` icon.
- Mobile: page side padding 16px; card padding `14px 16px`; stacked gap 12px; sticky bottom bar `padding 10px 16px 22px`, white with top border.

### 1.5 Elevation and lines
The look is **flat**: borders, not shadows. Shadows only for: dialogs/sheets `0 30px 80px rgba(0,0,0,.25)`; the primary floating action `0 8px 24px rgba(79,70,229,.35)`; tiny lifts `0 1px 2px rgba(0,0,0,.06–.08)` (segmented selected; the switch knob is drawn flat); focus/live rings `0 0 0 4px rgba(22,163,74,.18)` (live dot). Lines: `1px solid border` for cards/controls, `1px solid divider` between rows, `1px dashed border` chart baselines, `1.5px dashed border-strong` for create boxes. Scrim `rgba(21,21,26,.45)`.

Tokens (UX0-T01, `shadow-<name>` utilities, dark overrides in `.dark`): `xs` the tiny lift; `sm` none (the old card shadow: cards are flat); `md` popovers and menus `0 16px 40px rgba(21,21,26,.16)` (the artboards' menu shadow); `lg` dialogs and sheets; `fab` the primary floating action; `glow` the **focus halo** (1px accent line + 4px soft ring), which the existing controls use as `focus-visible:shadow-glow` (the artboards draw no focus state).

### 1.6 Dark theme, RTL, motion
- **Dark** (the mockups are light only; the theme toggle is in Main's header): derived in UX0-T01 by mapping each alias to a dark counterpart of the same hue family: canvas oklch(0.17 0.006 286), surface 0.212, surface-subtle 0.235, surface-muted 0.26; border/divider/border-strong as white alpha 0.10/0.06/0.16; fg 0.97, fg-secondary 0.87, fg-muted 0.74; accent text `#A5B4FC` (link hover `#C7D2FE`); tints as deep oklch(≈0.26–0.31) of each hue with the light 300-step as text (`#86EFAC`, `#FBBF24`, `#FDBA74`, `#FCA5A5`); the primary and danger fills keep their light values (white text). `contrast.test.ts` checks every text pair at 4.5:1 and the large figures, dots and the focus ring at 3:1, in both themes. One light exception, kept as drawn: the warning amber `#D97706` is 3.2:1 on white cards and 2.9:1 on the canvas, so it is drawn only inside cards. **Second exception (owner decision, UX0-T04 review): the text-control border.** The artboards draw inputs, selects, textareas and the bordered search with the card border `#E7E6E1`, 1.25:1 on white, under the 3:1 of WCAG 1.4.11 for a control's boundary. Kept as drawn (decision 1, the mockups are the source of truth): each field has its visible label above it, a hover darkening and the accent focus halo. It is one token, `--border-input` (light `stone-200`, dark white 10%), used only by those controls; the alternative is `#8E8B84` (3.4:1 on white, 3.1:1 on the canvas), one line in `index.css` if the owner overturns it. **Third exception (UX0-T05, progress fills only):** the drawn progress fills `#A5B4FC` and `#F59E0B` are under 3:1 on white and are kept as drawn: a bar is decorative next to its figure, which is always written beside it. **Deliberate deviation (UX0-T05 review, decision 1 overridden for WCAG 1.4.11):** the switch's off track and the unchecked drawn radio ring are drawn `#D6D4CE` and `#C9C7C0` (under 2:1), which would be a regression for the existing switches (native checkboxes before). The kit uses `#8E8B84` instead (tokens `switch-off` and `radio-ring`: 3.4:1 on white, 3.1:1 on the canvas; a derived grey in dark). To follow the artboards, point those two tokens at `--border-strong` and `--border-input-strong` in `index.css`. The `/dev/kit` gallery shows every token in a light and a dark panel (`.light` forces the light tokens on a subtree).
- **RTL:** logical properties only (existing lint); chevrons and slide directions mirror; the bubble radii swap.
- **Motion:** unchanged rules of ROADMAP §2.7 (Tailwind-only, reduced-motion), restyled: no glow shadows; press scale 0.98; 150–200 ms.

## 2. Components (kit `web/src/ui/`, every part with `data-testid`)
Measured patterns, by the number of artboards they appear in. "New" = no equivalent today.

| Component | Spec (from the artboards) |
|---|---|
| **Button** | `primary`: h40, px14, radius 11, bg `accent`, white, 600 14px, icon 16 gap 8. `dark`: same on `fg` ("Créer", "Lancer l’appel"). `secondary`: white, 1px `border`, `fg`, 500. `ghost`: transparent, `fg`. `danger-text`: transparent, `#B42318`, 600. `danger-outline`: white, border `#FBD5D1`, text `#B42318`. Sizes: `sm` h34 px12 radius 9 13px gap 6; `md` h40; `lg` (mobile) h48 radius 13 full-width; **`hero` h44 px18 radius 12 gap 10** (a page header's main action: Main's "Démarrer une séance"; UX0-T04, missing here before). On `fg` surfaces (selection bar, `on-dark`): bg `rgba(255,255,255,.1)`, white, h34 px10 r9 13px. Flat: no gradient, no shadow. The phone artboards draw 34/40px buttons too, so the drawn sizes do not grow on phones; a 48px touch area is added on coarse pointers. |
| **IconButton** | 36×36 r10 (header, icon 18), 44×44 r12 (mobile header, rail, icon 20), 34×34 r8 (rows and toolbars, `#3F3E46` or `#5F5E66`, icon 16), 30×30 r8 bordered white (± steppers, red/green icon 13–14); transparent, `fg`; `aria-label` required. Kit: sizes `xs` 30, `sm` 34, `md` 36, `lg` 44; variants ghost, secondary, primary (round send button), on-dark; tones default, secondary, muted, danger, success. |
| **Input / Field** | h42, px12, r11, 1px `border`, label above: **13px 600 `fg`** mb6 (corrected UX0-T04: 8 of the 12 labelled 42px fields, all the dialogs; the 12px 600 `fg-muted` label is the quick-create row of Assignments only). Inline-number field (points): small width, unit suffix "pt". Date field shows `jj/mm/aaaa, --:--` with calendar icon. Char counter "0 / 2000" 11–12px muted, at the end of the hint line. On phones the text is 16px and the field 48px (iOS zoom, M8-T08: kept over the artboards). |
| **SearchField** | h36 r10 filled `surface-muted`, no border, 16px icon, gap 8, placeholder 13px; also h38 r10 and h40 r11, filled or bordered (white, 1px `border`) inside panels; pill (r999) in the discussion search, whose search mode draws a 2px accent border (the kit's focus halo). Header variant with `⌘K` kbd (JBM 11px, white, 1px border, r6, px6, py2). Clear button in search mode. The header field is 420px + 2×12px padding (content-box): 444px. |
| **Select / Menu button** | chip-style "Groupe : tous ▾", "Novembre ▾" (h34 pill) or field-style (h42) opening a Menu. |
| **Textarea** | **r12** border (all the drawn textareas), p `10px 12px`, 14px (JBM 13px / 1.6 for Markdown source), min rows by context; markdown toolbar on the label's line: a `canvas` track r10 p3 gap2 of 34px r8 icon buttons (`#3F3E46`, icon 16): Gras, Liste, Lien, Code, Formule, Image. |
| **Checkbox / Radio** | the native 18px control with `accent-color: accent` (41 of the 43 drawn; the 22px drawn tiles with a 1.5px `#C9C7C0` border are list-row checks, UX0-T05). **RadioCard** / **OptionRow** (UX0-T05, corrected): cards p10, 1px `border`, r12, gap 10, a drawn 18px radio (2px ring, `#C9C7C0` drawn, `#8E8B84` built: token `radio-ring`, §1.6; checked: accent ring and 8px dot) then title **13 600** + description 12 muted; checked = a **2px accent border** (padding 9, same box) on **white** (GradebookSettings, QuizDetail); with a 34px r10 icon tile: r14 p14, title 14, the 20px radio last (DiscussionReports). Option rows (MobileReport): min-h 48, px4, divider below, 14px (600 checked), a 22px radio at the end. Grading's `#F5F5FF` mode buttons are a screen pattern, not this. |
| **Switch** (UX0-T05) | 40×24, padding 2, r999; off `#D6D4CE` drawn, **`#8E8B84` built** (token `switch-off`, for 3:1; §1.6), on the accent (token `switch-on`: `#4F46E5`, a lighter indigo in dark for 3:1); knob 20 white, **no shadow** (all 13 drawn; corrected UX0-T05). Built as a native checkbox with `role="switch"` (the artboards write `aria-pressed` on a button; the kit keeps the Checkbox API so the existing switches migrated as is). Row: title 14 **600** (Account, MAccount; 500 in Presence and Supports) + description 12 muted, gap 12 (14 in Account), padding 10–12px 0, min-h 56 on phones (MAccount), `divider` top on every row after the first. |
| **SegmentedControl** (UX0-T05) | "Séances · Grille · Statistiques" (Presence, MobilePresence), "Mois · Semaine · Agenda" (Calendar, CalendarWeek), "Inscrits 36 · Demandes ③ · Liste officielle" (Students, StudentsImport), "Français · العربية" (Account: a variant, r11 track, gap 4, segments r8 at equal width, unselected 400; the kit draws it with `fill` and the common r12/r9 values). **Corrected UX0-T05:** track `#EDECE8` (token `segmented-track`, 9 artboards; not `surface-muted`), **r12, padding 4, gap 2**; segments h34 (h32 in Calendar) px14 r9 13px; selected white, `fg` 600 + the tiny lift; others transparent `fg-muted` 500; counts: a 12px muted number or an 18px pill `#C2410C` white 11/700 (token `count-alert`). Full width on phones (equal columns). The artboards draw `tablist`/`tab` (views) and `aria-pressed` (choices): the kit has `semantics="tabs"` and a radiogroup by default. "Prêtes seulement · Toutes" (GradebookPublish) is drawn as FilterChips, not a segmented control. |
| **FilterChip** (UX0-T05) | h34 px12 r999 13px 500, nowrap, `aria-pressed`; off: white + 1px `border` + `fg`; on: bg/border `fg`, white; count inline at opacity .7 (92 of 132 drawn; .65/.6 elsewhere: one value kept). Calendar's class filters add a 10px r3 key and show "on" as `accent-subtle` with an accent border and `accent-fg-strong` 600 text. **ChipRow:** desktop wraps, gap 8; phones a non-wrapping row that scrolls sideways, gap 6, padding `10px 16px` (34 of the 42 phone rows). |
| **Badge / StatusPill** | h22 px8 r999 11px 600 gap 4, optional 6px dot (the tone's solid) or 11–12px icon, tones: success, warning (late), todo (to grade), danger, accent (`#EEEDFF`/`#3730A3`), neutral (**`#F0EFEB`/`#3F3E46`**, the most drawn: 92; corrected UX0-T04, alias `neutral-subtle`), dark. **Tag** shape: h22 px8 **r6 12px** 600 for group and kind tags, in pink and blue (the avatar tones), accent, success, warning (and cyan for info tags). |
| **Avatar** | 22, 26, 28, 30 (rows, the most drawn), 32, 34 (header), 36, 40, 72 (account), round, initials 600 scaled with the circle: 7, 9, 10, 10, 11, 13, 12, 14, 25px (SG at 72; tokens `text-initials-*`), palette §1.2; stack: 30px, −8px overlap, 2px white ring, then "+8 en ligne" 12px muted. |
| **Tabs** (restyle) | underline tabs h44 px14 gap 4, 14px; active `fg` 600 + 2px `accent` bottom; inactive `fg-muted` 500; optional count, gap 6: an 18px pill 11px 600 (accent with white for unread, `warning-subtle`/`warning-fg` for to-grade; 28px wide: min-width 18 + 2×5 padding, content-box) or a plain 12px muted number ("Étudiants 48"); container bottom border; horizontal scroll; last tab pushed to the end with a 15px icon ("Réglages"). Mobile: same inside white bar. |
| **Card / Panel** | white, 1px `border`; r18 desktop panel (p16–18), r16 section (p18), r14 KPI (p16); mobile r16 p`14px 16px`. Header row: h2 15/600 (16/600 in desktop panels) + right link 13/500. Dashed variant for create: 1.5px dashed `border-strong` (token `border-create`). |
| **Menu** | 230px content-box + p6 + 1px border = 244px, r14, `shadow-md`; items h38 px12 r8 gap10 13px `fg` with a 16px icon; destructive item `#B42318`. |
| **StatCard** (UX0-T05) | Desktop (Main): p16 r14; label 13 500 muted; value 8px below, SG 32/600 −0.02em lh1, unit 18 muted; footnote 10px below, 12 muted, or a 12/600 colored link with a 6px dot (`8A4B05` + `D97706`); an optional aside (the sparkline). Phones (MQuizResults, MobileStudentProfile): **p `12px 14px` r16**, label 12, value 4px below at 22, footnote 11; value may be toned (danger "Sous 10"). Grid `repeat(auto-fit,minmax(170px,1fr))` gap 12; phones 2 columns gap 10. |
| **ListRow** (UX0-T05) | flex row, `divider` top border, hover `surface-subtle`, trailing chevron 18 `fg-muted` (mirrored). **Entity** (MAssignment, MobileStudents): avatar 30 (40 on the phone roster), name 14/600, meta 11–12 muted, a value at the end; gap 10 (12), min-h 56 (68 in MobileStudents with px16); rows inside a padded card have no padding of their own. **Item** (Assignments, Quizzes, Labs): py16 px18, gap 14/20, wrapping: title 15/600 + pills, meta 12 with icons (gap 4/14), then a stats block (progress, counts, pills) that wraps under the title when narrow. |
| **DataTable** (restyle) | header row 12px 600 muted on `surface-subtle`, sortable ("Nom ↑"), cell 13px, rows divider, selection checkboxes, row actions menu, sticky first column (gradebook), pagination footer (UX0-T05 `Pagination`: padding `12px 16px`, divider top, 13px muted "1–10 sur 36", 36px bordered r9 ‹ › gap 6; `ShowAllFooter`: "12 sur 38 · Afficher tout", the link 600; 12px in Gradebook with its keyboard hint; "Afficher plus" in QuestionBank). |
| **SelectionBar** (UX0-T05) | inside the table card: margin 8, r12, bg `fg`, white, padding `6px 6px 6px 14px`, gap 8, wrapping; "2 sélectionnés" 13/600 + on-dark buttons (h34 px10 r9 13px) + a 34px clear icon pushed to the end. The destructive action "Retirer" is red on dark: `rgba(239,68,68,.18)` fill, `#FECACA` text (tokens `inverse-danger`, `inverse-danger-fg`; Button `on-dark-danger`). |
| **ProgressBar** (UX0-T05) | h6 r999 track `divider` (41 of 54; h8 in QuizResults' per-question rates), rounded fill: accent, success (48), danger `#DC2626` (15), warning `#D97706` (8), `#F59E0B` (4); stacked variant: square segments in an `overflow: hidden` track, green done + accent handed in (Assignments) or green + `#A5B4FC` in progress (Labs; token `accent-muted`); w80 inline or `flex: 1`. The figure is always written beside it; `#A5B4FC` and `#F59E0B` are under 3:1 on white (accepted, as drawn). |
| **Charts** (new, hand-rolled SVG/HTML) | `BarChart` (attendance per session: bars r6 `#DCDAF9`, last/current `accent`, values 11px above, labels S1…S8, dashed baseline, h150); `Histogram` (notes per 2-point bin, below-10 bins `danger`); `HBarList` (success per question, hardest in red); `RingTimer` (QR renewal, 44/56 px); `Sparkline`-free. |
| **PageHeader** (restyle UX0-T06) | trail 8px above (10px under a back link); a wrapping row, gap 12: h1 SG 28/600 −0.02em (22px on phones, `title-1-m`) with an optional pill beside it (gap 10), the subtitle **14px** `fg-muted` 2px below, or a **meta line** 13px muted, items spaced `6px 16px` (Assignment, Lab, QuizDetail); actions gap 8 at the end, **bottom-aligned** (Classes, Calendar, CourseContent, Rubrics) or **centered** beside a meta line (the detail pages); the next block 18px below. |
| **Breadcrumb / BackLink** (new UX0-T06) | trail (20 desktop artboards): 13px `fg-muted`, gap 8, links `fg-muted`, `/` separators `aria-hidden`, the current page in `fg`; a crumb may start with a 16px back chevron (QuestionDrafts). The artboards draw a plain `div`: the kit is a `nav` + `ol` with `aria-current`. Back link (Assignment, Lab, LiveLab, QuizDetail, QuizResults, QuestionEditor, RubricEditor, Grading): 16px chevron + the parent's name, 13px muted, gap 6. |
| **PageContainer** (UX0-T06) | every desktop `main`: padding `16px 28px 40px` (`20px 28px 40px` in Main, beside the rail; Discussion's three columns `16px 28px 32px`), then `max-width: 1400px; margin: 0 auto` (token `max-w-page`); phones 16px a side. AppShell's `<main>` applies it (UX0-T06), so pages do not. |
| **AppHeader (desktop)** | white bar, bottom border, `12px 24px`: logo tile 32 r9 `fg` "K" (SG 700 16) + "Kourassa" SG 600 16; org switcher button h36 r10 bordered; search (flex 1, max 420); end: language (text button), theme, bell (red 8px dot with white 2px ring), avatar 34 `accent`. |
| **NavRail** (new; replaces the sidebar) | 64px column; icons 44×44 r12; active white tile + border + accent icon; tooltips; order: Classes, Calendrier, Statistiques, Carnet de notes (+ Cours, Grilles: UX decision D3). |
| **MobileAppHeader** (new) | sticky white, bottom border, `8px 8px 8px 4px`, gap 4: back 44 r12 (22px chevron, stroke 2 drawn, 1.8 in the kit), then two lines (12px muted context, 20px SG title ellipsis), trailing icon buttons 44. **Root variant** (MClasses, no back): padding `12px 8px 8px 16px`, the title SG 24 (`title-root`) with the 12px context **below** it. Mobile's class header (15px 600 title, padding `10px 12px`, gap 8) is a screen pattern of UX2-T04. Top padding grows with `safe-area-inset-top`. |
| **MobileBottomNav** (new) | sticky bottom, equal columns, `6px 8px 22px` (the 22 is the home-indicator room: `max(22px, safe-area-inset-bottom)`), items min-h48 gap 2, icon 20 + 11px label, active `accent` 600, others `fg-muted` 500; a badge dot is the bell's 8px `#DC2626` dot with a 2px white ring (Main, Mobile). **Sections variant** (Mobile's class sections bar, UX0-T06): sticky top, 5 columns, padding `0 4px`, top and bottom borders, items min-h56 gap 4, the active one with a 3px accent bar on its top edge (inset 22%, r `0 0 3px 3px`); count pills 16px, 10px 700, 2px white ring, at `top -6px; start 12px` on the icon, accent (unread) or `#C2410C` (to grade). |
| **StickyActionBar** (new, mobile) | sticky bottom white bar, top border, `10px 16px 22px` (11 phone artboards; MobileSession 24), gap 8, one or two `lg` buttons sharing the row; bottom padding `max(22px, safe-area-inset-bottom)`. |
| **BottomSheet** (new, mobile dialogs) | scrim, white sheet r24 top, grabber 40×5 `#D6D4CE` (decorative: no swipe), title SG 18 (`title-3`; 17–19 in the artboards) + close 44 r12 (icon 20), header 10px under the grabber (14 with a leading avatar or icon tile, gap 12); padding **`8px 18px 28px`** (corrected UX0-T06: the four sheets draw 16, 18, 18 and 20px sides; 18 kept; the 28 bottom grows with the safe area). MobileReport draws no close button: the kit always shows one (no swipe requirement). From 768px the sheet stays at the bottom, 32rem wide, centered. |
| **Dialog** (restyled Modal, UX0-T06) | r22 `radius-dialog`, white, shadow `0 30px 80px rgba(0,0,0,.25)` (`shadow-lg`) on the scrim, **widths 600 / 640 / 860 / 900** (GradebookAddColumn, GradebookPublish, StudentsImport, QuestionGenerate; corrected from ~560–720) at most `100% − 40px`, top **36–60px** from the viewport top (kit: 48px from 768px up, centered on phones). Header `20px 22px 14px`, gap 12: an optional 40px r12 `accent-subtle` icon tile, the SG 20 title (`title-dialog`) with an optional 13px muted line under it, a **36px r10** close (icon 18). Body `0 22px 18px`, scrolls. Footer `14px 22px`, `divider` top, `surface-subtle` (`#FBFAF7`) fill, gap 10, actions at the end (40px buttons), an optional 12px muted note at the start. Not followed per screen: StudentsImport's 24px sides and 40px close, QuestionGenerate's header border and gradient tile, the 13px notes (screen tasks may follow their artboard). |
| **Stepper** (UX0-T05) | − value +: bordered white buttons **28 r8** (QuestionGenerate, icon `#3F3E46`, value SG 600 18 wide), **30 r8** (Session participation points: minus `#B42318`, plus `#0F5B3B`, value 13/700 min-w 28), **40 r11** on phones (MQuestionGenerate, value 22 wide). StudentProfile draws its two point buttons 36×32 without a value (not a stepper). |
| **InfoBanner** (UX0-T05) | Gradebook, GradebookPublish, GradebookAddColumn (warning: `#FFFBEB`, border **`#F3E3B3`**, text `#6B3A04`, icon 18 `#C2410C`) and StudentProfile, MobileStudentProfile (danger: `#FEF3F2`, border `#FBD5D1`, text **`#7A271A`** (token `danger-banner-fg`), icon 20 `#B42318`): r14, padding `12px 16px` (`12px 14px` phones), gap 12 (10), 13px, a bold lead-in, actions after the text (the text takes 360px before they wrap). `role="alert"` as drawn for banners that appear after an action; banners present when the page loads take `live="none"`. Info and success tones are composed from their families (not drawn). **Corrected UX0-T05:** `warning-banner-border` is `#F3E3B3` (the 12 drawn banner borders), not `#FDE68A` (the search highlight fill). |
| **EmptyState** (restyle UX0-T05) | not drawn in any artboard: built from their parts, a 44px r12 `surface-muted` tile with a 20px muted icon, the 15/600 card title, 13px muted text and the action, centered; API unchanged. |
| **Kbd** | JBM 11px, white, 1px border, r6, px6 py2, `fg-muted`; always left-to-right ("⌘K" in Arabic too). |
| **CodeChars** (UX0-T05) | join/check-in code split per character, JBM 700, on the projection surfaces only: boxes white 8% fill + 14–16% white border; **corrected UX0-T05:** 34×44 **r9** 22px gap 6 with a 10×2 dash between the two groups of 4 (Main), 40×50 **r10** 24px (Session), 66×82 r10 52px gap 10 in `#C7D2FE` (SessionProjection; token `projection-code`). Mobile writes the code as plain JBM 24 text. |
| **DayBadge** (UX0-T05) | date tile 52×58 r12 `surface-muted` (Presence, MobilePresence; 52×60 in Mobile's next session): weekday and month **10px 700 +0.08em** muted (600 in Mobile), day SG 20/600 lh1.1 (22 lh1.05 in Mobile); today/live: accent fill, white text, the small lines at 80%. The 11px "JEU 20 NOV" chip is the `overline-date` text style, not this tile. |
| **ChatBubble set** | message rows with avatar 30, name 13/600 + time 11 muted, bubble r(4,18,18,18) `surface-muted`, mine `accent-subtle`; teacher answer marked "Marqué comme réponse" (success); deleted "Message supprimé…" italic muted; reactions chips; hover actions (Réagir, Répondre, Répondre en privé, ⋯); typing line; composer (attach, input with emoji, send 40 accent). |

**Reading the artboards' sizes:** the artboards are content-box (no `box-sizing` reset) except where a style says `border-box` (their inputs) and on `<button>` (border-box by default). A `min-width` or `width` with padding therefore measures more than written: the tab count pill (18 + 10 = 28px), the menu (230 + 12 + 2), the header search (420 + 24). The kit is border-box and uses the drawn totals.

### 2.1 Icons (UX0-T04)
The artboards draw 1 278 inline 24×24 icons: 1 241 with a 1.8 stroke, 35 at 2.0, 2 filled; sizes 11 to 30px (16px ×329, 15 ×245, 13 ×218, 18 ×112, 14 ×106, 20 ×66, 17 ×60, 11 ×50, 22 ×40, 12 ×33, 19 ×16, 28–30 ×3). They are 84 distinct glyphs; the two "more" dot sizes are one icon, so the kit has **83 artboard icons** (`web/src/ui/icon-paths.ts`, each with its use count, artboard count and drawn sizes), copied path for path (circles and rects written as path commands), plus 12 app icons the artboards do not draw (arrowBack, menu, moon, sidebar, logout, inbox, home, me, scan, rubric, userPlus, award). Of the 83, 28 replaced an app icon of the same meaning with the artboard's geometry (check, plus, more, trash, chevrons, pencil, eye, eyeOff, file, calendar, archive, bell, sun, close, clock, sparkles, classes, grades (now the table glyph of "Notes"), download, paperclip, image, info, flag, message, monitor, building, play) and **55 are new**: alertTriangle, ban, bold, brackets, caretDown, checkSquare, chevronLeft, chevronRight, clipboardCheck, cloze, code, copy, dashboard, expand, fileText, folder, formula, grip, hand, hash, help, import, keyboard, link, list, live, lock, mapPin, megaphone, minus, pin, qr, refresh, repeat, reply, rotateCcw, scheduled, search, send, settings, share, smile, star, stats, stop, swap, target, terminal, textShort, thumbsUp, unlock, upload, users, video, volumeOff. Sizes 11–22 are `<Icon size>` steps; the default stroke is 1.8; directional icons take `mirror` (flipped in RTL).

## 3. Utilities
- `formatNumber` (fr: comma, `14,6`; drops trailing zeros: `13`, `17,75`), `formatPercent` (`87 %`, NBSP), `formatGrade` (`/20` suffix), `formatShortDate` (`jeu. 19 nov.`, `19/11`, `19/11/2026 · 10:00`), `formatRelative` (`il y a 2 h`, `Hier`, `Mar.`, `dans 3 h`, `dans 1 j 4 h`), `formatDuration` (`64 min`, `12:40`), `formatBytes` (`1,2 Mo`, `4 Ko`) — fr and ar, org time zone (rule 13).
- `initials(name)`, `avatarTone(id)` (stable hash → 6 tones).
- `pluralize` with Arabic plural forms (exists in i18n runtime; verify).
- `useIsPhone()` (UX0-T06, `ui/useIsPhone.ts`): true below 768px (`(min-width: 48rem)` does not match), live on resize, desktop on the server and without matchMedia (D5). CSS uses `md:`/`max-md:`; the hook is for markup that differs.

## 4. Color inventory (all 98 colors, exact OKLCH)
Generated from the 70 artboards (`fill`/`stroke`/`style` uses). `tokens.test.ts` keeps its rule (palette values in `index.css` only, OKLCH only); these are the values to paste.

| Hex | OKLCH | Uses (bg / text / border / svg) | Total |
|---|---|---|---|
| `#5F5E66` | `oklch(0.4856 0.0127 291.67)` | text 1969, svg-stroke 4 | 1973 |
| `#15151A` | `oklch(0.1980 0.0100 285.46)` | text 1467, bg 125, border 45, shadow 8 | 1645 |
| `#FFFFFF` | `oklch(1.0000 0 0)` | bg 1077, text 362, border 72 | 1511 |
| `#F0EFEB` | `oklch(0.9518 0.0054 95.10)` | border 1036, bg 223 | 1259 |
| `#E7E6E1` | `oklch(0.9243 0.0068 97.36)` | border 1143, bg 34 | 1177 |
| `#B42318` | `oklch(0.5003 0.1821 29.51)` | text 399, bg 1 | 400 |
| `#0F5B3B` | `oklch(0.4185 0.0888 159.55)` | text 306, bg 10 | 316 |
| `#3F3E46` | `oklch(0.3679 0.0136 291.46)` | text 284 | 284 |
| `#F6F6F3` | `oklch(0.9723 0.0040 106.47)` | bg 226 | 226 |
| `#C9C7C0` | `oklch(0.8293 0.0099 93.59)` | text 166, border 34 | 200 |
| `#8A4B05` | `oklch(0.4792 0.1111 59.10)` | text 177 | 177 |
| `#3730A3` | `oklch(0.3984 0.1773 277.37)` | text 163, border 2 | 165 |
| `#E6F4EC` | `oklch(0.9545 0.0182 161.12)` | bg 161 | 161 |
| `#16A34A` | `oklch(0.6271 0.1699 149.21)` | bg 141, text 17, border 3 | 161 |
| `#4F46E5` | `oklch(0.5106 0.2301 276.97)` | accent 69, bg 39, shadow 15, border 2 | 125 |
| `#EEEDFF` | `oklch(0.9522 0.0241 288.49)` | bg 116 | 116 |
| `#FDE7D3` | `oklch(0.9405 0.0359 64.67)` | bg 101 | 101 |
| `#FDF0DC` | `oklch(0.9601 0.0299 78.79)` | bg 96 | 96 |
| `#4338CA` | `oklch(0.4568 0.2146 277.02)` | bg 69, text 18 | 87 |
| `#FEF6F5` | `oklch(0.9791 0.0087 26.02)` | bg 87 | 87 |
| `#9D174D` | `oklch(0.4587 0.1697 3.82)` | text 82 | 82 |
| `#FCE1EC` | `oklch(0.9348 0.0328 351.16)` | bg 81 | 81 |
| `#1E4E79` | `oklch(0.4133 0.0888 248.73)` | text 77 | 77 |
| `#DDEBF7` | `oklch(0.9332 0.0221 243.81)` | bg 76 | 76 |
| `#FAFAF8` | `oklch(0.9845 0.0026 106.45)` | bg 72 | 72 |
| `#F3F2EE` | `oklch(0.9608 0.0054 95.10)` | bg 71 | 71 |
| `#FBFAF7` | `oklch(0.9850 0.0041 91.45)` | bg 71 | 71 |
| `#312E81` | `oklch(0.3588 0.1354 278.70)` | text-decoration 69 | 69 |
| `#D8EFE3` | `oklch(0.9319 0.0291 163.21)` | bg 53 | 53 |
| `#7C2D12` | `oklch(0.4084 0.1165 38.17)` | text 51 | 51 |
| `#6366F1` | `oklch(0.5854 0.2041 277.12)` | bg 40, text 10, border 1 | 51 |
| `#E3E1FB` | `oklch(0.9192 0.0352 289.22)` | bg 48 | 48 |
| `#5B4A1E` | `oklch(0.4169 0.0653 88.11)` | text 47 | 47 |
| `#DC2626` | `oklch(0.5771 0.2152 27.33)` | bg 46 | 46 |
| `#EDE9DF` | `oklch(0.9344 0.0140 88.69)` | bg 46 | 46 |
| `#F59E0B` | `oklch(0.7686 0.1647 70.08)` | bg 38, shadow 2 | 40 |
| `#0D9488` | `oklch(0.6002 0.1038 184.70)` | bg 30, shadow 5, border 2 | 37 |
| `#D97706` | `oklch(0.6658 0.1574 58.32)` | bg 32, border 2, shadow 2 | 36 |
| `#D6D4CE` | `oklch(0.8698 0.0085 91.49)` | border 22, bg 9 | 31 |
| `#FDE8E8` | `oklch(0.9478 0.0230 17.56)` | bg 29 | 29 |
| `#C2410C` | `oklch(0.5534 0.1739 38.40)` | bg 16, text 11, accent-color 1 | 28 |
| `#6B3A04` | `oklch(0.4016 0.0916 60.03)` | text 27 | 27 |
| `#FEF3F2` | `oklch(0.9725 0.0119 23.70)` | bg 25 | 25 |
| `#9CA3AF` | `oklch(0.7137 0.0192 261.32)` | bg 24 | 24 |
| `#DCDAF9` | `oklch(0.8995 0.0422 288.48)` | bg 14, border 6 | 20 |
| `#B9B6E6` | `oklch(0.7950 0.0676 287.62)` | text 18, svg-stroke 1 | 19 |
| `#F0FDF4` | `oklch(0.9819 0.0181 155.83)` | bg 18 | 18 |
| `#DB2777` | `oklch(0.5916 0.2180 0.58)` | bg 17 | 17 |
| `#0E7490` | `oklch(0.5198 0.0936 223.13)` | text 16 | 16 |
| `#F5F5FF` | `oklch(0.9730 0.0133 286.15)` | bg 15 | 15 |
| `#FDE68A` | `oklch(0.9243 0.1151 95.75)` | bg 11, text 4 | 15 |
| `#CFFAFE` | `oklch(0.9563 0.0443 203.39)` | bg 15 | 15 |
| `#F1F0EC` | `oklch(0.9548 0.0054 95.10)` | bg 15 | 15 |
| `#E0DDFB` | `oklch(0.9091 0.0408 290.15)` | border 11, shadow 2, bg 1 | 14 |
| `#EEF2FF` | `oklch(0.9619 0.0179 272.31)` | bg 13 | 13 |
| `#F7F6FF` | `oklch(0.9765 0.0120 291.29)` | bg 12 | 12 |
| `#FFFBEB` | `oklch(0.9869 0.0214 95.28)` | bg 12 | 12 |
| `#F3E3B3` | `oklch(0.9170 0.0646 91.81)` | border 12 | 12 |
| `#1E40AF` | `oklch(0.4244 0.1809 265.64)` | text 12 | 12 |
| `#B5B4BB` | `oklch(0.7729 0.0099 292.74)` | text 12 | 12 |
| `#FBD5D1` | `oklch(0.9040 0.0431 25.06)` | border 12 | 12 |
| `#FCA5A5` | `oklch(0.8077 0.1035 19.57)` | bg 10 | 10 |
| `#EDECE8` | `oklch(0.9427 0.0054 95.10)` | bg 9 | 9 |
| `#17153B` | `oklch(0.2235 0.0710 281.35)` | bg 6, text 3 | 9 |
| `#E4E2FA` | `oklch(0.9216 0.0325 289.57)` | text 9 | 9 |
| `#8E8D95` | `oklch(0.6468 0.0118 291.82)` | bg 9 | 9 |
| `#FAFAFF` | `oklch(0.9865 0.0066 286.28)` | bg 8 | 8 |
| `#A5B4FC` | `oklch(0.7853 0.1041 274.71)` | bg 4, svg-stroke 3, accent-color 1 | 8 |
| `#9A99A0` | `oklch(0.6860 0.0102 292.70)` | text 7 | 7 |
| `#FDBA74` | `oklch(0.8366 0.1165 66.29)` | border 5, shadow 2 | 7 |
| `#64748B` | `oklch(0.5544 0.0407 257.42)` | bg 7 | 7 |
| `#DDF4F1` | `oklch(0.9495 0.0244 187.31)` | bg 6 | 6 |
| `#86EFAC` | `oklch(0.8712 0.1363 154.45)` | text 4, border 2 | 6 |
| `#FDF3E2` | `oklch(0.9674 0.0249 81.13)` | bg 6 | 6 |
| `#2563EB` | `oklch(0.5461 0.2152 262.88)` | bg 5 | 5 |
| `#BBF7D0` | `oklch(0.9250 0.0806 155.99)` | text 5 | 5 |
| `#8B5CF6` | `oklch(0.6056 0.2189 292.72)` | bg 5 | 5 |
| `#0F2A1D` | `oklch(0.2593 0.0416 160.53)` | bg 3, text 2 | 5 |
| `#60A5FA` | `oklch(0.7137 0.1434 254.62)` | bg 5 | 5 |
| `#7A271A` | `oklch(0.3975 0.1183 31.52)` | text 5 | 5 |
| `#FBD9A8` | `oklch(0.9022 0.0738 76.64)` | border 4 | 4 |
| `#FFFBF3` | `oklch(0.9890 0.0114 84.58)` | bg 4 | 4 |
| `#DBEAFE` | `oklch(0.9319 0.0316 255.59)` | bg 4 | 4 |
| `#FFF8EE` | `oklch(0.9818 0.0152 77.07)` | bg 3 | 3 |
| `#0F5B53` | `oklch(0.4258 0.0705 184.09)` | text 3 | 3 |
| `#0E0D24` | `oklch(0.1754 0.0463 282.47)` | bg 3 | 3 |
| `#C7D2FE` | `oklch(0.8699 0.0622 274.04)` | text 2, bg 1 | 3 |
| `#4ADE80` | `oklch(0.8003 0.1821 151.71)` | bg 2, text 1 | 3 |
| `#FBBF24` | `oklch(0.8369 0.1644 84.43)` | bg 2, text 1 | 3 |
| `#FECACA` | `oklch(0.8845 0.0593 18.33)` | text 2 | 2 |
| `#FFF7ED` | `oklch(0.9796 0.0158 73.68)` | bg 2 | 2 |
| `#34D399` | `oklch(0.7729 0.1535 163.22)` | bg 2 | 2 |
| `#FCD34D` | `oklch(0.8790 0.1534 91.61)` | text 2 | 2 |
| `#FEF9C3` | `oklch(0.9729 0.0693 103.19)` | bg 2 | 2 |
| `#8E8AC4` | `oklch(0.6590 0.0855 286.96)` | text 1 | 1 |
| `#9A3412` | `oklch(0.4698 0.1430 37.30)` | text 1 | 1 |
| `#A8AEB8` | `oklch(0.7491 0.0159 260.73)` | bg 1 | 1 |
| `#2B2B30` | `oklch(0.2911 0.0090 285.83)` | text 1 | 1 |
