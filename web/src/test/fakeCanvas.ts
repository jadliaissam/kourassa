import { vi } from 'vitest'

/**
 * jsdom decodes and encodes no image: createImageBitmap answers `source`'s
 * size, and the canvas "encodes" a blob of `bytes(width, height, quality)`
 * bytes. Without `webp`, a WebP request answers a PNG, as browsers without the
 * encoder do. Call vi.unstubAllGlobals and vi.restoreAllMocks after the test.
 */
export function fakeCanvas({ webp = true, bytes = () => 4 }: { webp?: boolean; bytes?: (w: number, h: number, quality: number) => number } = {}) {
  const source = { width: 600, height: 600 }
  const close = vi.fn()
  const decode = vi.fn(async () => ({ ...source, close }))
  vi.stubGlobal('createImageBitmap', decode)
  const ctx = { drawImage: vi.fn(), fillRect: vi.fn(), fillStyle: '', globalCompositeOperation: 'source-over', imageSmoothingQuality: 'low' }
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(ctx as never)
  const encoded: { type: string; width: number; height: number; quality: number }[] = []
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation(function (this: HTMLCanvasElement, callback, type = 'image/png', quality = 1) {
    const out = type === 'image/webp' && !webp ? 'image/png' : type
    encoded.push({ type: out, width: this.width, height: this.height, quality: quality as number })
    callback(new Blob([new Uint8Array(bytes(this.width, this.height, quality as number))], { type: out }))
  })
  return { source, decode, close, ctx, encoded }
}
