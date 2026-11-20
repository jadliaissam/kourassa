// The cloze answer component (M10-T03b): fields placed after the Markdown
// sanitizer, in text nodes only; native controls; typing that keeps its caret.
import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { expect, test, vi } from 'vitest'
import { answered } from '../auth/student-quizzes-api'
import { I18nProvider } from '../i18n/I18nProvider'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import ClozeAnswer, { type ClozeBlankView } from './ClozeAnswer'

const BLANKS: ClozeBlankView[] = [
  { kind: 'text' },
  {
    kind: 'list',
    options: [
      { id: 'o1', text: 'Fès' },
      { id: 'o2', text: 'Rabat' },
      { id: 'o3', text: 'Tanger' },
    ],
  },
]

function renderCloze(props: Partial<Parameters<typeof ClozeAnswer>[0]> = {}, locale: 'fr' | 'ar' = 'fr') {
  return render(
    <I18nProvider initialLocale={locale}>
      <ClozeAnswer testId="cz" prompt={'La capitale est {{1}} (ou {{2}}).'} blanks={BLANKS} value={[]} onChange={() => {}} {...props} />
    </I18nProvider>,
  )
}

test('a text field and a native select stand where the markers were, each labelled, 44 px high, with dir="auto"', async () => {
  const { container } = renderCloze({ value: ['Rabat', 'o2'] })
  const text = await screen.findByTestId('cz-text')
  const input = (await screen.findByTestId('cz-1')) as HTMLInputElement
  const select = screen.getByTestId('cz-2') as HTMLSelectElement
  // The marker's own text is gone: a field stands in its place.
  expect(text).toHaveTextContent(/^La capitale est \(ou .*\)\.$/)
  expect(text).not.toHaveTextContent('{{')
  expect(text).toContainElement(input)
  expect(text).toContainElement(select)
  expect(input.tagName).toBe('INPUT')
  expect(input).toHaveAttribute('dir', 'auto')
  expect(input).toHaveAttribute('inputmode', 'text')
  expect(input).toHaveAttribute('maxlength', '200')
  expect(input).toHaveAccessibleName('Trou 1')
  expect(input.className).toContain('min-h-11')
  expect(input).toHaveValue('Rabat')
  expect(select).toHaveAccessibleName('Trou 2')
  expect(select).toHaveAttribute('dir', 'auto')
  expect(select.className).toContain('min-h-11')
  expect([...select.options].map((o) => o.textContent)).toEqual(['—', 'Fès', 'Rabat', 'Tanger'])
  expect(select.value).toBe('o2')
  // Nothing below the text: both blanks are in it.
  expect(screen.queryByTestId('cz-extra')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

function Stateful({ onSave }: { onSave: (v: string[] | null) => void }) {
  const [value, setValue] = useState<string[]>([])
  return (
    <I18nProvider initialLocale="fr">
      <ClozeAnswer
        testId="cz"
        prompt={'{{1}} et {{2}}'}
        blanks={BLANKS}
        value={value}
        onChange={(v) => {
          onSave(v)
          setValue(v ?? [])
        }}
      />
    </I18nProvider>
  )
}

test('typing keeps the field (and its focus) between keystrokes; an answer is one string per blank; all empty is null', async () => {
  const onSave = vi.fn()
  render(<Stateful onSave={onSave} />)
  const input = (await screen.findByTestId('cz-1')) as HTMLInputElement
  input.focus()
  fireEvent.change(input, { target: { value: 'Ra' } })
  expect(onSave).toHaveBeenLastCalledWith(['Ra', ''])
  // The same element, still focused, with its text: the prompt's DOM was not rebuilt.
  expect(screen.getByTestId('cz-1')).toBe(input)
  expect(input).toHaveFocus()
  fireEvent.change(input, { target: { value: 'Rabat' } })
  fireEvent.change(screen.getByTestId('cz-2'), { target: { value: 'o3' } })
  expect(onSave).toHaveBeenLastCalledWith(['Rabat', 'o3'])
  fireEvent.change(screen.getByTestId('cz-2'), { target: { value: '' } })
  expect(onSave).toHaveBeenLastCalledWith(['Rabat', ''])
  fireEvent.change(input, { target: { value: '   ' } })
  expect(onSave).toHaveBeenLastCalledWith(null)
})

test('an Arabic answer is typed in a dir="auto" field and kept as typed', async () => {
  const onSave = vi.fn()
  render(<Stateful onSave={onSave} />)
  const input = await screen.findByTestId('cz-1')
  fireEvent.change(input, { target: { value: 'الرِّباط' } })
  expect(onSave).toHaveBeenLastCalledWith(['الرِّباط', ''])
  expect(input).toHaveValue('الرِّباط')
})

test('a marker in code, a link, an image alt or escaped text stays text; the blank it names is answered below the text', async () => {
  const prompt = ['Dans `{{1}}`.', '', '```', 'x = {{2}}', '```', '', '[lien {{3}}](https://x.y) ![{{4}}](https://x.y/i.png) \\{\\{9}} {{5}}'].join('\n')
  const blanks: ClozeBlankView[] = Array.from({ length: 5 }, () => ({ kind: 'text' }))
  const { container } = render(
    <I18nProvider initialLocale="fr">
      <ClozeAnswer testId="cz" prompt={prompt} blanks={blanks} value={[]} onChange={() => {}} />
    </I18nProvider>,
  )
  const text = await screen.findByTestId('cz-text')
  // Only the marker of a plain text node took its field.
  expect(text.querySelectorAll('input')).toHaveLength(1)
  expect(screen.getByTestId('cz-slot-5')).toContainElement(screen.getByTestId('cz-5'))
  expect(text.querySelector('code')).toHaveTextContent('{{1}}')
  expect(text.querySelector('pre')).toHaveTextContent('x = {{2}}')
  expect(text.querySelector('a')).toHaveTextContent('lien {{3}}')
  // An escaped marker is text, shown as Markdown reads it (no backslash), never a field.
  expect(text).toHaveTextContent('{{9}}')
  expect(text).not.toHaveTextContent('\\')
  expect(screen.queryByTestId('cz-slot-9')).not.toBeInTheDocument()
  // The blanks without a place in the text are answered below it, so none is lost.
  const extra = screen.getByTestId('cz-extra-list')
  for (const n of [1, 2, 3, 4]) expect(extra).toContainElement(screen.getByTestId(`cz-${n}`))
  expect(extra).not.toContainElement(screen.getByTestId('cz-5'))
  expect(container.querySelectorAll('[data-testid^="cz-extra-"][data-testid$="-label"]')).toHaveLength(4)
})

test("a marker in a link's title reads as written, not as a private-use character", async () => {
  const blanks: ClozeBlankView[] = [{ kind: 'text' }]
  render(
    <I18nProvider initialLocale="fr">
      <ClozeAnswer testId="cz" prompt={'[lien](https://x.y "voir {{1}}")'} blanks={blanks} value={[]} onChange={() => {}} />
    </I18nProvider>,
  )
  const text = await screen.findByTestId('cz-text')
  expect(text.querySelector('a')).toHaveAttribute('title', 'voir {{1}}')
})

test('a lone fullwidth sign or Arabic presentation form between two blanks is text, not a marker', async () => {
  const blanks: ClozeBlankView[] = Array.from({ length: 4 }, () => ({ kind: 'text' }))
  render(
    <I18nProvider initialLocale="fr">
      <ClozeAnswer testId="cz" prompt={'{{1}}\uff0c{{2}} {{3}}\ufeed{{4}}'} blanks={blanks} value={[]} onChange={() => {}} />
    </I18nProvider>,
  )
  const text = await screen.findByTestId('cz-text')
  expect(text.querySelectorAll('input')).toHaveLength(4)
  expect(text).toHaveTextContent('\uff0c')
  expect(text).toHaveTextContent('\ufeed')
  expect(text).not.toHaveTextContent('{{')
})

test('a hostile prompt or option shows as text, never as markup', async () => {
  const blanks: ClozeBlankView[] = [{ kind: 'list', options: [{ id: 'x', text: '<img src=x onerror="alert(1)">' }, { id: 'y', text: '"><b>gras</b>' }] }]
  renderCloze({ prompt: '<script>alert(1)</script> {{1}} <img src=x onerror=alert(2)>', blanks, value: ['x'] })
  const text = await screen.findByTestId('cz-text')
  expect(text.querySelector('script, img, b')).toBeNull()
  expect(text).toHaveTextContent('<script>alert(1)</script>')
  expect(screen.getByTestId('cz-1')).toHaveValue('x')
  expect((screen.getByTestId('cz-1-option-x') as HTMLOptionElement).textContent).toBe('<img src=x onerror="alert(1)">')
  expect(screen.getByTestId('cz-1').querySelector('img, b')).toBeNull()
})

test('a repeated marker is text after its first field; a marker beyond the blanks is text; an unknown option id shows as empty', async () => {
  renderCloze({ prompt: '{{1}} {{1}} {{9}} {{2}}', value: ['', 'inconnu'] })
  const text = await screen.findByTestId('cz-text')
  expect(text.querySelectorAll('input, select')).toHaveLength(2)
  expect(text).toHaveTextContent('{{1}} {{9}}')
  expect(screen.getByTestId('cz-2')).toHaveValue('')
})

test('disabled, in Arabic: both controls are disabled and read in Arabic', async () => {
  renderCloze({ disabled: true, value: [] }, 'ar')
  expect(await screen.findByTestId('cz-1')).toBeDisabled()
  expect(screen.getByTestId('cz-2')).toBeDisabled()
  expect(screen.getByTestId('cz-1')).toHaveAccessibleName('الفراغ 1')
  expect(screen.getByTestId('cz-hint')).toHaveTextContent('اكتب جوابك')
})

test('keyboard: the controls are tabbable in the order of the text', async () => {
  renderCloze()
  const input = await screen.findByTestId('cz-1')
  const select = screen.getByTestId('cz-2')
  const order = [...document.querySelectorAll('input, select')]
  expect(order).toEqual([input, select])
  for (const el of order) expect((el as HTMLElement).tabIndex).toBe(0)
})

test('answered: a cloze counts once every blank has an answer, as the word bag does', () => {
  const q = { kind: 'cloze' as const, cloze: BLANKS }
  expect(answered(undefined, q)).toBe(false)
  expect(answered(['Rabat', ''], q)).toBe(false)
  expect(answered(['  ', 'o2'], q)).toBe(false)
  expect(answered(['Rabat', 'o2'], q)).toBe(true)
  expect(answered('Rabat', q)).toBe(false)
  expect(answered({ a: 'b' }, q)).toBe(false)
})
