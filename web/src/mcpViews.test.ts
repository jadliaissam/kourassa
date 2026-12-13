// The MCP Apps views live in the Go binary (backend/internal/mcp/views), not
// in the web app; this test runs them in jsdom against a fake host: student
// text is never parsed as markup, and the attendance sheet saves through the
// host's bridge (tools/call attendance_mark), confirming only on a real click.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

const DIR = join(process.cwd(), '..', 'backend', 'internal', 'mcp', 'views')
const read = (f: string) => readFileSync(join(DIR, f), 'utf8')

// The same assembly as views.go's buildView.
function build(name: string): string {
  const parts: Record<string, string> = {
    '{{TITLE}}': name,
    '{{NAME}}': name,
    '{{STYLE}}': read('base.css'),
    '{{BRIDGE}}': read('bridge.js'),
    '{{SCRIPT}}': read(`${name}.js`),
  }
  return read('shell.html').replace(/\{\{[A-Z]+\}\}/g, (k) => parts[k] ?? k)
}

type Msg = { jsonrpc: string; id?: number; method?: string; params?: Record<string, unknown> }

// mount runs a view in this document with a fake host as window.parent.
function mount(name: string) {
  const doc = new DOMParser().parseFromString(build(name), 'text/html')
  const main = doc.querySelector('main')
  const script = doc.querySelector('script')?.textContent ?? ''
  document.body.replaceChildren(document.importNode(main as HTMLElement, true))
  const sent: Msg[] = []
  const host = { postMessage: (m: Msg) => void sent.push(structuredClone(m)) }
  let listener: ((e: { source: unknown; data: unknown }) => void) | null = null
  const win = new Proxy(window, {
    get(target, key) {
      if (key === 'parent') return host
      if (key === 'addEventListener')
        return (type: string, fn: typeof listener) => {
          if (type === 'message') listener = fn
        }
      const v = Reflect.get(target, key) as unknown
      return typeof v === 'function' ? (v as (...a: unknown[]) => unknown).bind(target) : v
    },
  })
  new Function('window', script)(win)
  const deliver = (data: unknown, source: unknown = host) => listener?.({ source, data })
  const answer = (id: number | undefined, result: unknown) => deliver({ jsonrpc: '2.0', id, result })
  // The handshake: ui/initialize answered, then the tool's input and result.
  const init = sent.find((m) => m.method === 'ui/initialize')
  return { sent, deliver, answer, init }
}

const flush = () => new Promise((r) => setTimeout(r, 0))
const EVIL = '<img src=x onerror="window.pwned=1"><script>window.pwned=1</script>Ali'

async function start(name: string, args: Record<string, unknown>, result: unknown) {
  const v = mount(name)
  expect(v.init?.params).toMatchObject({ protocolVersion: '2026-01-26', appCapabilities: {} })
  v.answer(v.init?.id, { protocolVersion: '2026-01-26', hostCapabilities: {}, hostInfo: { name: 'test', version: '1' }, hostContext: { theme: 'dark' } })
  await flush()
  expect(v.sent.some((m) => m.method === 'ui/notifications/initialized')).toBe(true)
  v.deliver({ jsonrpc: '2.0', method: 'ui/notifications/tool-input', params: { arguments: args } })
  v.deliver({ jsonrpc: '2.0', method: 'ui/notifications/tool-result', params: result })
  await flush()
  return v
}

const ok = (structuredContent: unknown) => ({ content: [{ type: 'text', text: 'ok' }], structuredContent, isError: false })

function expectInert() {
  expect(document.querySelector('img')).toBeNull()
  expect(document.querySelector('main script')).toBeNull()
  expect((window as unknown as { pwned?: number }).pwned).toBeUndefined()
  const marked = [...document.querySelectorAll('bdi.student[data-untrusted]')]
  expect(marked.some((e) => e.textContent === EVIL)).toBe(true)
}

describe('MCP Apps views', () => {
  it('render a malicious student name as marked text in the gradebook', async () => {
    await start('gradebook', { class_id: 'c1' }, ok({
      columns: [{ id: 'k1', title: 'Devoir 1', max_points: 20, state: 'open' }],
      students: [{ member_id: 'm1', untrusted_name: EVIL, cells: [{ status: 'graded', value: 12.5 }], final_rounded: 12.5 }],
    }))
    expectInert()
    expect(document.body.textContent).toContain('12,5')
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
  })

  it('render a malicious name and the quiz without answers', async () => {
    await start('quiz', {}, ok({
      quiz: { title: '<b>Quiz</b>', state: 'draft', items: [{ question_id: 'q1', kind: 'single', excerpt: '<i>Q?</i>', points: 2, position: 1 }],
        pools: [], extensions: [{ member_id: 'm1', untrusted_name: EVIL, minutes: 10 }] },
    }))
    expectInert()
    expect(document.querySelector('b, i')).toBeNull()
    expect(document.body.textContent).toContain('<i>Q?</i>')
  })

  it('ignores messages from another frame', async () => {
    const v = mount('gradebook')
    v.answer(v.init?.id, { hostContext: {} })
    await flush()
    v.deliver({ jsonrpc: '2.0', method: 'ui/notifications/tool-result', params: ok({ columns: [], students: [{ untrusted_name: 'X', cells: [] }] }) }, {})
    await flush()
    expect(document.body.textContent).not.toContain('Carnet de notes')
  })

  it('saves the attendance sheet through attendance_mark, and confirms only on a real click', async () => {
    const v = await start('attendance', { class_id: 'c1', session_id: 's1' }, ok({
      session: { id: 's1', status: 'open', group_name: 'TD1' },
      records: [{ member_id: 'm1', untrusted_name: EVIL, status: 'present' }, { member_id: 'm2', untrusted_name: 'Badr', status: 'not_marked' }],
      flags: [],
    }))
    expectInert()
    const absent = document.querySelector<HTMLInputElement>('input[name="r0"][value="absent"]')
    absent?.click()
    const save = document.querySelector<HTMLButtonElement>('[data-testid="save"]')
    expect(save?.disabled).toBe(false)
    save?.click()
    const call = v.sent.find((m) => m.method === 'tools/call')
    expect(call).toMatchObject({
      jsonrpc: '2.0',
      params: { name: 'attendance_mark', arguments: { class_id: 'c1', session_id: 's1', records: [{ member_id: 'm1', status: 'absent' }] } },
    })
    expect(typeof call?.id).toBe('number')

    // An older protocol's confirmation_required: the preview and a button;
    // a scripted click (not trusted) sends nothing.
    const err = { error: { code: 'confirmation_required', message: 'confirm', preview: 'Modifier 1 présence.',
      details: { untrusted_name: EVIL }, confirmation_token: 'kc_secret', expires_at: '2026-12-13T10:00:00Z' } }
    v.answer(call?.id, { content: [{ type: 'text', text: JSON.stringify(err) }], isError: true })
    await flush()
    expect(document.body.textContent).toContain('Modifier 1 présence.')
    expect(document.body.textContent).not.toContain('kc_secret')
    const before = v.sent.length
    document.querySelector<HTMLButtonElement>('[data-testid="confirm"]')?.click()
    await flush()
    expect(v.sent.length).toBe(before)
    expect(document.querySelector('img')).toBeNull()
  })

  it('shows no confirm button without a confirmation token', async () => {
    await start('confirm', { class_id: 'c1' }, { content: [{ type: 'text', text: JSON.stringify({ error: { code: 'confirmation_required', preview: 'Archiver ?' } }) }], isError: true })
    expect(document.body.textContent).toContain('Archiver ?')
    expect(document.querySelector('[data-testid="confirm"]')).toBeNull()
  })

  it('shows the confirm button for a token, with the tool from the result', async () => {
    await start('confirm', { class_id: 'c1' }, {
      content: [{ type: 'text', text: JSON.stringify({ error: { code: 'confirmation_required', preview: 'Archiver ?', confirmation_token: 'kc_x' } }) }],
      isError: true, _meta: { 'kourassa/tool': 'class_archive' },
    })
    expect(document.querySelector('[data-testid="confirm"]')).not.toBeNull()
  })

  it('shows a pending form (input_required) and an unknown outcome, not a count', async () => {
    const sheet = ok({ session: { id: 's1', status: 'open' }, records: [{ member_id: 'm1', untrusted_name: 'Ali', status: 'present' }], flags: [] })
    const status = () => document.querySelector('[role="status"]')?.textContent ?? ''
    const v = await start('attendance', { class_id: 'c1', session_id: 's1' }, sheet)
    const mark = () => {
      document.querySelector<HTMLInputElement>('input[name="r0"][value="absent"]')?.click()
      document.querySelector<HTMLButtonElement>('[data-testid="save"]')?.click()
      return v.sent.filter((m) => m.method === 'tools/call').at(-1)
    }
    v.answer(mark()?.id, { resultType: 'input_required', inputRequests: {}, requestState: 'st' })
    await flush()
    expect(status()).toBe('Confirmez dans le formulaire de votre assistant.')
    expect(document.body.textContent).not.toContain('Refusé')
    // A success without structured content: sent, outcome unknown.
    v.answer(mark()?.id, { content: [{ type: 'text', text: 'ok' }], isError: false })
    await flush()
    expect(status()).toBe('Enregistrement envoyé.')
    expect(document.body.textContent).not.toContain('présence(s) enregistrée(s)')
  })

  it('shows the pending form on the confirmation card', async () => {
    await start('confirm', { class_id: 'c1' }, { resultType: 'input_required', inputRequests: {}, requestState: 'st' })
    expect(document.body.textContent).toContain('Confirmez dans le formulaire de votre assistant.')
    expect(document.body.textContent).not.toContain('Action refusée')
  })

  it('takes the ids from the result when the tool input never arrived', async () => {
    const v = mount('attendance')
    v.answer(v.init?.id, { hostContext: {} })
    await flush()
    v.deliver({ jsonrpc: '2.0', method: 'ui/notifications/tool-result', params: ok({
      session: { id: 's9', class_id: 'c9', status: 'open' }, records: [{ member_id: 'm1', untrusted_name: 'Ali', status: 'present' }], flags: [] }) })
    await flush()
    document.querySelector<HTMLInputElement>('input[name="r0"][value="absent"]')?.click()
    document.querySelector<HTMLButtonElement>('[data-testid="save"]')?.click()
    expect(v.sent.find((m) => m.method === 'tools/call')).toMatchObject({
      params: { name: 'attendance_mark', arguments: { class_id: 'c9', session_id: 's9' } },
    })
  })
})
