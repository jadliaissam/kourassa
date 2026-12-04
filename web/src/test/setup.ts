import '@testing-library/jest-dom/vitest'
import { cleanup, configure } from '@testing-library/react'
import { afterEach } from 'vitest'

// A screen's first find waits for a lazy route chunk and a few requests; on a
// loaded CI runner or machine the 1 s default is too tight (flaky
// `findByTestId` timeouts on the students and chat screens, 2026-12-04); 10 s because the first find of a file that lazy-loads a big screen is slow on CI.
configure({ asyncUtilTimeout: 10_000 })

afterEach(() => {
  cleanup()
  // A test that signs in an account in another language leaves the locale
  // cookie behind; the next test would start in that language and switch
  // (and reconnect its socket, N-T09) on its first account read.
  document.cookie = 'kourassa-locale=; Max-Age=0; Path=/'
})

// jsdom has no scrollTo; the router calls it on navigation.
window.scrollTo = () => {}

// jsdom has no scrollIntoView either; a message link or an anchor scrolls to its target.
// Without a stub the call throws and, depending on timing, takes the screen down.
if (typeof Element.prototype.scrollIntoView !== 'function') Element.prototype.scrollIntoView = () => {}

// jsdom has no <dialog> modal support: emulate open/close. Like browsers, the
// `close` event fires in a later task (not synchronously inside close()).
const dialog = window.HTMLDialogElement.prototype
if (typeof dialog.showModal !== 'function') {
  dialog.showModal = function showModal(this: HTMLDialogElement) {
    this.setAttribute('open', '')
  }
  dialog.close = function close(this: HTMLDialogElement) {
    if (!this.hasAttribute('open')) return
    this.removeAttribute('open')
    setTimeout(() => this.dispatchEvent(new Event('close')), 0)
  }
}

// jsdom has no matchMedia.
if (typeof window.matchMedia !== 'function') {
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    }) as MediaQueryList
}
