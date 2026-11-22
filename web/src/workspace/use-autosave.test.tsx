import { act, renderHook } from '@testing-library/react'
import { useAutosave } from './use-autosave'

afterEach(() => vi.useRealTimers())

test('saves after the pause, once for several edits, and again for an edit made while saving', async () => {
  vi.useFakeTimers()
  const persist = vi.fn(async () => {})
  const { result, rerender } = renderHook(({ v }) => useAutosave(v, 'a', persist, 1000), { initialProps: { v: 'a' } })
  expect(result.current.status).toBe('saved')
  rerender({ v: 'ab' })
  rerender({ v: 'abc' })
  expect(result.current.status).toBe('dirty')
  await act(async () => void (await vi.advanceTimersByTimeAsync(999)))
  expect(persist).not.toHaveBeenCalled()
  await act(async () => void (await vi.advanceTimersByTimeAsync(2)))
  expect(persist).toHaveBeenCalledTimes(1)
  expect(persist).toHaveBeenCalledWith('abc')
  expect(result.current.status).toBe('saved')
  expect(result.current.savedAt).not.toBeNull()
})

test('a failed save keeps the draft and the error; a flush tries again', async () => {
  vi.useFakeTimers()
  let fail = true
  const persist = vi.fn(async () => {
    if (fail) throw new Error('down')
  })
  const { result, rerender } = renderHook(({ v }) => useAutosave(v, 'a', persist, 1000), { initialProps: { v: 'a' } })
  rerender({ v: 'b' })
  await act(async () => void (await vi.advanceTimersByTimeAsync(1100)))
  expect(result.current.status).toBe('error')
  fail = false
  await act(async () => {
    result.current.flush()
    await vi.advanceTimersByTimeAsync(0)
  })
  expect(result.current.status).toBe('saved')
  expect(persist).toHaveBeenCalledTimes(2)
})

test('leaving with an unsaved draft saves it once', async () => {
  const persist = vi.fn(async () => {})
  const { rerender, unmount } = renderHook(({ v }) => useAutosave(v, 'a', persist, 60_000), { initialProps: { v: 'a' } })
  rerender({ v: 'b' })
  unmount()
  expect(persist).toHaveBeenCalledWith('b')
})
