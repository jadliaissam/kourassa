// A profile photo is resized in the browser before upload (M1-T07a, ROADMAP
// 2.4): at most `max` pixels on its longer side, re-encoded as WebP (JPEG on
// a white background where the browser cannot encode WebP, e.g. Safari), so
// the upload is a few KB whatever the camera produced and its metadata is
// dropped.

/** The picker takes any image the browser can decode; the result is WebP or JPEG. */
export const PHOTO_ACCEPT = 'image/*'

export async function resizeImage(file: File, max: number): Promise<File> {
  const bitmap = await createImageBitmap(file)
  const scale = Math.min(1, max / Math.max(bitmap.width, bitmap.height))
  const w = Math.max(1, Math.round(bitmap.width * scale))
  const h = Math.max(1, Math.round(bitmap.height * scale))
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('canvas unavailable')
  ctx.drawImage(bitmap, 0, 0, w, h)
  const encode = (type: string) => new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, type, 0.85))
  let blob = await encode('image/webp')
  if (blob?.type !== 'image/webp') {
    // No WebP encoder: JPEG has no transparency, so paint it on white.
    ctx.globalCompositeOperation = 'destination-over'
    ctx.fillStyle = 'white'
    ctx.fillRect(0, 0, w, h)
    blob = await encode('image/jpeg')
  }
  bitmap.close()
  if (!blob) throw new Error('could not encode the photo')
  const webp = blob.type === 'image/webp'
  return new File([blob], webp ? 'photo.webp' : 'photo.jpg', { type: blob.type })
}
