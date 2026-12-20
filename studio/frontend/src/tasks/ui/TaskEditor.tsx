import { useId, useRef, useState, type FormEvent, type RefObject } from 'react'
import { Button, Field, Surface } from '../../shared/ui/components'
import { taskStatuses, taskStatusLabels, type Task, type TaskDraft, type TaskStatus } from '../domain/task'

type TaskEditorProps = {
  task?: Task
  headingRef: RefObject<HTMLHeadingElement>
  saveError: boolean
  onCancel: () => void
  onSave: (draft: TaskDraft) => void
}

export function TaskEditor({ task, headingRef, saveError, onCancel, onSave }: TaskEditorProps) {
  const [title, setTitle] = useState(task?.title ?? '')
  const [summary, setSummary] = useState(task?.summary ?? '')
  const [description, setDescription] = useState(task?.description ?? '')
  const [status, setStatus] = useState<TaskStatus>(task?.status ?? 'planned')
  const [attempted, setAttempted] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  const descriptionId = useId()
  const statusId = useId()

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setAttempted(true)
    if (!title.trim() || !summary.trim()) {
      const firstInvalid = !title.trim() ? 'title' : 'summary'
      formRef.current?.querySelector<HTMLInputElement>(`[name="${firstInvalid}"]`)?.focus()
      return
    }
    onSave({ title: title.trim(), summary: summary.trim(), description: description.trim(), status, criteria: task?.criteria ?? [] })
  }

  return (
    <Surface className="task-editor">
      <h2 ref={headingRef} tabIndex={-1}>{task ? 'Editar tarea de ejemplo' : 'Crear tarea de ejemplo'}</h2>
      <p>Los cambios se guardan solo en memoria para esta demostración.</p>
      <form ref={formRef} noValidate onSubmit={submit}>
        <Field name="title" label="Título" value={title} onChange={(event) => setTitle(event.target.value)} required maxLength={80} error={attempted && !title.trim() ? 'Escribe un título.' : undefined} />
        <Field name="summary" label="Resumen" value={summary} onChange={(event) => setSummary(event.target.value)} required maxLength={120} error={attempted && !summary.trim() ? 'Escribe un resumen.' : undefined} />
        <div className="task-field">
          <label htmlFor={descriptionId}>Descripción</label>
          <textarea id={descriptionId} name="description" value={description} onChange={(event) => setDescription(event.target.value)} rows={4} />
        </div>
        <div className="task-field">
          <label htmlFor={statusId}>Estado de tarea</label>
          <select id={statusId} name="status" value={status} onChange={(event) => setStatus(event.target.value as TaskStatus)}>
            {taskStatuses.map((value) => <option key={value} value={value}>{taskStatusLabels[value]}</option>)}
          </select>
        </div>
        <p className="task-note">Este formulario no crea Jobs ni solicita aprobaciones.</p>
        {saveError && <p className="task-save-error" role="alert">No se pudo guardar la tarea de demostración. Vuelve a intentarlo.</p>}
        <div className="task-detail-actions">
          <Button type="submit">Guardar en la demostración</Button>
          <Button type="button" variant="secondary" onClick={onCancel}>Cancelar</Button>
        </div>
      </form>
    </Surface>
  )
}