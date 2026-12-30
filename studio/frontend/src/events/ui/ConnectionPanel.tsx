import { useI18n } from '../../shared/i18n/I18nProvider'
import { Badge, Card } from '../../shared/ui/components'
import {
  subscriptionErrorOriginLabelKeys,
  subscriptionStateLabelKeys,
  type JobConnection,
} from '../domain/event-console'

type ConnectionPanelProps = { connections: JobConnection[]; checkpoint: number }

export function ConnectionPanel({ connections, checkpoint }: ConnectionPanelProps) {
  const { t } = useI18n()
  return (
    <Card className="events-card" aria-labelledby="events-connection-title">
      <h3 id="events-connection-title">{t('events.connection.title')}</h3>
      <p className="events-card-note">
        {t('events.connection.noteBefore')} <code>pandorx.job-subscription</code>{t('events.connection.noteAfter')}
      </p>
      <ul className="events-connections">
        {connections.map((connection) => (
          <li key={connection.request_id} className={`events-connection events-connection--${connection.state}`}>
            <div className="events-connection-head">
              <Badge tone={connection.state === 'accepted' ? 'success' : connection.state === 'error' ? 'error' : connection.state === 'pending' ? 'warning' : 'neutral'}>{t(subscriptionStateLabelKeys[connection.state])}</Badge>
              <code className="events-request-id">{connection.request_id}</code>
            </div>
            <dl>
              <div><dt>{t('events.connection.job')}</dt><dd>{connection.job_id}</dd></div>
              <div><dt>{t('events.connection.subscription')}</dt><dd>{connection.subscription_id ?? t('events.connection.unassigned')}</dd></div>
              <div><dt>after_cursor</dt><dd>{connection.after_cursor}</dd></div>
              {connection.error && (
                <div><dt>{t('events.connection.error')}</dt><dd><code>{connection.error.code}</code> · {t(subscriptionErrorOriginLabelKeys[connection.error.origin])}</dd></div>
              )}
            </dl>
          </li>
        ))}
      </ul>
      <p className="events-checkpoint">
        <strong>{t('events.connection.checkpoint').replace('{checkpoint}', String(checkpoint))}</strong>{' '}
        {t('events.connection.checkpointNoteBefore')} <code>after_cursor = {checkpoint}</code>{t('events.connection.checkpointNoteAfter')}
      </p>
    </Card>
  )
}
