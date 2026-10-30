import { QueryClient } from '@tanstack/react-query'
import { EventRegistry } from './registry'

test('an event patches the cache through its registered type', () => {
  const queryClient = new QueryClient()
  const registry = new EventRegistry()
  queryClient.setQueryData(['count'], 1)
  const off = registry.on('count.bumped', (e, qc) => qc.setQueryData(['count'], (n: number) => n + (e.data as { by: number }).by))
  expect(() => registry.on('count.bumped', () => {})).toThrow()

  registry.apply({ type: 'count.bumped', topic: 'user:1', seq: 1, ts: '', data: { by: 2 } }, queryClient)
  registry.apply({ type: 'other', topic: 'user:1', seq: 2, ts: '' }, queryClient)
  expect(queryClient.getQueryData(['count'])).toBe(3)

  off()
  registry.apply({ type: 'count.bumped', topic: 'user:1', seq: 3, ts: '', data: { by: 2 } }, queryClient)
  expect(queryClient.getQueryData(['count'])).toBe(3)
})

test('refetch groups topics per handler; unclaimed topics invalidate every query once', () => {
  const queryClient = new QueryClient()
  const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
  const registry = new EventRegistry()
  const classes = vi.fn()
  registry.onRefetch('class:', classes)

  registry.refetch(['class:1', 'user:1', 'class:2', 'session:9'], queryClient)
  expect(classes).toHaveBeenCalledExactlyOnceWith(['class:1', 'class:2'], queryClient)
  expect(invalidate).toHaveBeenCalledExactlyOnceWith()

  registry.refetch([], queryClient)
  expect(classes).toHaveBeenCalledOnce()
})
