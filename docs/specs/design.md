# Look, palette and motion (M0-T08a)

Owner requirement (ROADMAP §2.7, PLAN.md Round 73): modern and elegant, the look and feel of smsgate (`../smsgate/web`) with its palette, and many small animations that make the UI feel snappy. Animations are handled entirely by Tailwind.

## Palette (`web/src/index.css`)
- Scales copied from smsgate: `brand` (violet-indigo, hue 278), `ink` (cool neutrals), `emerald`, `amber`, `rose` (only the steps in use). They are oklch, defined once, and never used directly in components (`tokens.test.ts`).
- Components use semantic aliases, overridden for `.dark`:
  - `canvas`, `surface`, `surface-muted`, `border`, `border-strong`, `fg`, `fg-muted`.
  - `brand` is the **fill** of primary controls (brand-600 with white text in both themes), with `brand-strong` (gradient end) and `brand-hover`. `brand-subtle` is the tinted background (active nav, notices).
  - `accent` is brand-colored **text and icons** on surfaces: brand-600 in light, brand-300 in dark.
  - `danger*`, `success-*`, `warning-*`, `ring`, `scrim`.
- Shadows: `shadow-xs|sm|md|lg` (layered, with a top highlight in `sm`/`md`) and `shadow-glow` (brand glow on primary hover and focused inputs). All reference `--elevation-*`, so dark mode re-points them.
- `tokens.test.ts` checks WCAG AA (4.5:1) for every text pair the components render, in both themes.

## Component recipes
- Primary button: top-lit gradient `from-brand to-brand-strong`, inset ring, `hover:to-brand-hover hover:shadow-glow`. Secondary: surface with border. Ghost: muted text. Radius `rounded-xl` (md) / `rounded-lg` (sm).
- Inputs and selects: `rounded-lg`, hover darkens the border, focus shows the brand border plus `shadow-glow` (`outline-hidden`, so forced-colors mode keeps an outline); an invalid field stays red on hover and focus.
- Links styled as buttons use `buttonClasses()` from `ui/button-styles.ts`, the same recipe as `<Button>`.
- Cards and dialogs: `rounded-2xl` (auth card, modal), `rounded-xl` (tables, toasts).
- Auth pages: a blurred `bg-brand/15` glow behind the card.

## Motion
- Tokens in `@theme`: `--ease-snappy` and `animate-fade-in`, `pop-in`, `slide-in-start|end` (logical: `--dir-sign` flips them in RTL), `toast-in`, `step-in`, `success-pop`, `shake`, `shimmer`, `flash`. Durations 200–420 ms; shimmer loops. Enter animations fill `backwards`, never `forwards`/`both`: a finished animation must not leave its element a stacking context or the containing block of fixed descendants. `success-pop` and `flash` are defined for later screens (saved values, grade cells) and not used yet.
- Where they are used:
  - press: `motion-safe:active:scale-[0.97]` on buttons, `[0.98]` on nav links, `scale-90` on checkboxes;
  - hover and focus: `transition-[…] duration-150` on buttons, fields, tabs, nav links and table rows;
  - enter: auth card `pop-in`, wordmark and footer `fade-in`, page content `step-in` when a page mounts (AppShell `main`; each page renders its own shell, so a move between pages replays it, but a param change on the same page does not), tab panels `step-in`, modal `pop-in` + backdrop `fade-in`, drawer `slide-in-start|end`, toasts `toast-in`, empty-state icon `pop-in`, the chosen theme icon and active nav icon `pop-in`;
  - feedback: field errors `step-in`, the login error `shake` (replayed on every failed attempt), skeletons `shimmer`.
- Rules (`src/motion.test.ts`): no animation library in `package.json`; no inline `style` animation or `transform`; no Web Animations API; keyframes only in `index.css`, and each `--animate-*` names one; no `.animate(`, `KeyframeEffect`, or `el.style.transform|transition|animation` writes; no `animate-${…}` built at runtime; every `animate-*` and `transition*` has a `motion-reduce:…-none` reset **in the same class string** (it may carry the same variants, as in `motion-reduce:open:animate-none`); a transform on a state variant (`hover:`, `active:`, `focus:`, `open:`, `checked:`, `aria-*:`, `data-*:`, `group-*:`, `peer-*:`) is gated with `motion-safe:`. The global `prefers-reduced-motion` block in `index.css` stays as a safety net.
- Adding an animation: add the keyframes and an `--animate-*` token in `@theme`, use the utility, add the `motion-reduce:` reset.
