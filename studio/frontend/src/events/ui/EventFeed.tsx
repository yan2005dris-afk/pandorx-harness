import { jobEventActorLabels, jobEventKindLabels, jobStateLabels, type DurableJobEvent } from '../domain/event-console'

type EventFeedProps = { events: DurableJobEvent[] }

export function EventFeed({ events }: EventFeedProps) {
  return (
    <section className="events-card" aria-labelledby="events-feed-title">
      <h3 id="events-feed-title">Feed durable</h3>
      <p className="events-card-note">Orden ascendente por cursor global. Los huecos son normales al filtrar por Job y <code>after_cursor</code> es exclusivo.</p>
      {events.length === 0 ? (
        <p className="events-feed-empty">Aún no hay eventos entregados para este Job.</p>
      ) : (
        <ol className="events-feed">
          {events.map((event) => (
            <li key={event.cursor} className={`events-event events-event--${event.kind}`}>
              <div className="events-event-head">
                <span className={`events-badge events-badge--${event.kind}`}>{jobEventKindLabels[event.kind]}</span>
                <span className="events-cursor">cursor {event.cursor}</span>
              </div>
              {event.kind === 'job_state' ? (
                <p className="events-transition">
                  <span>{event.from_state ? jobStateLabels[event.from_state] : 'inicio'}</span>
                  <span className="events-transition-arrow" aria-hidden="true">→</span>
                  <span className="events-sr-only">a</span>
                  <span>{event.state ? jobStateLabels[event.state] : 'sin estado'}</span>
                </p>
              ) : (
                <p className="events-transition events-transition--pr">PR #{event.pr_number} · {event.repository}</p>
              )}
              <dl className="events-event-meta">
                {event.actor && <div><dt>Actor</dt><dd>{jobEventActorLabels[event.actor]}</dd></div>}
                {event.cause_code && <div><dt>Causa</dt><dd><code>{event.cause_code}</code></dd></div>}
                {event.lease_generation !== undefined && <div><dt>Lease</dt><dd>{event.lease_generation}</dd></div>}
                {event.pr_sha && <div><dt>PR sha</dt><dd><code>{event.pr_sha.slice(0, 7)}</code></dd></div>}
                <div><dt>Recibido</dt><dd className="events-meta-date"><time dateTime={event.created_at}>{event.created_at}</time></dd></div>
              </dl>
              {event.pr_url && <p className="events-pr-url"><code>{event.pr_url}</code></p>}
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}
