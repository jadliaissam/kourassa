// The release number (semver, from package.json) in a corner of every page:
// small and faint, never in the way (no taps, under the bars and dialogs).
export function AppVersion() {
  return (
    <span
      data-testid="app-version"
      aria-hidden="true"
      className="pointer-events-none fixed end-1 bottom-0.5 z-0 font-mono text-[9px] leading-none text-fg-muted opacity-40 select-none print:hidden"
    >
      v{__APP_VERSION__}
    </span>
  )
}
