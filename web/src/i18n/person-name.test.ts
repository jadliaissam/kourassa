import { personName } from './person-name'

test('the Arabic interface shows the Arabic name when there is one, else the Latin one', () => {
  expect(personName('ar', 'Amina Benali', 'أمينة بنعلي')).toBe('أمينة بنعلي')
  expect(personName('ar', 'Amina Benali', null)).toBe('Amina Benali')
  expect(personName('ar', 'Amina Benali', '  ')).toBe('Amina Benali')
  expect(personName('ar', 'Amina Benali')).toBe('Amina Benali')
})

test('the French interface always shows the Latin name', () => {
  expect(personName('fr', 'Amina Benali', 'أمينة بنعلي')).toBe('Amina Benali')
})
