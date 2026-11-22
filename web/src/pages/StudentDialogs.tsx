import { useQueryClient } from '@tanstack/react-query'
import { ConfirmModal } from '../admin/period-ui'
import { useI18n } from '../i18n/i18n-context'
import type { ClassGroup } from '../workspace/class-members-api'
import { awardPoints, muteStudents, removeStudents } from '../workspace/students-api'
import type { StudentActions } from './students-actions'
import { MessageDialog, MoveDialog, PointsDialog } from './StudentsParts'

/** The dialogs the actions open: group, points, private message, removal and mute confirmations. */
export function StudentDialogs({ classId, groups, a }: { classId: string; groups: ClassGroup[]; a: StudentActions }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const { dialog, run } = a
  const ids = dialog?.ids ?? []
  return (
    <>
      {dialog?.kind === 'move' && (
        <MoveDialog open count={ids.length} groups={groups} pending={run.isPending} onClose={() => a.setDialog(null)} onApply={(to) => a.move(ids, to, a.inDialog(dialog))} />
      )}
      {dialog?.kind === 'points' && (
        <PointsDialog
          open
          count={ids.length}
          pending={run.isPending}
          onClose={() => a.setDialog(null)}
          onApply={(value, note) =>
            a.exec(
              () => awardPoints(queryClient, classId, ids, value, note, dialog.key),
              (n) => t('students.bulk.pointsDone', { count: n }),
              a.inDialog(dialog),
            )
          }
        />
      )}
      {dialog?.kind === 'message' && (
        <MessageDialog
          open
          count={ids.length}
          pending={a.send.isPending}
          offReason={a.dmOff}
          result={a.messageResult}
          onClose={() => {
            a.setDialog(null)
            a.setMessageResult(null)
          }}
          onSend={(body) => a.send.mutate({ ids, body, key: dialog.key })}
        />
      )}
      <ConfirmModal
        testId="students-remove-confirm"
        open={dialog?.kind === 'remove'}
        title={t('students.confirm.removeTitle', { count: ids.length })}
        body={t('students.removeBody')}
        confirmLabel={t('students.remove')}
        pending={run.isPending}
        onConfirm={() =>
          a.exec(
            () => removeStudents(queryClient, classId, ids),
            (n) => t('students.bulk.removed', { count: n }),
            dialog ? a.inDialog(dialog) : { ids: [], clear: false },
          )
        }
        onClose={() => a.setDialog(null)}
      />
      <ConfirmModal
        testId="students-mute-confirm"
        open={dialog?.kind === 'mute'}
        title={t('students.confirm.muteTitle', { count: ids.length })}
        body={t('students.confirm.muteBody', { count: ids.length })}
        confirmLabel={t('students.mute')}
        pending={run.isPending}
        onConfirm={() =>
          a.exec(
            () => muteStudents(queryClient, classId, ids, true),
            (n) => t('students.bulk.muted', { count: n }),
            dialog ? a.inDialog(dialog) : { ids: [], clear: false },
          )
        }
        onClose={() => a.setDialog(null)}
      />
    </>
  )
}
