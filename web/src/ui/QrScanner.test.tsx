import { render } from '@testing-library/react'
import QrScanner from './QrScanner'

// The camera is released even when the scanner closes while the browser
// still asks for it.
test('a camera granted after the scanner closed is stopped at once', async () => {
  const stop = vi.fn()
  let grant: (s: MediaStream) => void = () => {}
  vi.stubGlobal('navigator', {
    ...navigator,
    mediaDevices: { getUserMedia: () => new Promise<MediaStream>((resolve) => (grant = resolve)) },
  })
  const { unmount } = render(<QrScanner testId="scanner" label="Caméra" onScan={() => {}} onUnavailable={() => {}} />)
  unmount()
  grant({ getTracks: () => [{ stop }] } as unknown as MediaStream)
  await vi.waitFor(() => expect(stop).toHaveBeenCalledTimes(1))
  vi.unstubAllGlobals()
})

test('no camera: the scanner says so', async () => {
  const onUnavailable = vi.fn()
  vi.stubGlobal('navigator', { ...navigator, mediaDevices: { getUserMedia: () => Promise.reject(new Error('denied')) } })
  render(<QrScanner testId="scanner" label="Caméra" onScan={() => {}} onUnavailable={onUnavailable} />)
  await vi.waitFor(() => expect(onUnavailable).toHaveBeenCalled())
  vi.unstubAllGlobals()
})
