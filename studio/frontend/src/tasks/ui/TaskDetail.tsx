import { useEffect, useRef, type RefObject } from 'react'
import { Button } from '../../shared/ui/components'
import { IconClose } from '../../shared/ui/icons'
import { taskStatusLabels, type Task } from '../domain/task'

type TaskDetailProps = {
  task: Task
  headingRef: RefObject<HTMLHeadingElement>
  readOnly?: boolean
  onBack: () => void
  onEdit: () => void
}

export function TaskDetail({ task, headingRef, readOnly = false, onBack, onEdit }: TaskDetailProps) {
  const dialogRef = useRef<HTMLDialogElement>(null)

  // `showModal` traps focus, handles Escape and restores focus on close.
  useEffect(() => {
    const dialog = dialogRef.current
    if (!dialog) return
    if (!dialog.open) dialog.showModal()
    headingRef.current?.focus()
  }, [headingRef])

  function close() {
    dialogRef.current?.close()
  }

  return (
    <dialog
      ref={dialogRef}
      className="task-dialog"
      aria-labelledby="task-detail-title"
      onClose={onBack}
      onClick={(event) => {
        if (event.target === dialogRef.current) close()
      }}
    >
      <div className="task-dialog-panel">
        <header className="task-dialog-header">
          <div>
            <h2 id="task-detail-title" ref={headingRef} tabIndex={-1}>{task.title}</h2>
            <p className="task-detail-summary">{task.summary}</p>
          </div>
          <button type="button" className="task-dialog-close" aria-label="Cerrar detalle" onClick={close}>
            <IconClose />
          </button>
        </header>
        <div className="task-dialog-body">
          <dl className="task-metadata">
            <div><dt>Estado de tarea</dt><dd><span className={`task-status task-status--${task.status}`}><span className="task-status-dot" aria-hidden="true" />{taskStatusLabels[task.status]}</span></dd></div>
            <div><dt>Aprobación</dt><dd>Sin solicitar</dd></div>
          </dl>
          <section className="task-detail-section">
            <h3>Descripción</h3>
            <p>{task.description || 'Sin descripción.'}</p>
          </section>
          <section className="task-detail-section">
            <h3>Criterios de ejemplo</h3>
            {task.criteria.length ? <ul>{task.criteria.map((criterion) => <li key={criterion}>{criterion}</li>)}</ul> : <p>Sin criterios añadidos.</p>}
          </section>
          <p className="task-note">{readOnly ? 'Tablero del proyecto real en solo lectura: no se puede editar desde Studio.' : 'Las aprobaciones no se solicitan ni se resuelven desde esta demostración.'}</p>
        </div>
        <footer className="task-dialog-footer">
          <Button type="button" variant="secondary" onClick={close}>Cerrar</Button>
          {!readOnly && <Button type="button" onClick={onEdit}>Editar tarea</Button>}
        </footer>
      </div>
    </dialog>
  )
}
