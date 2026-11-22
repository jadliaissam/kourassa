// Drag and drop reordering inside one list (UX6-T03), on the native events:
// the grip is the draggable part (a text field in a row stays selectable),
// the row is the drop target, and a line shows where the row would land.
// The keyboard does the same through the grip (arrow up/down; see Grip).
import { useEffect, useRef, useState, type DragEvent } from 'react'
import { dropId } from './reorder'

// One drag at a time in the page: the list it started in, and the row.
let current: { scope: string; id: string } | null = null

export interface DropTarget {
  id: string
  after: boolean
}

export function useDragReorder(scope: string, ids: string[], enabled: boolean, onReorder: (ids: string[]) => void) {
  const [over, setOver] = useState<DropTarget | null>(null)
  const idsRef = useRef(ids)
  useEffect(() => {
    idsRef.current = ids
  })
  const accepts = () => enabled && current?.scope === scope

  return {
    /** Spread on the grip of a row. */
    gripProps: (id: string) => ({
      draggable: enabled,
      onDragStart: (e: DragEvent<HTMLElement>) => {
        current = { scope, id }
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData('text/plain', id)
        const row = e.currentTarget.closest('[data-reorder-row]')
        if (row) e.dataTransfer.setDragImage(row, 16, 16)
      },
      onDragEnd: () => {
        current = null
        setOver(null)
      },
    }),
    /** Spread on the row (the drop target). */
    rowProps: (id: string) => ({
      'data-reorder-row': '',
      'data-drop': over?.id === id ? (over.after ? 'after' : 'before') : undefined,
      onDragOver: (e: DragEvent<HTMLElement>) => {
        if (!accepts()) return
        e.preventDefault()
        e.dataTransfer.dropEffect = 'move'
        const box = e.currentTarget.getBoundingClientRect()
        const after = e.clientY > box.top + box.height / 2
        setOver((o) => (o?.id === id && o.after === after ? o : { id, after }))
      },
      onDragLeave: (e: DragEvent<HTMLElement>) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver((o) => (o?.id === id ? null : o))
      },
      onDrop: (e: DragEvent<HTMLElement>) => {
        if (!accepts()) return
        e.preventDefault()
        const from = current!.id
        const box = e.currentTarget.getBoundingClientRect()
        const next = dropId(idsRef.current, from, id, e.clientY > box.top + box.height / 2)
        current = null
        setOver(null)
        if (next) onReorder(next)
      },
    }),
  }
}
