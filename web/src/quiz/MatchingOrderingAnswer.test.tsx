// The answer components of matching and ordering (M10-T02b): native selects
// and up / down buttons, usable from the keyboard alone and announced.
import { fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { expect, test, vi } from 'vitest'
import { answered } from '../auth/student-quizzes-api'
import { keptNeighbours, orderingPairs } from '../workspace/questions-api'
import { I18nProvider } from '../i18n/I18nProvider'
import MatchingAnswer from './MatchingAnswer'
import OrderingAnswer from './OrderingAnswer'

const PREMISES = [
  { id: 'p1', text: 'Rabat' },
  { id: 'p2', text: 'Fès' },
]
const RESPONSES = [
  { id: 'r1', text: 'Maroc' },
  { id: 'r2', text: 'Université' },
  { id: 'r3', text: 'Tunisie' },
]

test('matching: one native select per premise, "—" first, a used response marked and still selectable, null when cleared', () => {
  const onChange = vi.fn()
  const { rerender } = render(
    <I18nProvider initialLocale="fr">
      <MatchingAnswer testId="answer-match" premises={PREMISES} responses={RESPONSES} value={{ p1: 'r1' }} onChange={onChange} />
    </I18nProvider>,
  )
  const first = screen.getByTestId('answer-match-0-select') as HTMLSelectElement
  const second = screen.getByTestId('answer-match-1-select') as HTMLSelectElement
  expect(first.tagName).toBe('SELECT')
  expect(first).toHaveAttribute('dir', 'auto')
  expect(first.value).toBe('r1')
  expect(second.value).toBe('')
  // The label is the premise: a screen reader reads it with the select.
  expect(screen.getByLabelText('Fès')).toBe(second)
  expect([...second.options].map((o) => o.textContent)).toEqual(['—', 'Maroc (déjà utilisée)', 'Université', 'Tunisie'])
  expect(screen.getByTestId('answer-match-1-option-r1')).toBeEnabled()
  // Choosing the used response is allowed; the other premise keeps its own.
  fireEvent.change(second, { target: { value: 'r1' } })
  expect(onChange).toHaveBeenLastCalledWith({ p1: 'r1', p2: 'r1' })
  fireEvent.change(second, { target: { value: 'r2' } })
  expect(onChange).toHaveBeenLastCalledWith({ p1: 'r1', p2: 'r2' })
  // Clearing the only chosen one gives null, never {}.
  fireEvent.change(first, { target: { value: '' } })
  expect(onChange).toHaveBeenLastCalledWith(null)
  rerender(
    <I18nProvider initialLocale="ar">
      <MatchingAnswer testId="answer-match" premises={PREMISES} responses={RESPONSES} value={{}} onChange={onChange} disabled />
    </I18nProvider>,
  )
  expect(screen.getByTestId('answer-match-0-select')).toBeDisabled()
  expect(screen.getByTestId('answer-match-0-option-r1')).toHaveTextContent('Maroc')
})

const ITEMS = [
  { id: 'a', text: 'Lire' },
  { id: 'b', text: 'Écrire' },
  { id: 'c', text: 'Relire' },
]

function Order({ onChange }: { onChange: (v: string[]) => void }) {
  const [value, setValue] = useState<string[] | undefined>()
  return (
    <I18nProvider initialLocale="fr">
      <OrderingAnswer
        testId="answer-order"
        items={ITEMS}
        value={value}
        onChange={(v) => {
          setValue(v)
          onChange(v)
        }}
      />
    </I18nProvider>
  )
}

test('ordering: nothing saved before the first move; keyboard moves announced politely, focus kept on the moved item', () => {
  const onChange = vi.fn()
  render(<Order onChange={onChange} />)
  const texts = () => [0, 1, 2].map((i) => screen.getByTestId(`answer-order-${i}-text`).textContent)
  expect(texts()).toEqual(['Lire', 'Écrire', 'Relire'])
  expect(onChange).not.toHaveBeenCalled()
  expect(screen.getByTestId('answer-order-status')).toHaveTextContent('Pas encore classé')
  expect(screen.getByTestId('answer-order-0-up')).toBeDisabled()
  expect(screen.getByTestId('answer-order-2-down')).toBeDisabled()
  const live = screen.getByTestId('answer-order-live')
  expect(live).toHaveAttribute('aria-live', 'polite')
  expect(live).toHaveTextContent('')

  // A button is a button: Enter or Space on it clicks it (jsdom: click).
  screen.getByTestId('answer-order-0-down').focus()
  fireEvent.click(screen.getByTestId('answer-order-0-down'))
  expect(onChange).toHaveBeenLastCalledWith(['b', 'a', 'c'])
  expect(texts()).toEqual(['Écrire', 'Lire', 'Relire'])
  expect(live).toHaveTextContent('« Lire » est maintenant en position 2 sur 3.')
  expect(screen.getByTestId('answer-order-status')).toHaveTextContent('enregistré')
  // The focus follows the moved item.
  expect(screen.getByTestId('answer-order-1-down')).toHaveFocus()
  fireEvent.click(screen.getByTestId('answer-order-1-down'))
  expect(onChange).toHaveBeenLastCalledWith(['b', 'c', 'a'])
  // At the end the down button is disabled, the focus goes to the up one of the same item.
  expect(screen.getByTestId('answer-order-2-up')).toHaveFocus()
  expect(screen.getByTestId('answer-order-2-up')).toHaveAttribute('aria-label', 'Monter « Lire » (position 3 sur 3)')
})

test('answered(): matching needs every premise, ordering a full permutation', () => {
  const m = { kind: 'matching' as const, premises: PREMISES }
  expect(answered({ p1: 'r1' }, m)).toBe(false)
  expect(answered({ p1: 'r1', p2: 'r2' }, m)).toBe(true)
  const o = { kind: 'ordering' as const, items: ITEMS }
  expect(answered(['a', 'b'], o)).toBe(false)
  expect(answered(['c', 'a', 'b'], o)).toBe(true)
  expect(answered(undefined, o)).toBe(false)
})

test('keptNeighbours marks the neighbouring pairs the scoring counts: the last of five moved to the front keeps 3 of 4', () => {
  const right = ['a', 'b', 'c', 'd', 'e']
  const given = ['e', 'a', 'b', 'c', 'd']
  // The first item has no mark; a, b, c, d each follow the one before in the right order, except a after e.
  expect(keptNeighbours(given, right)).toEqual([null, false, true, true, true])
  const kept = keptNeighbours(given, right).filter((k) => k === true).length
  expect(kept).toBe(orderingPairs(given, right).right)
  expect(orderingPairs(given, right)).toEqual({ right: 3, total: 4 })
  // A reversed order keeps none; the right order keeps all.
  expect(keptNeighbours([...right].reverse(), right).filter((k) => k === true)).toHaveLength(0)
  expect(keptNeighbours(right, right)).toEqual([null, true, true, true, true])
})
