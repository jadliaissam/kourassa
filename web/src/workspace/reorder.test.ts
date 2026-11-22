import { dropId, moveId } from './reorder'

test('moveId moves one place, and nothing at an edge', () => {
  expect(moveId(['a', 'b', 'c'], 'b', -1)).toEqual(['b', 'a', 'c'])
  expect(moveId(['a', 'b', 'c'], 'b', 1)).toEqual(['a', 'c', 'b'])
  expect(moveId(['a', 'b', 'c'], 'a', -1)).toBeNull()
  expect(moveId(['a', 'b', 'c'], 'c', 1)).toBeNull()
  expect(moveId(['a'], 'x', 1)).toBeNull()
})

test('dropId puts a row before or behind the target; no change is null', () => {
  expect(dropId(['a', 'b', 'c'], 'c', 'a', false)).toEqual(['c', 'a', 'b'])
  expect(dropId(['a', 'b', 'c'], 'a', 'c', true)).toEqual(['b', 'c', 'a'])
  expect(dropId(['a', 'b', 'c'], 'a', 'b', false)).toBeNull()
  expect(dropId(['a', 'b', 'c'], 'b', 'a', true)).toBeNull()
  expect(dropId(['a', 'b'], 'a', 'a', true)).toBeNull()
})
