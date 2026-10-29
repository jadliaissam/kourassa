import { RuleTester } from 'eslint'
import tseslint from 'typescript-eslint'
import rule from './require-testid.js'

const tester = new RuleTester({
  languageOptions: {
    parser: tseslint.parser,
    parserOptions: { ecmaFeatures: { jsx: true } },
  },
})

const err = (messageId) => ({ messageId })

tester.run('require-testid', rule, {
  valid: [
    { code: '<div data-testid="shell-page" />' },
    { code: '<div data-testid={"shell-page"}><span data-testid="shell-title" /></div>' },
    { code: '<div data-testid={`roster-row-${id}`} />' },
    { code: '<li data-testid={id} />' },
    // Components are exempt (the ui/ kit takes a required testId prop).
    { code: '<Button onClick={go} />' },
    { code: '<motion.div />' },
    { code: '<Link to="/" data-testid="nav-home">home</Link>' },
    { code: '<Link to="/">home</Link>', options: [{ components: [] }] },
    { code: '<><Foo /></>' },
    // The same dynamic expression may repeat; only literals are tracked.
    { code: '<ul data-testid="list">{a.map((x) => <li key={x} data-testid={`list-item-${x}`} />)}</ul>' },
    // Uniqueness is per file: two files may use the same id.
    { code: 'const A = () => <p data-testid="a-title" />', filename: 'a.tsx' },
    { code: 'const B = () => <p data-testid="a-title" />', filename: 'b.tsx' },
    { code: '<svg data-testid="logo"><path data-testid="logo-path" d="M0 0" /></svg>' },
  ],
  invalid: [
    { code: '<Link to="/">home</Link>', errors: [err('missing')] },
    { code: '<NavLink to="/" />', options: [{ components: ['NavLink'] }], errors: [err('missing')] },
    { code: '<div />', errors: [err('missing')] },
    { code: '<div className="x"><span>hi</span></div>', errors: [err('missing'), err('missing')] },
    { code: '<Foo><a href="/">x</a></Foo>', errors: [err('missing')] },
    // A spread may or may not carry the id; it must be explicit.
    { code: '<button {...props} />', errors: [err('missing')] },
    { code: '<div data-testid />', errors: [err('empty')] },
    { code: '<div data-testid="" />', errors: [err('empty')] },
    { code: '<div data-testid="shellPage" />', errors: [err('format')] },
    { code: '<div data-testid="shell_page" />', errors: [err('format')] },
    { code: '<div data-testid="shell--page" />', errors: [err('format')] },
    { code: '<div data-testid="-shell" />', errors: [err('format')] },
    {
      code: '<div data-testid="shell-page"><span data-testid="shell-page" /></div>',
      errors: [{ messageId: 'duplicate', data: { value: 'shell-page' } }],
    },
    {
      code: 'const A = () => <p data-testid="x" />\nconst B = () => <p data-testid={"x"} />',
      errors: [err('duplicate')],
    },
    { code: '<Card data-testid="x"><i data-testid={`x`} /></Card>', errors: [err('duplicate')] },
  ],
})
