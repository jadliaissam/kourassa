import { useEffect, useRef, useState, type ComponentProps } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { Button } from './Button'
import { Icon } from './Icon'
import { Input } from './Input'

type PasswordInputProps = Omit<ComponentProps<typeof Input>, 'type' | 'end'>

/**
 * A password field with a show/hide button (forms/autofill-sign-up-form):
 * people check what they typed instead of typing it twice. The button is
 * `${testId}-toggle`; its label says what a press does. The password is
 * hidden again when its form is submitted, so the browser still sees a
 * password field and offers to save it.
 */
export function PasswordInput({ testId, ...rest }: PasswordInputProps) {
  const { t } = useI18n()
  const [shown, setShown] = useState(false)
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const form = ref.current?.form
    if (!form) return
    const hide = () => setShown(false)
    form.addEventListener('submit', hide)
    return () => form.removeEventListener('submit', hide)
  }, [])
  const label = shown ? t('password.hide') : t('password.show')
  return (
    <Input
      {...rest}
      ref={ref}
      testId={testId}
      type={shown ? 'text' : 'password'}
      autoCapitalize="off"
      autoCorrect="off"
      spellCheck={false}
      end={
        <Button
          testId={`${testId}-toggle`}
          variant="ghost"
          size="icon"
          className="size-8 rounded-md"
          aria-label={label}
          title={label}
          onClick={() => setShown((s) => !s)}
        >
          <Icon testId={`${testId}-toggle-icon`} name={shown ? 'eyeOff' : 'eye'} className="size-4" />
        </Button>
      }
    />
  )
}
