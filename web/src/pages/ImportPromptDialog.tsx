// "Voir l'invite pour un LLM" (UX6-T07): the fixed prompt that turns notes into
// the import format, for the level that is open, with a Copy button.
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { useToast } from '../ui/toast-context'

const ID = 'import-prompt'

export function ImportPromptDialog({ level, open, onClose }: { level: 'course' | 'section'; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const toast = useToast()
  const prompt = t(level === 'course' ? 'import.prompt.course' : 'import.prompt.section')
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(prompt)
      toast.push({ kind: 'success', message: t('import.prompt.copied') })
    } catch {
      toast.push({ kind: 'error', message: t('import.prompt.copyFailed') })
    }
  }
  return (
    <Modal
      testId={ID}
      open={open}
      onClose={onClose}
      title={t('import.prompt.title')}
      closeLabel={t('common.close')}
      size="lg"
      footer={
        <>
          <Button testId={`${ID}-done`} variant="ghost" onClick={onClose}>
            {t('common.close')}
          </Button>
          <Button testId={`${ID}-copy`} onClick={() => void copy()}>
            {t('import.prompt.copy')}
          </Button>
        </>
      }
    >
      <div data-testid={`${ID}-content`} className="flex flex-col gap-3">
        <p data-testid={`${ID}-hint`} className="text-sm text-fg-muted">
          {t(level === 'course' ? 'import.prompt.hintCourse' : 'import.prompt.hintSection')}
        </p>
        <pre data-testid={`${ID}-text`} dir="auto" tabIndex={0} aria-label={t('import.prompt.title')} className="max-h-80 overflow-auto whitespace-pre-wrap rounded-lg border border-border bg-surface-muted p-3 text-body-sm">
          {prompt}
        </pre>
      </div>
    </Modal>
  )
}
