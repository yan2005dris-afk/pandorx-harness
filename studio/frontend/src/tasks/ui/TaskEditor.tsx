import { useId, useRef, useState, type FormEvent, type RefObject } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Button, Field, Surface } from '../../shared/ui/components'
import { taskStatuses, taskStatusLabelKeys, type Task, type TaskDraft, type TaskStatus } from '../domain/task'

type TaskEditorProps = {
  task?: Task
  headingRef: RefObject<HTMLHeadingElement>
  saveError: boolean
  onCancel: () => void
  onSave: (draft: TaskDraft) => void
}

export function TaskEditor({ task, headingRef, saveError, onCancel, onSave }: TaskEditorProps) {
  const { t } = useI18n()
  const [title, setTitle] = useState(task?.title ?? '')
  const [summary, setSummary] = useState(task?.summary ?? '')
  const [description, setDescription] = useState(task?.description ?? '')
  const [status, setStatus] = useState<TaskStatus>(task?.status ?? 'plan')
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
      <h2 ref={headingRef} tabIndex={-1}>{task ? t('tasks.editor.editTitle') : t('tasks.editor.createTitle')}</h2>
      <p>{t('tasks.editor.intro')}</p>
      <form ref={formRef} noValidate onSubmit={submit}>
        <Field name="title" label={t('tasks.field.title')} value={title} onChange={(event) => setTitle(event.target.value)} required maxLength={80} error={attempted && !title.trim() ? t('tasks.editor.titleRequired') : undefined} />
        <Field name="summary" label={t('tasks.field.summary')} value={summary} onChange={(event) => setSummary(event.target.value)} required maxLength={120} error={attempted && !summary.trim() ? t('tasks.editor.summaryRequired') : undefined} />
        <div className="task-field">
          <label htmlFor={descriptionId}>{t('tasks.field.description')}</label>
          <textarea id={descriptionId} name="description" value={description} onChange={(event) => setDescription(event.target.value)} rows={4} />
        </div>
        <div className="task-field">
          <label htmlFor={statusId}>{t('tasks.field.status')}</label>
          <select id={statusId} name="status" value={status} onChange={(event) => setStatus(event.target.value as TaskStatus)}>
            {taskStatuses.map((value) => <option key={value} value={value}>{t(taskStatusLabelKeys[value])}</option>)}
          </select>
        </div>
        <p className="task-note">{t('tasks.editor.noJobsNote')}</p>
        {saveError && <p className="task-save-error" role="alert">{t('tasks.editor.saveError')}</p>}
        <div className="task-form-actions">
          <Button type="submit">{t('tasks.editor.save')}</Button>
          <Button type="button" variant="secondary" onClick={onCancel}>{t('tasks.editor.cancel')}</Button>
        </div>
      </form>
    </Surface>
  )
}
