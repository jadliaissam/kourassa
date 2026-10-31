import { encode } from 'uqr'

interface QrCodeProps {
  testId: string
  /** The text to encode, usually a URL. */
  value: string
  /** Accessible name: what scanning it does. */
  label: string
  className?: string
}

/**
 * A QR code as an inline SVG, one path of dark modules. Always dark on white,
 * in both themes: phone scanners expect it. Load it lazily (ROADMAP 2.7: the
 * QR renderer is its own chunk).
 */
export default function QrCode({ testId, value, label, className }: QrCodeProps) {
  const { size, data } = encode(value, { ecc: 'M', border: 2 })
  let d = ''
  data.forEach((row, y) =>
    row.forEach((on, x) => {
      if (on) d += `M${x} ${y}h1v1h-1z`
    }),
  )
  return (
    <svg
      data-testid={testId}
      data-value={value}
      role="img"
      aria-label={label}
      viewBox={`0 0 ${size} ${size}`}
      shapeRendering="crispEdges"
      className={className}
    >
      <rect data-testid={`${testId}-bg`} width={size} height={size} className="fill-qr-light" />
      <path data-testid={`${testId}-modules`} d={d} className="fill-qr-dark" />
    </svg>
  )
}
