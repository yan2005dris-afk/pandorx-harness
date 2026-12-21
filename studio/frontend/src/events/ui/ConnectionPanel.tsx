import { subscriptionErrorOriginLabels, subscriptionStateLabels, type JobConnection } from '../domain/event-console'

type ConnectionPanelProps = { connections: JobConnection[]; checkpoint: number }

export function ConnectionPanel({ connections, checkpoint }: ConnectionPanelProps) {
  return (
    <section className="events-card" aria-labelledby="events-connection-title">
      <h3 id="events-connection-title">Conexión de suscripción</h3>
      <p className="events-card-note">Envelope v1 <code>pandorx.job-subscription</code>; la sesión más reciente aparece primero.</p>
      <ul className="events-connections">
        {connections.map((connection) => (
          <li key={connection.request_id} className={`events-connection events-connection--${connection.state}`}>
            <div className="events-connection-head">
              <span className={`events-badge events-badge--${connection.state}`}>{subscriptionStateLabels[connection.state]}</span>
              <code className="events-request-id">{connection.request_id}</code>
            </div>
            <dl>
              <div><dt>Job</dt><dd>{connection.job_id}</dd></div>
              <div><dt>Suscripción</dt><dd>{connection.subscription_id ?? 'sin asignar'}</dd></div>
              <div><dt>after_cursor</dt><dd>{connection.after_cursor}</dd></div>
              {connection.error && (
                <div><dt>Error</dt><dd><code>{connection.error.code}</code> · {subscriptionErrorOriginLabels[connection.error.origin]}</dd></div>
              )}
            </dl>
          </li>
        ))}
      </ul>
      <p className="events-checkpoint"><strong>Cursor de reanudación: {checkpoint}</strong> (exclusivo: se reanudaría con <code>after_cursor = {checkpoint}</code>, el último evento realmente recibido).</p>
    </section>
  )
}
