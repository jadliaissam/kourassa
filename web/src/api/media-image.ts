// Logos and banners are processed in the browser before upload (MD-T02,
// docs/plans/MEDIA.md decisions 3-4): a logo fits inside 512 x 512 without
// cropping (WebP, else PNG: transparency is kept); a banner is centre-cropped
// to 3:1 (WebP, else JPEG on white). Re-encoding drops the camera's metadata.
// The server checks the result again (docs/specs/files.md). Only lazy pages
// import this module: it must stay out of the app shell.

export type MediaSlot = 'logo' | 'banner'

/** The picker takes any image the browser decodes (SVG and GIF are refused). */
export const MEDIA_ACCEPT = 'image/*'
/** A larger source is refused before it is decoded. */
export const MEDIA_SOURCE_MAX_BYTES = 20 * 1024 * 1024
/** The server's limits on what is stored. */
export const MEDIA_MAX_BYTES: Record<MediaSlot, number> = { logo: 512 * 1024, banner: 1024 * 1024 }

const LOGO_MAX_SIDE = 512
const LOGO_MIN_SOURCE = 64
const LOGO_MIN_SIDE = 32
const BANNER_MAX_WIDTH = 1500
const BANNER_MIN_WIDTH = 900

export type MediaErrorCode = 'invalid_size' | 'type_not_allowed' | 'source_too_large' | 'invalid_image' | 'media_too_small' | 'image_dimensions' | 'file_too_large'

export class MediaError extends Error {
  readonly code: MediaErrorCode
  constructor(code: MediaErrorCode) {
    super(code)
    this.name = 'MediaError'
    this.code = code
  }
}

function checkSource(file: File) {
  if (file.size === 0) throw new MediaError('invalid_size')
  const refused = /^image\/(svg\+xml|gif)$/.test(file.type) || /\.(svgz?|gif)$/i.test(file.name)
  if (refused || (file.type !== '' && !file.type.startsWith('image/'))) throw new MediaError('type_not_allowed')
  if (file.size > MEDIA_SOURCE_MAX_BYTES) throw new MediaError('source_too_large')
}

function draw(bitmap: ImageBitmap, sx: number, sy: number, sw: number, sh: number, w: number, h: number) {
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('canvas unavailable')
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(bitmap, sx, sy, sw, sh, 0, 0, w, h)
  return { canvas, ctx }
}

const encode = (canvas: HTMLCanvasElement, type: string, quality: number) =>
  new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, type, quality))

async function logo(bitmap: ImageBitmap): Promise<Blob> {
  const { width: sw, height: sh } = bitmap
  if (Math.min(sw, sh) < LOGO_MIN_SOURCE) throw new MediaError('media_too_small')
  let scale = Math.min(1, LOGO_MAX_SIDE / Math.max(sw, sh))
  for (;;) {
    const w = Math.round(sw * scale)
    const h = Math.round(sh * scale)
    // A very elongated source: its short side would fall under the server's bound.
    if (Math.min(w, h) < LOGO_MIN_SIDE) throw new MediaError('image_dimensions')
    const { canvas } = draw(bitmap, 0, 0, sw, sh, w, h)
    let blob = await encode(canvas, 'image/webp', 0.85)
    if (blob?.type !== 'image/webp') blob = await encode(canvas, 'image/png', 1)
    if (!blob) throw new MediaError('invalid_image')
    if (blob.size <= MEDIA_MAX_BYTES.logo) return blob
    // PNG has no quality setting: a smaller image until it fits.
    if (Math.min(w, h) * 0.8 < LOGO_MIN_SIDE) throw new MediaError('file_too_large')
    scale *= 0.8
  }
}

async function banner(bitmap: ImageBitmap): Promise<Blob> {
  const { width: sw, height: sh } = bitmap
  const cw = Math.min(sw, sh * 3)
  const ch = cw / 3
  if (cw < BANNER_MIN_WIDTH) throw new MediaError('media_too_small')
  const w = Math.min(BANNER_MAX_WIDTH, Math.floor(cw))
  const h = Math.round(w / 3)
  const { canvas, ctx } = draw(bitmap, (sw - cw) / 2, (sh - ch) / 2, cw, ch, w, h)
  let type = 'image/webp'
  for (const quality of [0.85, 0.7, 0.55, 0.4]) {
    let blob = await encode(canvas, type, quality)
    if (type === 'image/webp' && blob?.type !== 'image/webp') {
      // No WebP encoder: JPEG has no transparency, so paint it on white.
      ctx.globalCompositeOperation = 'destination-over'
      ctx.fillStyle = 'white'
      ctx.fillRect(0, 0, w, h)
      type = 'image/jpeg'
      blob = await encode(canvas, type, quality)
    }
    if (!blob) throw new MediaError('invalid_image')
    if (blob.size <= MEDIA_MAX_BYTES.banner) return blob
  }
  throw new MediaError('file_too_large')
}

const EXTENSIONS: Record<string, string> = { 'image/webp': 'webp', 'image/png': 'png', 'image/jpeg': 'jpg' }

/** The file to upload for `slot`, or a MediaError saying why the source is refused. */
export async function processMedia(file: File, slot: MediaSlot): Promise<File> {
  checkSource(file)
  let bitmap: ImageBitmap
  try {
    bitmap = await createImageBitmap(file)
  } catch {
    throw new MediaError('invalid_image')
  }
  try {
    const blob = await (slot === 'logo' ? logo(bitmap) : banner(bitmap))
    return new File([blob], `${slot}.${EXTENSIONS[blob.type] ?? 'png'}`, { type: blob.type })
  } finally {
    bitmap.close()
  }
}
