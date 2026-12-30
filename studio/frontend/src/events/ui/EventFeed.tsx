import { useI18n } from '../../shared/i18n/I18nProvider'
import { Badge, Card, EmptyState } from '../../shared/ui/components'
import {
  jobEventActorLabelKeys,
  jobEventKindLabelKeys,
  jobStateLabelKeys,
  type DurableJobEvent,
} from '../domain/event-console'

type EventFeedProps = { events: DurableJobEvent[] }

export function EventFeed({ events }: EventFeedProps) {
  const { t } = useI18n()
  return (
    <Card className="events-card" aria-labelledby="events-feed-title">
      <h3 id="events-feed-title">{t('events.feed.title')}</h3>
      <p className="events-card-note">
        {t('events.feed.noteBefore')} <code>after_cursor</code> {t('events.feed.noteAfter')}
      </p>
      {events.length === 0 ? (
        <EmptyState className="events-feed-empty" title={t('events.feed.empty')} role="status" />
      ) : (
        <ol className="events-feed">
          {events.map((event) => (
            <li key={event.cursor} className={`events-event events-event--${event.kind}`}>
              <div className="events-event-head">
                <Badge tone={event.kind === 'pr_published' ? 'success' : 'accent'}>{t(jobEventKindLabelKeys[event.kind])}</Badge>
                <span className="events-cursor">{t('events.feed.cursor').replace('{cursor}', String(event.cursor))}</span>
              </div>
              {event.kind === 'job_state' ? (
                <p className="events-transition">
                  <span>{event.from_state ? t(jobStateLabelKeys[event.from_state]) : t('events.feed.start')}</span>
                  <span className="events-transition-arrow" aria-hidden="true">→</span>
                  <span className="events-sr-only">{t('events.feed.to')}</span>
                  <span>{event.state ? t(jobStateLabelKeys[event.state]) : t('events.feed.noState')}</span>
                </p>
              ) : (
                <p className="events-transition events-transition--pr">
                  {t('events.feed.pr')
                    .replace('{number}', String(event.pr_number ?? ''))
                    .replace('{repository}', event.repository ?? '')}
                </p>
              )}
              <dl className="events-event-meta">
                {event.actor && <div><dt>{t('events.feed.actor')}</dt><dd>{t(jobEventActorLabelKeys[event.actor])}</dd></div>}
                {event.cause_code && <div><dt>{t('events.feed.cause')}</dt><dd><code>{event.cause_code}</code></dd></div>}
                {event.lease_generation !== undefined && <div><dt>{t('events.feed.lease')}</dt><dd>{event.lease_generation}</dd></div>}
                {event.pr_sha && <div><dt>{t('events.feed.prSha')}</dt><dd><code>{event.pr_sha.slice(0, 7)}</code></dd></div>}
                <div><dt>{t('events.feed.received')}</dt><dd className="events-meta-date"><time dateTime={event.created_at}>{event.created_at}</time></dd></div>
              </dl>
              {event.pr_url && <p className="events-pr-url"><code>{event.pr_url}</code></p>}
            </li>
          ))}
        </ol>
      )}
    </Card>
  )
}
