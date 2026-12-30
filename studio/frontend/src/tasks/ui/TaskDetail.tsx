import { useI18n } from '../../shared/i18n/I18nProvider'
import { Badge, Button, Dialog } from '../../shared/ui/components'
import { taskStatusLabelKeys, type Task } from '../domain/task'

type TaskDetailProps = {
  task: Task
  readOnly?: boolean
  onBack: () => void
  onEdit: () => void
}

export function TaskDetail({ task, readOnly = false, onBack, onEdit }: TaskDetailProps) {
  const { t } = useI18n()

  return (
    <Dialog
      open
      onOpenChange={(open) => { if (!open) onBack() }}
      title={task.title}
      description={task.summary || undefined}
      closeLabel={t('tasks.detail.close')}
      className="task-detail-dialog"
    >
      <div className="task-dialog-body">
        <dl className="task-metadata">
          <div><dt>{t('tasks.field.status')}</dt><dd><Badge tone={task.status === 'done' ? 'success' : task.status === 'review' ? 'accent' : task.status === 'progress' ? 'warning' : 'neutral'} dot>{t(taskStatusLabelKeys[task.status])}</Badge></dd></div>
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
        <Button type="button" variant="secondary" onClick={onBack}>{t('tasks.detail.closeButton')}</Button>
        {!readOnly && <Button type="button" onClick={onEdit}>{t('tasks.detail.edit')}</Button>}
      </footer>
    </Dialog>
  )
}
