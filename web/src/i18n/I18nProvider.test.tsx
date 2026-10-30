import { useEffect } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { LanguageToggle } from '../ui/LanguageToggle'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { loadArabicFont } from './arabic-font'
import { I18nProvider } from './I18nProvider'
import { useI18n } from './i18n-context'
import { LOCALE_COOKIE, readLocaleCookie } from './locale'
import { dictionaries } from './messages'

vi.mock('./arabic-font', () => ({ loadArabicFont: vi.fn() }))

const LABELS = { group: 'Langue', fr: 'Français', ar: 'العربية' }

function Probe() {
  const { locale, dir, t } = useI18n()
  return (
    <p data-testid="probe">
      {locale}|{dir}|{t('theme.dark')}
    </p>
  )
}

function clearCookie() {
  document.cookie = `${LOCALE_COOKIE}=; Max-Age=0; Path=/`
}

function setLanguages(languages: string[]) {
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages)
}

beforeEach(() => {
  vi.mocked(loadArabicFont).mockClear()
  clearCookie()
  document.documentElement.removeAttribute('lang')
  document.documentElement.removeAttribute('dir')
})

describe('initial locale', () => {
  test('is French when nothing is saved and the browser speaks something else', () => {
    setLanguages(['en-US'])
    render(<I18nProvider><Probe /></I18nProvider>)
    expect(screen.getByTestId('probe')).toHaveTextContent(`fr|ltr|${dictionaries.fr['theme.dark']}`)
    expect(document.documentElement).toHaveAttribute('lang', 'fr')
    expect(document.documentElement).toHaveAttribute('dir', 'ltr')
  })

  test('follows the browser language when no cookie is saved', () => {
    setLanguages(['en-US', 'ar-MA'])
    render(<I18nProvider><Probe /></I18nProvider>)
    expect(screen.getByTestId('probe')).toHaveTextContent(`ar|rtl|${dictionaries.ar['theme.dark']}`)
    expect(document.documentElement).toHaveAttribute('lang', 'ar')
    expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  })

  test('the saved cookie wins over the browser language', () => {
    setLanguages(['ar'])
    document.cookie = `${LOCALE_COOKIE}=fr; Path=/`
    render(<I18nProvider><Probe /></I18nProvider>)
    expect(screen.getByTestId('probe')).toHaveTextContent('fr|ltr|')
  })

  test('an unknown cookie value is ignored', () => {
    setLanguages(['ar'])
    document.cookie = `${LOCALE_COOKIE}=de; Path=/`
    render(<I18nProvider><Probe /></I18nProvider>)
    expect(screen.getByTestId('probe')).toHaveTextContent('ar|rtl|')
  })
})

describe('switching', () => {
  test('the toggle changes text, lang, dir and the cookie, and loads the Arabic font only for Arabic', () => {
    setLanguages(['fr-FR'])
    const { container } = render(
      <I18nProvider>
        <Probe />
        <LanguageToggle testId="demo-language" labels={LABELS} />
      </I18nProvider>,
    )
    expect(loadArabicFont).not.toHaveBeenCalled()
    expect(screen.getByTestId('demo-language-fr')).toHaveAttribute('aria-pressed', 'true')

    fireEvent.click(screen.getByTestId('demo-language-ar'))
    expect(screen.getByTestId('probe')).toHaveTextContent(`ar|rtl|${dictionaries.ar['theme.dark']}`)
    expect(document.documentElement).toHaveAttribute('lang', 'ar')
    expect(document.documentElement).toHaveAttribute('dir', 'rtl')
    expect(readLocaleCookie()).toBe('ar')
    expect(screen.getByTestId('demo-language-ar')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('demo-language-fr')).toHaveAttribute('aria-pressed', 'false')
    expect(loadArabicFont).toHaveBeenCalledTimes(1)

    fireEvent.click(screen.getByTestId('demo-language-fr'))
    expect(screen.getByTestId('probe')).toHaveTextContent(`fr|ltr|${dictionaries.fr['theme.dark']}`)
    expect(document.documentElement).toHaveAttribute('dir', 'ltr')
    expect(readLocaleCookie()).toBe('fr')

    expect(screen.getByRole('group', { name: 'Langue' })).toBe(screen.getByTestId('demo-language'))
    expect(screen.getByTestId('demo-language-ar')).toHaveAttribute('lang', 'ar')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('a French session never asks for the Arabic font', () => {
    setLanguages(['fr'])
    render(<I18nProvider><Probe /></I18nProvider>)
    expect(loadArabicFont).not.toHaveBeenCalled()
  })

  test('an Arabic session asks for it at start', () => {
    setLanguages(['ar'])
    render(<I18nProvider><Probe /></I18nProvider>)
    expect(loadArabicFont).toHaveBeenCalledTimes(1)
  })

  test('initialLocale overrides detection', () => {
    setLanguages(['fr'])
    render(<I18nProvider initialLocale="ar"><Probe /></I18nProvider>)
    expect(screen.getByTestId('probe')).toHaveTextContent('ar|rtl|')
  })

  test('setLocale from code re-renders consumers', () => {
    setLanguages(['fr'])
    function Switch() {
      const { setLocale } = useI18n()
      useEffect(() => setLocale('ar'), [setLocale])
      return null
    }
    render(<I18nProvider><Probe /><Switch /></I18nProvider>)
    expect(screen.getByTestId('probe')).toHaveTextContent('ar|rtl|')
  })
})

describe('the cookie', () => {
  test('is Path=/, one year, SameSite=Lax, not HttpOnly, and Secure only on https', () => {
    const writes: string[] = []
    const jar = vi.spyOn(document, 'cookie', 'set').mockImplementation((v) => void writes.push(v))
    setLanguages(['fr'])
    render(<I18nProvider initialLocale="fr"><LanguageToggle testId="demo-language" labels={LABELS} /></I18nProvider>)

    fireEvent.click(screen.getByTestId('demo-language-ar'))
    expect(writes).toEqual([`${LOCALE_COOKIE}=ar; Path=/; Max-Age=31536000; SameSite=Lax`])
    expect(writes[0]).not.toMatch(/HttpOnly/i)

    vi.stubGlobal('location', { ...window.location, protocol: 'https:' })
    fireEvent.click(screen.getByTestId('demo-language-fr'))
    expect(writes[1]).toBe(`${LOCALE_COOKIE}=fr; Path=/; Max-Age=31536000; SameSite=Lax; Secure`)
    jar.mockRestore()
  })

  test('survives a reload: a new provider starts in the saved language', () => {
    setLanguages(['fr'])
    const first = render(<I18nProvider><LanguageToggle testId="demo-language" labels={LABELS} /></I18nProvider>)
    fireEvent.click(screen.getByTestId('demo-language-ar'))
    first.unmount()

    render(<I18nProvider><Probe /></I18nProvider>)
    expect(screen.getByTestId('probe')).toHaveTextContent('ar|rtl|')
  })
})

test('useI18n outside the provider is an error', () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  expect(() => render(<Probe />)).toThrow(/I18nProvider/)
})
