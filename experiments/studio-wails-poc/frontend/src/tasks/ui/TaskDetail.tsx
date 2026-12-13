import type { RefObject } from 'react'
import { Button, Surface } from '../../shared/ui/components'
import { taskStatusLabels, type Task } from '../domain/task'

type TaskDetailProps = {
  task: Task
  headingRef: RefObject<HTMLHeadingElement>
  onBack: () => void
  onEdit: () => void
}

export function TaskDetail({ task, headingRef, onBack, onEdit }: TaskDetailProps) {
  return (
    <Surface className="task-detail">
      <h2 ref={headingRef} tabIndex={-1}>{task.title}</h2>
      <p className="task-detail-summary">{task.summary}</p>
      <div className="task-detail-actions">
        <Button type="button" variant="secondary" onClick={onBack}>Volver al tablero</Button>
        <Button type="button" onClick={onEdit}>Editar tarea</Button>
      </div>
      <dl className="task-metadata">
        <div><dt>Estado de tarea</dt><dd><span className={`task-status task-status--${task.status}`}>{taskStatusLabels[task.status]}</span></dd></div>
        <div><dt>Aprobación</dt><dd>Sin solicitar</dd></div>
      </dl>
      <section>
        <h3>Descripción</h3>
        <p>{task.description || 'Sin descripción.'}</p>
      </section>
      <section>
        <h3>Criterios de ejemplo</h3>
        {task.criteria.length ? <ul>{task.criteria.map((criterion) => <li key={criterion}>{criterion}</li>)}</ul> : <p>Sin criterios añadidos.</p>}
      </section>
      <p className="task-note">Las aprobaciones no se solicitan ni se resuelven desde esta demostración.</p>
    </Surface>
  )
}