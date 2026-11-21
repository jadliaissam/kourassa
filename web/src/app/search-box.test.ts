import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { optionId, SEARCH_DEBOUNCE_MS, useDebounced } from './search-box'

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

test('a value is passed on only after it has rested for the delay', () => {
  const { result, rerender } = renderHook(({ v }) => useDebounced(v, SEARCH_DEBOUNCE_MS), { initialProps: { v: 'tri' } })
  expect(result.current).toBe('tri')
  rerender({ v: 'tris' })
  act(() => void vi.advanceTimersByTime(SEARCH_DEBOUNCE_MS - 1))
  expect(result.current).toBe('tri')
  // A new keystroke restarts the wait.
  rerender({ v: 'tris f' })
  act(() => void vi.advanceTimersByTime(SEARCH_DEBOUNCE_MS - 1))
  expect(result.current).toBe('tri')
  act(() => void vi.advanceTimersByTime(1))
  expect(result.current).toBe('tris f')
})

test('the delay is about 200 ms', () => {
  expect(SEARCH_DEBOUNCE_MS).toBe(200)
})

test('the option ids follow the list id', () => {
  expect(optionId('l', 3)).toBe('l-opt-3')
})
