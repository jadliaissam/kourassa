import { afterEach, vi } from 'vitest'
import { fakeCanvas } from '../test/fakeCanvas'
import { MEDIA_SOURCE_MAX_BYTES, processMedia, type MediaSlot } from './media-image'

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const source = (name = 'photo.jpg', type = 'image/jpeg', size = 8) => new File([new Uint8Array(size)], name, { type })
const refused = (file: File, slot: MediaSlot, code: string) => expect(processMedia(file, slot)).rejects.toMatchObject({ code })

test('SVG, GIF, empty, non-image and over 20 MB sources are refused before any decode', async () => {
  const { decode } = fakeCanvas()
  await refused(source('a.svg', 'image/svg+xml'), 'logo', 'type_not_allowed')
  await refused(source('a.gif', 'image/gif'), 'banner', 'type_not_allowed')
  await refused(source('a.gif', ''), 'logo', 'type_not_allowed')
  await refused(source('a.pdf', 'application/pdf'), 'logo', 'type_not_allowed')
  await refused(source('a.png', 'image/png', 0), 'logo', 'invalid_size')
  const big = source()
  Object.defineProperty(big, 'size', { value: MEDIA_SOURCE_MAX_BYTES + 1 })
  await refused(big, 'logo', 'source_too_large')
  expect(decode).not.toHaveBeenCalled()
  decode.mockRejectedValueOnce(new Error('bad data'))
  await refused(source(), 'logo', 'invalid_image')
})

test('a logo fits inside 512 x 512 without cropping, as WebP', async () => {
  const { source: size, ctx, close } = fakeCanvas()
  Object.assign(size, { width: 1024, height: 512 })
  const out = await processMedia(source(), 'logo')
  expect(out).toMatchObject({ name: 'logo.webp', type: 'image/webp' })
  expect(ctx.drawImage).toHaveBeenCalledWith(expect.anything(), 0, 0, 1024, 512, 0, 0, 512, 256)
  expect(close).toHaveBeenCalled()
  // A small one is not scaled up; under 64 px or too elongated is refused.
  Object.assign(size, { width: 64, height: 100 })
  await processMedia(source(), 'logo')
  expect(ctx.drawImage).toHaveBeenLastCalledWith(expect.anything(), 0, 0, 64, 100, 0, 0, 64, 100)
  Object.assign(size, { width: 63, height: 400 })
  await refused(source(), 'logo', 'media_too_small')
  Object.assign(size, { width: 2000, height: 100 })
  await refused(source(), 'logo', 'image_dimensions')
})

test('without a WebP encoder a logo stays a PNG with its transparency, shrunk until it fits', async () => {
  const { source: size, ctx, encoded } = fakeCanvas({ webp: false, bytes: (w) => (w > 450 ? 600 * 1024 : 100) })
  Object.assign(size, { width: 800, height: 800 })
  const out = await processMedia(source('a.png', 'image/png'), 'logo')
  expect(out).toMatchObject({ name: 'logo.png', type: 'image/png', size: 100 })
  expect(encoded.at(-1)).toMatchObject({ width: 410, height: 410 })
  expect(ctx.fillRect).not.toHaveBeenCalled()
  expect(encoded.some((e) => e.type === 'image/jpeg')).toBe(false)
})

test('a banner is centre-cropped to 3:1, at most 1500 x 500, at least 900 x 300', async () => {
  const { source: size, ctx, encoded } = fakeCanvas()
  Object.assign(size, { width: 3000, height: 1500 })
  expect(await processMedia(source(), 'banner')).toMatchObject({ name: 'banner.webp' })
  expect(ctx.drawImage).toHaveBeenLastCalledWith(expect.anything(), 0, 250, 3000, 1000, 0, 0, 1500, 500)
  Object.assign(size, { width: 2000, height: 400 })
  await processMedia(source(), 'banner')
  expect(ctx.drawImage).toHaveBeenLastCalledWith(expect.anything(), 400, 0, 1200, 400, 0, 0, 1200, 400)
  Object.assign(size, { width: 900, height: 300 })
  await processMedia(source(), 'banner')
  expect(encoded.at(-1)).toMatchObject({ width: 900, height: 300 })
  Object.assign(size, { width: 899, height: 600 })
  await refused(source(), 'banner', 'media_too_small')
  Object.assign(size, { width: 1600, height: 299 })
  await refused(source(), 'banner', 'media_too_small')
})

test('without a WebP encoder a banner is a JPEG on white; a heavy one loses quality, then is refused', async () => {
  const { source: size, ctx, encoded } = fakeCanvas({ webp: false, bytes: (_w, _h, quality) => (quality > 0.6 ? 2 * 1024 * 1024 : 100) })
  Object.assign(size, { width: 1500, height: 500 })
  expect(await processMedia(source(), 'banner')).toMatchObject({ name: 'banner.jpg', type: 'image/jpeg', size: 100 })
  expect(ctx.fillStyle).toBe('white')
  expect(ctx.fillRect).toHaveBeenCalledTimes(1)
  expect(encoded.at(-1)).toMatchObject({ type: 'image/jpeg', quality: 0.55 })
  vi.restoreAllMocks()
  const heavy = fakeCanvas({ bytes: () => 2 * 1024 * 1024 })
  Object.assign(heavy.source, { width: 1500, height: 500 })
  await refused(source(), 'banner', 'file_too_large')
})
