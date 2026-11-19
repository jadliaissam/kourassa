// The Markdown editor (M2-T01): a textarea, a small toolbar (bold, list,
// link, code) and a live preview. A lazy chunk with the renderer: import it
// with React.lazy, never from the app shell.
import { useMemo, useRef, useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { FormError } from '../admin/period-ui'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Textarea } from '../ui/Textarea'
import { applyEdit, type EditKind } from './edit'
import { PROSE } from './prose'
import { markdownHTML } from './trusted'

interface MarkdownEditorProps {
  /** Parts: the textarea is `${testId}`, then `-toolbar`, `-bold`, `-list`, `-link`, `-code`, `-preview`. */
  testId: string
  label: string
  hint?: string
  error?: string
  value: string
  maxLength: number
  onChange: (value: string) => void
  /**
   * Uploads an image and resolves to its URL (M2-T04): the toolbar then has
   * an image button, which inserts ![name](url) at the cursor. Rejects with
   * the message to show.
   */
  onImage?: (file: File) => Promise<string>
  /** The message for a failed image upload. */
  imageError?: (err: unknown) => string
  /** The textarea's height in lines (16: a page; fewer for a short text such as a question). */
  rows?: number
}

export default function MarkdownEditor({ testId, label, hint, error, value, maxLength, onChange, onImage, imageError, rows = 16 }: MarkdownEditorProps) {
  const { t } = useI18n()
  const area = useRef<HTMLTextAreaElement>(null)
  const [previewing, setPreviewing] = useState(false)
  // One TrustedHTML per text (M8-T09): a new object on each render would make
  // React rewrite the preview's innerHTML every time (images reload, a
  // selection in the preview is lost).
  const previewHTML = useMemo(() => (value.trim() ? markdownHTML(value) : null), [value])
  const picker = useRef<HTMLInputElement>(null)
  const [uploading, setUploading] = useState(false)
  const [imageFailed, setImageFailed] = useState<string | null>(null)
  const insertImage = async (file: File) => {
    if (!onImage) return
    const el = area.current
    const at = el ? el.selectionEnd : value.length
    setUploading(true)
    setImageFailed(null)
    try {
      const [url, size] = await Promise.all([onImage(file), imageSize(file)])
      const alt = file.name.replace(/\.[^.]+$/, '').replace(/[[\]\\\r\n]/g, '')
      // With its size, the reader reserves the image's box before it loads (render.ts).
      const md = `![${alt}](${url})${size ? `{width=${size.width} height=${size.height}}` : ''}`
      // A block of its own: blank lines around it unless at an edge.
      const before = value.slice(0, at)
      const after = value.slice(at)
      const lead = before === '' || before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
      const trail = after === '' || after.startsWith('\n\n') ? '' : after.startsWith('\n') ? '\n' : '\n\n'
      onChange(before + lead + md + trail + after)
    } catch (err) {
      setImageFailed(imageError ? imageError(err) : String(err))
    } finally {
      setUploading(false)
    }
  }
  const edit = (kind: EditKind) => {
    const el = area.current
    if (!el) return
    const next = applyEdit(value, el.selectionStart, el.selectionEnd, kind)
    onChange(next.value)
    requestAnimationFrame(() => {
      el.focus()
      el.setSelectionRange(next.start, next.end)
    })
  }
  const tools: { kind: EditKind; label: string; text: string }[] = [
    { kind: 'bold', label: t('markdown.bold'), text: 'B' },
    { kind: 'list', label: t('markdown.list'), text: '•' },
    { kind: 'link', label: t('markdown.link'), text: '🔗' },
    { kind: 'code', label: t('markdown.code'), text: '</>' },
  ]
  return (
    <div data-testid={`${testId}-editor`} className="flex flex-col gap-3">
      <div data-testid={`${testId}-toolbar`} role="toolbar" aria-label={t('markdown.toolbar')} className="flex flex-wrap items-center gap-1 pointer-coarse:gap-3">
        {tools.map((tool) => (
          <Button key={tool.kind} testId={`${testId}-${tool.kind}`} variant="ghost" size="sm" aria-label={tool.label} title={tool.label} onClick={() => edit(tool.kind)}>
            <span data-testid={`${testId}-${tool.kind}-glyph`} aria-hidden="true" className={tool.kind === 'bold' ? 'font-bold' : 'font-mono'}>
              {tool.text}
            </span>
          </Button>
        ))}
        {onImage && (
          <>
            <Button
              testId={`${testId}-image`}
              variant="ghost"
              size="sm"
              aria-label={t('markdown.image')}
              title={t('markdown.image')}
              loading={uploading}
              onClick={() => picker.current?.click()}
            >
              <Icon testId={`${testId}-image-icon`} name="image" className="size-4" />
            </Button>
            <input
              ref={picker}
              data-testid={`${testId}-image-input`}
              type="file"
              accept="image/png,image/jpeg,image/webp"
              hidden
              onChange={(e) => {
                const f = e.target.files?.[0]
                e.target.value = ''
                if (f) void insertImage(f)
              }}
            />
          </>
        )}
        {/* Small screens: one pane at a time; large ones show both side by side. */}
        <Button testId={`${testId}-toggle`} variant="secondary" size="sm" className="ms-auto lg:hidden" aria-pressed={previewing} onClick={() => setPreviewing((p) => !p)}>
          {previewing ? t('markdown.write') : t('markdown.preview')}
        </Button>
      </div>
      {uploading && (
        <p data-testid={`${testId}-image-uploading`} role="status" className="text-sm text-fg-muted">
          {t('markdown.imageUploading')}
        </p>
      )}
      {imageFailed && <FormError testId={`${testId}-image-error`} message={imageFailed} />}
      <div data-testid={`${testId}-panes`} className="grid gap-4 lg:grid-cols-2">
        <div data-testid={`${testId}-write`} className={previewing ? 'hidden lg:block' : undefined}>
          <Textarea
            ref={area}
            testId={testId}
            label={label}
            hint={hint}
            error={error}
            rows={rows}
            dir="auto"
            maxLength={maxLength}
            value={value}
            className="font-mono"
            onChange={(e) => onChange(e.target.value)}
          />
        </div>
        <section
          data-testid={`${testId}-preview-pane`}
          aria-label={t('markdown.preview')}
          className={`${previewing ? '' : 'hidden lg:block'} min-w-0 rounded-lg border border-border bg-canvas p-4`}
        >
          {previewHTML !== null ? (
            <div data-testid={`${testId}-preview`} data-user-content="" className={PROSE} dangerouslySetInnerHTML={{ __html: previewHTML }} />
          ) : (
            <p data-testid={`${testId}-preview-empty`} className="text-sm text-fg-muted">
              {t('markdown.empty')}
            </p>
          )}
        </section>
      </div>
    </div>
  )
}

/** The image's size in pixels, or null where the browser cannot tell (it is then inserted without one). */
async function imageSize(file: File): Promise<{ width: number; height: number } | null> {
  if (typeof createImageBitmap !== 'function') return null
  try {
    const bitmap = await createImageBitmap(file)
    const size = { width: bitmap.width, height: bitmap.height }
    bitmap.close()
    return size.width > 0 && size.height > 0 && size.width <= 10000 && size.height <= 10000 ? size : null
  } catch {
    return null
  }
}
