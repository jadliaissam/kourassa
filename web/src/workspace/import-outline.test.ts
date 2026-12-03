import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import { errorLine, parseOutline, ParseError, type ParsedNode } from './import-outline'

// The TS parser mirrors the server's (backend/internal/courses/import.go) and
// runs the shared fixtures, so neither can drift; the LLM prompts' worked
// examples are parsed with it for the same reason.

interface Fixture {
  name: string
  level: 'course' | 'section'
  text: string
  want?: ParsedNode[]
  error?: { code: string; line: number }
}

const fixtures = JSON.parse(readFileSync(resolve(process.cwd(), '../backend/internal/courses/testdata/import_outline.json'), 'utf8')) as Fixture[]

// The fixtures name a body "" or a string; a chapter-less node has no `chapters`.
const shape = (nodes: ParsedNode[]): unknown[] => nodes.map((n) => ({ title: n.title, line: n.line, body: n.body, ...(n.chapters ? { chapters: shape(n.chapters) } : {}) }))

test.each(fixtures)('shared fixture: $name', (f) => {
  if (f.error) {
    try {
      parseOutline(f.text, f.level === 'section')
      throw new Error('expected an error')
    } catch (e) {
      expect(e).toBeInstanceOf(ParseError)
      expect({ code: (e as ParseError).code, line: (e as ParseError).line }).toEqual(f.error)
    }
    return
  }
  expect(shape(parseOutline(f.text, f.level === 'section'))).toEqual(f.want)
})

const prompts = [
  ['fr', 'course', fr['import.prompt.course']],
  ['fr', 'section', fr['import.prompt.section']],
  ['ar', 'course', ar['import.prompt.course']],
  ['ar', 'section', ar['import.prompt.section']],
] as const

describe.each(prompts)('LLM prompt %s, %s level', (_locale, level, prompt) => {
  const fences = [...prompt.matchAll(/```text\n([\s\S]*?)```/g)]
  const example = fences[0]?.[1] ?? ''
  const nodes = () => parseOutline(example, level === 'section')

  test('has one worked example that the server rules parse', () => {
    expect(fences).toHaveLength(1)
    expect(nodes().length).toBeGreaterThan(1)
  })
  test('the example uses the level its prompt describes', () => {
    const all = nodes()
    if (level === 'course') {
      expect(all.some((s) => (s.chapters?.length ?? 0) > 0)).toBe(true)
      expect(example).toMatch(/^## /m)
    } else {
      expect(all.every((c) => c.chapters === undefined)).toBe(true)
      expect(example).not.toMatch(/^## /m)
    }
    expect(all.some((n) => n.body !== '' || (n.chapters ?? []).some((c) => c.body !== ''))).toBe(true)
  })
  test('outside the example, no line starts with a heading mark and nothing is numbered', () => {
    const outside = prompt.replace(/```text\n[\s\S]*?```/, '')
    expect(outside).not.toMatch(/^#/m)
    expect(example).not.toMatch(/^(#+) ?\d+[.)]/m)
  })
})

test('errorLine reads error.line of an API error body', () => {
  expect(errorLine({ body: { error: { code: 'invalid_title', line: 3 } } })).toBe(3)
  expect(errorLine({ body: { error: { code: 'too_many' } } })).toBeNull()
  expect(errorLine(new Error('x'))).toBeNull()
})
