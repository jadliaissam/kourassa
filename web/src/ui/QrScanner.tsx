import { useEffect, useRef, useState } from 'react'

// The in-app QR scanner (M1-T13): the rear camera in a <video>, decoded a few
// times a second with the browser's BarcodeDetector when it reads QR codes,
// else with jsQR (iOS Safari has no BarcodeDetector). A lazy chunk (ROADMAP
// 2.7): import it with React.lazy, never from the app shell.

interface QrScannerProps {
  testId: string
  /** Called with each decoded text until the scanner unmounts; the caller decides what is a match. */
  onScan: (text: string) => void
  /** The camera cannot be used (denied, missing, insecure page). */
  onUnavailable: () => void
  /** Accessible name of the camera view. */
  label: string
}

interface Detector {
  detect(source: CanvasImageSource): Promise<{ rawValue: string }[]>
}
type DetectorCtor = (new (opts: { formats: string[] }) => Detector) & { getSupportedFormats?: () => Promise<string[]> }

const SCAN_EVERY_MS = 200
/** jsQR reads a downscaled frame: fast on low-end phones, enough for a projected code. */
const MAX_SIDE = 640

async function nativeDetector(): Promise<Detector | null> {
  const Ctor = (globalThis as { BarcodeDetector?: DetectorCtor }).BarcodeDetector
  if (!Ctor) return null
  try {
    const formats = (await Ctor.getSupportedFormats?.()) ?? []
    return formats.includes('qr_code') ? new Ctor({ formats: ['qr_code'] }) : null
  } catch {
    return null
  }
}

export default function QrScanner({ testId, onScan, onUnavailable, label }: QrScannerProps) {
  const video = useRef<HTMLVideoElement>(null)
  const [ready, setReady] = useState(false)
  // The latest callbacks, without restarting the camera when they change.
  const handlers = useRef({ onScan, onUnavailable })
  useEffect(() => {
    handlers.current = { onScan, onUnavailable }
  })

  useEffect(() => {
    let stopped = false
    let stream: MediaStream | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    const canvas = document.createElement('canvas')

    async function start() {
      if (!navigator.mediaDevices?.getUserMedia) throw new Error('no camera')
      const s = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' }, audio: false })
      stream = s
      // Closed while the browser asked for the camera: let it go at once.
      const v = video.current
      if (stopped || !v) {
        s.getTracks().forEach((t) => t.stop())
        return
      }
      v.srcObject = s
      await v.play()
      if (stopped) return
      setReady(true)
      const detector = await nativeDetector()
      const jsQR = detector ? null : (await import('jsqr')).default
      const tick = async () => {
        if (stopped) return
        try {
          let text: string | undefined
          if (v.readyState >= 2 && v.videoWidth > 0) {
            if (detector) {
              text = (await detector.detect(v))[0]?.rawValue
            } else if (jsQR) {
              const scale = Math.min(1, MAX_SIDE / Math.max(v.videoWidth, v.videoHeight))
              canvas.width = Math.round(v.videoWidth * scale)
              canvas.height = Math.round(v.videoHeight * scale)
              const ctx = canvas.getContext('2d', { willReadFrequently: true })
              if (ctx) {
                ctx.drawImage(v, 0, 0, canvas.width, canvas.height)
                const img = ctx.getImageData(0, 0, canvas.width, canvas.height)
                text = jsQR(img.data, img.width, img.height, { inversionAttempts: 'dontInvert' })?.data
              }
            }
          }
          if (text && !stopped) handlers.current.onScan(text)
        } catch {
          // A frame that failed to decode: try the next one.
        }
        if (!stopped) timer = setTimeout(() => void tick(), SCAN_EVERY_MS)
      }
      void tick()
    }

    start().catch(() => {
      if (!stopped) handlers.current.onUnavailable()
    })
    return () => {
      stopped = true
      clearTimeout(timer)
      stream?.getTracks().forEach((t) => t.stop())
    }
  }, [])

  return (
    <div data-testid={testId} className="relative aspect-square w-full overflow-hidden rounded-2xl bg-qr-dark">
      <video
        ref={video}
        data-testid={`${testId}-video`}
        aria-label={label}
        muted
        playsInline
        className="size-full object-cover"
      />
      <div
        data-testid={`${testId}-frame`}
        aria-hidden="true"
        className={`pointer-events-none absolute inset-[15%] rounded-xl border-2 border-qr-light/80 transition-opacity duration-200 motion-reduce:transition-none ${ready ? 'opacity-100' : 'opacity-0'}`}
      />
    </div>
  )
}
