// The word bag's blanks are DOM nodes built after the sanitizer (M8-T09): a
// word or a prompt never reaches the page as markup.
import { render, screen } from '@testing-library/react'
import { expect, test } from 'vitest'
import { I18nProvider } from '../i18n/I18nProvider'
import WordBagAnswer from './WordBagAnswer'

test('a hostile word or prompt shows as text; the blanks are buttons with their testids', () => {
  const words = [
    { id: 'w1', text: '<img src=x onerror="alert(1)">' },
    { id: 'w2', text: '"><b>gras</b>' },
  ]
  render(
    <I18nProvider initialLocale="fr">
      <WordBagAnswer testId="wb" prompt={'Un [[1]] et <script>alert(1)</script> [[2]] `[[1]]`'} words={words} value={['w1', '']} onChange={() => {}} />
    </I18nProvider>,
  )
  const text = screen.getByTestId('wb-text')
  expect(text.querySelector('img, script, b')).toBeNull()
  const one = screen.getByTestId('wb-blank-1')
  expect(one.tagName).toBe('BUTTON')
  expect(one).toHaveTextContent('<img src=x onerror="alert(1)">')
  expect(one).toHaveAttribute('data-word', 'w1')
  expect(one).toHaveAttribute('draggable', 'true')
  const two = screen.getByTestId('wb-blank-2')
  expect(two).toHaveAttribute('aria-current', 'true')
  expect(two).toHaveAttribute('draggable', 'false')
  // The raw HTML of the prompt is text; a marker used twice stays text.
  expect(text).toHaveTextContent('<script>alert(1)</script>')
  expect(text).toHaveTextContent('[[1]]')
  expect(text.querySelectorAll('button')).toHaveLength(2)
})
