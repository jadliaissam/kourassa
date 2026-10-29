// Runs before first paint (a blocking classic script in <head>; CSP allows it
// because it is same-origin, not inline). Sets the `dark` class and
// color-scheme from the stored preference, so there is no flash of the wrong
// theme. Keep the storage key in sync with src/theme.ts.
;(function () {
  var pref = 'system'
  try {
    pref = localStorage.getItem('kourassa-theme') || 'system'
  } catch {
    // storage blocked: fall back to the system preference
  }
  var dark = pref === 'dark' || (pref !== 'light' && window.matchMedia('(prefers-color-scheme: dark)').matches)
  var root = document.documentElement
  root.classList.toggle('dark', dark)
  root.style.colorScheme = dark ? 'dark' : 'light'
})()
