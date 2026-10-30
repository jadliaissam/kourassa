// Runs before first paint (a blocking classic script in <head>; CSP allows it
// because it is same-origin, not inline). Sets the `dark` class and
// color-scheme from the stored preference, and `lang`/`dir` from the locale
// cookie then the browser's languages, so there is no flash of the wrong theme
// or text direction. Keep the storage key and cookie name in sync with
// src/theme.ts and src/i18n/locale.ts.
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

  var lang = ''
  var jar = ''
  try {
    jar = document.cookie
  } catch {
    // cookies blocked: fall back to the browser's languages
  }
  var saved = /(?:^|;\s*)kourassa-locale=(fr|ar)(?:;|$)/.exec(jar)
  if (saved) {
    lang = saved[1]
  } else {
    var langs = navigator.languages && navigator.languages.length > 0 ? navigator.languages : [navigator.language]
    for (var i = 0; i < langs.length && !lang; i++) {
      var primary = String(langs[i]).toLowerCase().split('-')[0]
      if (primary === 'fr' || primary === 'ar') lang = primary
    }
  }
  root.lang = lang || 'fr'
  root.dir = root.lang === 'ar' ? 'rtl' : 'ltr'
})()
