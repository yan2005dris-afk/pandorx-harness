import { useEffect, useRef, type RefObject } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Button } from '../../shared/ui/components'
import { IconClose } from '../../shared/ui/icons'
import { taskStatusLabelKeys, type Task } from '../domain/task'

type TaskDetailProps = {
  task: Task
  headingRef: RefObject<HTMLHeadingElement>
  readOnly?: boolean
  onBack: () => void
  onEdit: () => void
}

export function TaskDetail({ task, headingRef, readOnly = false, onBack, onEdit }: TaskDetailProps) {
  const { t } = useI18n()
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
          <button type="button" className="task-dialog-close" aria-label={t('tasks.detail.close')} onClick={close}>
            <IconClose />
          </button>
        </header>
        <div className="task-dialog-body">
          <dl className="task-metadata">
            <div><dt>{t('tasks.field.status')}</dt><dd><span className={`task-status task-status--${task.status}`}><span className="task-status-dot" aria-hidden="true" />{t(taskStatusLabelKeys[task.status])}</span></dd></div>
            <div><dt>{t('tasks.detail.approval')}</dt><dd>{t('tasks.detail.approvalNone')}</dd></div>
          </dl>
          <section className="task-detail-section">
            <h3>{t('tasks.field.description')}</h3>
            <p>{task.description || t('tasks.detail.noDescription')}</p>
          </section>
          <section className="task-detail-section">
            <h3>{t('tasks.detail.criteria')}</h3>
            {task.criteria.length ? <ul>{task.criteria.map((criterion) => <li key={criterion}>{criterion}</li>)}</ul> : <p>{t('tasks.detail.noCriteria')}</p>}
          </section>
          <p className="task-note">{readOnly ? t('tasks.detail.readOnlyNote') : t('tasks.detail.demoNote')}</p>
        </div>
        <footer className="task-dialog-footer">
          <Button type="button" variant="secondary" onClick={close}>{t('tasks.detail.closeButton')}</Button>
          {!readOnly && <Button type="button" onClick={onEdit}>{t('tasks.detail.edit')}</Button>}
        </footer>
      </div>
    </dialog>
  )
}
