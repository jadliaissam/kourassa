// The PDF page of the grading screen (UX9-T05): one page drawn on a canvas by
// pdf.js, and above it the annotation layer (a click drops a point, a drag a
// rectangle; the markers of the page's annotations). A LAZY chunk: nothing of
// pdf.js reaches the app shell (loaded by AnnotatedFile through React.lazy;
// `npm run budget` checks it). The worker is a bundled asset of the app
// (never a CDN), made through the `pdfjs-worker` Trusted Types policy the CSP
// lists (nginx/security.conf); where that is refused pdf.js runs without a
// worker (slower, same result).
import * as pdfjs from 'pdfjs-dist/legacy/build/pdf.mjs'
import workerUrl from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?worker&url'
import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import { cn } from '../ui/cn'

export interface PaneMarker {
  id: string
  /** Its number in the page's list. */
  n: number
  x: number
  y: number
  w: number
  h: number
  label: string
}

export interface PaneRect {
  x: number
  y: number
  w: number
  h: number
}

export interface PdfPaneProps {
  testId: string
  url: string
  /** 1-based. */
  page: number
  zoom: number
  /** The annotations of this page (shown). */
  markers: PaneMarker[]
  /** The anchor being written, not stored yet. */
  draft: PaneRect | null
  selected: string | null
  /** Clicks and drags make anchors (the class is not read only). */
  canAnnotate: boolean
  onPages: (n: number) => void
  onAnchor: (a: PaneRect) => void
  onMarker: (id: string) => void
  onFailed: () => void
  loadingLabel: string
  pageLabel: string
}

/** Pixels per PDF point at 100 %: a page of 595 points is about 770 px wide. */
const BASE_SCALE = 1.3
/** A drag shorter than this (of the page) is a click: a point. */
const CLICK_SLOP = 0.012

const round4 = (n: number) => Math.round(n * 10000) / 10000
const clamp01 = (n: number) => Math.min(1, Math.max(0, n))

interface WorkerPolicy {
  createScriptURL(input: string): string
}

/** A worker of the bundled script for one document; null when the browser refuses it (pdf.js then runs without one). */
function startWorker(): Worker | null {
  try {
    const tt = (globalThis as { trustedTypes?: { createPolicy(name: string, rules: { createScriptURL: (u: string) => string }): WorkerPolicy } }).trustedTypes
    let src = workerUrl
    if (tt) {
      try {
        src = tt.createPolicy('pdfjs-worker', { createScriptURL: (u) => u }).createScriptURL(workerUrl)
      } catch {
        // The policy exists already (a second pane) or the CSP does not list it: the plain URL is tried.
      }
    }
    return new Worker(src, { type: 'module' })
  } catch {
    return null
  }
}

export default function PdfPane(p: PdfPaneProps) {
  const [doc, setDoc] = useState<pdfjs.PDFDocumentProxy | null>(null)
  const [size, setSize] = useState<{ w: number; h: number } | null>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const overlay = useRef<HTMLDivElement>(null)
  const [drag, setDrag] = useState<{ x0: number; y0: number; x1: number; y1: number } | null>(null)
  const onPages = useRef(p.onPages)
  const onFailed = useRef(p.onFailed)
  useEffect(() => {
    onPages.current = p.onPages
    onFailed.current = p.onFailed
  })

  // The document: one worker for it, both ended with it.
  useEffect(() => {
    let ended = false
    const port = startWorker()
    const worker = port ? new pdfjs.PDFWorker({ port } as unknown as ConstructorParameters<typeof pdfjs.PDFWorker>[0]) : undefined
    if (!port) pdfjs.GlobalWorkerOptions.workerSrc = workerUrl
    const task = pdfjs.getDocument({ url: p.url, ...(worker ? { worker } : {}) })
    task.promise.then(
      (d) => {
        if (ended) return
        setDoc(d)
        onPages.current(d.numPages)
      },
      () => {
        if (!ended) onFailed.current()
      },
    )
    return () => {
      ended = true
      setDoc(null)
      void task.destroy()
      worker?.destroy()
      port?.terminate()
    }
  }, [p.url])

  // The page, drawn again at each zoom.
  useEffect(() => {
    if (!doc) return
    let ended = false
    let render: pdfjs.RenderTask | null = null
    const n = Math.min(Math.max(p.page, 1), doc.numPages)
    void doc.getPage(n).then((pg) => {
      const el = canvas.current
      if (ended || !el) return
      const css = pg.getViewport({ scale: BASE_SCALE * p.zoom })
      const dpr = window.devicePixelRatio || 1
      const view = pg.getViewport({ scale: BASE_SCALE * p.zoom * dpr })
      el.width = Math.floor(view.width)
      el.height = Math.floor(view.height)
      setSize({ w: Math.floor(css.width), h: Math.floor(css.height) })
      render = pg.render({ canvas: el, viewport: view })
      render.promise.catch(() => undefined)
    })
    return () => {
      ended = true
      render?.cancel()
    }
  }, [doc, p.page, p.zoom])

  const at = (e: ReactPointerEvent) => {
    const r = overlay.current?.getBoundingClientRect()
    if (!r || r.width === 0 || r.height === 0) return { x: 0, y: 0 }
    return { x: clamp01((e.clientX - r.left) / r.width), y: clamp01((e.clientY - r.top) / r.height) }
  }
  const down = (e: ReactPointerEvent) => {
    if (!p.canAnnotate || e.button !== 0 || e.target !== e.currentTarget) return
    const s = at(e)
    e.currentTarget.setPointerCapture?.(e.pointerId)
    setDrag({ x0: s.x, y0: s.y, x1: s.x, y1: s.y })
  }
  const move = (e: ReactPointerEvent) => {
    if (!drag) return
    const s = at(e)
    setDrag({ ...drag, x1: s.x, y1: s.y })
  }
  const up = (e: ReactPointerEvent) => {
    if (!drag) return
    const s = at(e)
    setDrag(null)
    const w = Math.abs(s.x - drag.x0)
    const h = Math.abs(s.y - drag.y0)
    if (w < CLICK_SLOP && h < CLICK_SLOP) p.onAnchor({ x: round4(drag.x0), y: round4(drag.y0), w: 0, h: 0 })
    else {
      const x = Math.min(s.x, drag.x0)
      const y = Math.min(s.y, drag.y0)
      p.onAnchor({ x: round4(x), y: round4(y), w: Math.max(round4(Math.min(w, 1 - x)), 0.0001), h: Math.max(round4(Math.min(h, 1 - y)), 0.0001) })
    }
  }

  const box = (a: PaneRect) => ({ left: `${a.x * 100}%`, top: `${a.y * 100}%`, width: `${a.w * 100}%`, height: `${a.h * 100}%` })
  const live = drag ? { x: Math.min(drag.x0, drag.x1), y: Math.min(drag.y0, drag.y1), w: Math.abs(drag.x1 - drag.x0), h: Math.abs(drag.y1 - drag.y0) } : null

  return (
    <div data-testid={`${p.testId}-scroll`} className="max-h-[75dvh] overflow-auto bg-surface-muted p-3 sm:p-6">
      {!doc && (
        <p data-testid={`${p.testId}-loading`} role="status" className="py-8 text-center text-sm text-fg-muted">
          {p.loadingLabel}
        </p>
      )}
      <div data-testid={`${p.testId}-sheet`} className="relative mx-auto bg-white shadow-md" style={size ? { width: size.w, height: size.h } : { display: 'none' }}>
        <canvas ref={canvas} data-testid={`${p.testId}-canvas`} role="img" aria-label={p.pageLabel} className="block size-full" />
        {/* Page fractions are physical (top-left origin): the layer stays left to right in any language. */}
        <div
          ref={overlay}
          dir="ltr"
          data-testid={`${p.testId}-layer`}
          onPointerDown={down}
          onPointerMove={move}
          onPointerUp={up}
          onPointerCancel={() => setDrag(null)}
          className={cn('absolute inset-0 touch-pan-y select-none', p.canAnnotate && 'cursor-crosshair')}
        >
          {p.markers.map((m) => {
            const point = m.w === 0 || m.h === 0
            const on = p.selected === m.id
            return (
              <div key={m.id} data-testid={`${p.testId}-anchor-${m.id}`} className="pointer-events-none absolute" style={point ? { left: `${m.x * 100}%`, top: `${m.y * 100}%` } : box(m)}>
                {!point && <span data-testid={`${p.testId}-box-${m.id}`} aria-hidden="true" className={cn('absolute inset-0 rounded-sm border-2 bg-warning/15', on ? 'border-brand' : 'border-warning')} />}
                <button
                  type="button"
                  data-testid={`${p.testId}-marker-${m.id}`}
                  aria-label={m.label}
                  aria-pressed={on}
                  onClick={() => p.onMarker(m.id)}
                  className={cn(
                    'pointer-events-auto absolute flex size-6 items-center justify-center rounded-full border-2 text-xs font-semibold tabular-nums shadow-sm focus-visible:outline-2 focus-visible:outline-ring',
                    point ? '-translate-x-1/2 -translate-y-1/2' : '-translate-x-1/3 -translate-y-1/3',
                    on ? 'border-brand bg-brand text-brand-fg' : 'border-warning bg-surface text-fg',
                  )}
                >
                  {m.n}
                </button>
              </div>
            )
          })}
          {(live ?? p.draft) && (
            <div data-testid={`${p.testId}-draft`} aria-hidden="true" className="pointer-events-none absolute" style={box(live ?? p.draft!)}>
              <span data-testid={`${p.testId}-draft-shape`} className={cn('absolute border-2 border-dashed border-brand', (live ?? p.draft!).w === 0 && (live ?? p.draft!).h === 0 ? 'size-4 -translate-x-1/2 -translate-y-1/2 rounded-full bg-brand/30' : 'inset-0 bg-brand/10')} />
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
