import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { useTimeZone } from '../i18n/time-zone'
import { useToast } from '../ui/toast-context'
import { settingsOf } from '../workspace/quiz-settings'
import { saveSettings, type Quiz } from '../workspace/quizzes-api'

/** The title edited in place: saved when the field loses the focus or on Enter, with the stored settings as they are. */
export function useQuizTitle(classId: string, quiz: Quiz) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const tz = useTimeZone()
  const [text, setText] = useState<string | null>(null)
  const save = useMutation({
    mutationFn: (title: string) => saveSettings(qc, classId, quiz.id, settingsOf(quiz, tz!, title)),
    onSuccess: () => {
      setText(null)
      toast.push({ kind: 'success', message: t('qbuild.titleSaved') })
    },
  })
  const commit = () => {
    if (text === null || save.isPending) return
    const next = text.trim()
    if (!next || next === quiz.title || !tz) setText(null)
    else save.mutate(next)
  }
  return { value: text ?? quiz.title, setText, cancel: () => setText(null), commit, save, ready: tz !== null }
}

