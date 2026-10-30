// The Arabic font must only be registered for an Arabic session.

class FakeFontFace {
  static created: FakeFontFace[] = []
  family: string
  source: string
  descriptors: FontFaceDescriptors
  constructor(family: string, source: string, descriptors: FontFaceDescriptors) {
    this.family = family
    this.source = source
    this.descriptors = descriptors
    FakeFontFace.created.push(this)
  }
}

const added: FakeFontFace[] = []

beforeEach(() => {
  FakeFontFace.created = []
  added.length = 0
  vi.stubGlobal('FontFace', FakeFontFace)
  Object.defineProperty(document, 'fonts', { configurable: true, value: { add: (f: FakeFontFace) => added.push(f) } })
  vi.resetModules()
})

afterEach(() => {
  Reflect.deleteProperty(document, 'fonts')
})

test('nothing is created until loadArabicFont runs', async () => {
  await import('./arabic-font')
  expect(FakeFontFace.created).toEqual([])
})

test('registers the self-hosted faces once, for Arabic script only', async () => {
  const { loadArabicFont, ARABIC_FAMILY } = await import('./arabic-font')
  loadArabicFont()
  loadArabicFont()

  expect(FakeFontFace.created).toHaveLength(1)
  expect(FakeFontFace.created[0]!.descriptors.weight).toBe('400 700')
  expect(added).toEqual(FakeFontFace.created)
  for (const face of FakeFontFace.created) {
    expect(face.family).toBe(ARABIC_FAMILY)
    expect(face.source).toMatch(/^url\(.+\.woff2.*\) format\('woff2'\)$/)
    expect(face.descriptors.unicodeRange).toContain('U+0600-06FF')
    expect(face.descriptors.display).toBe('swap')
  }
})

test('does nothing where the FontFace API is missing', async () => {
  vi.stubGlobal('FontFace', undefined)
  const { loadArabicFont } = await import('./arabic-font')
  expect(() => loadArabicFont()).not.toThrow()
  expect(added).toEqual([])
})
