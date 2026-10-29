import { expectNoDuplicateTestIds } from './testids'

function html(markup: string) {
  const div = document.createElement('div')
  div.innerHTML = markup
  return div
}

test('passes when every data-testid is unique', () => {
  expectNoDuplicateTestIds(html('<p data-testid="a"></p><p data-testid="b"><i data-testid="c"></i></p>'))
})

test('fails on a duplicate data-testid', () => {
  expect(() => expectNoDuplicateTestIds(html('<p data-testid="a"></p><i data-testid="a"></i>'))).toThrow(/a \(x2\)/)
})
