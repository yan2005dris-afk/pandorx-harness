import { useEffect, useRef, useState } from 'react'
import { Button, Surface } from '../../shared/ui/components'
import type { EventConsoleActions } from '../application/event-console'
import { checkpointEvent, cursorCheckpoint, jobStateLabels } from '../domain/event-console'
import type { EventConsoleResult, EventConsoleScenario } from '../ports/event-console-reader'
import { ConnectionPanel } from './ConnectionPanel'
import { EventFeed } from './EventFeed'
import { QuestionPanel } from './QuestionPanel'
import './events.css'

const scenarios: { id: EventConsoleScenario; label: string }[] = [
  { id: 'sample', label: 'Datos' },
  { id: 'loading', label: 'Carga' },
  { id: 'empty', label: 'Vacío' },
  { id: 'error', label: 'Error' },
]

type EventConsoleProps = {
  actions: EventConsoleActions
  scenario: EventConsoleScenario
  onScenarioChange: (scenario: EventConsoleScenario) => void
}

export function EventConsole({ actions, scenario, onScenarioChange }: EventConsoleProps) {
  const [result, setResult] = useState<EventConsoleResult>({ kind: 'loading' })
  const [selectedJobId, setSelectedJobId] = useState<string>()
  const [announcement, setAnnouncement] = useState('')
  const headingRef = useRef<HTMLHeadingElement>(null)

  useEffect(() => {
    let active = true
    void actions.read(selectedJobId).then((next) => {
      if (active) setResult(next)
    }).catch(() => {
      if (active) setResult({ kind: 'error' })
    })
    return () => { active = false }
  }, [actions, selectedJobId])

  useEffect(() => {
    headingRef.current?.focus()
  }, [scenario])

  async function answer(selections: string[]) {
    if (result.kind !== 'ready') return
    const jobId = result.snapshot.job.id
    try {
      const outcome = await actions.answer(jobId, selections)
      if (outcome.kind === 'answered') {
        setAnnouncement(outcome.answer.status === 'accepted'
          ? 'Respuesta aceptada: el Job queda en cola y sin runner; no se reanuda en la demostración.'
          : `Respuesta rechazada con el error ${outcome.answer.error}; el Job conserva su estado.`)
      }
      // Se relee del mock: la respuesta se registra fuera de la UI y el feed no cambia.
      setResult(await actions.read(jobId))
    } catch {
      setAnnouncement('No se pudo registrar la respuesta de demostración.')
    }
  }

  const currentJobId = result.kind === 'ready' ? result.snapshot.job.id : selectedJobId
  const statusMessage = result.kind === 'loading'
    ? 'Cargando eventos ficticios…'
    : result.kind === 'empty'
      ? 'No hay Jobs con eventos en este escenario.'
      : result.kind === 'error' ? '' : announcement

  return (
    <div className="events-view">
      <Surface className="events-surface" aria-labelledby="events-title">
        <div className="events-heading">
          <div>
            <p className="eyebrow">Suscripciones de Jobs</p>
            <h2 id="events-title" ref={headingRef} tabIndex={-1}>Eventos durables</h2>
            <p>Datos ficticios en memoria; recargar restaura el escenario.</p>
          </div>
          <span className="demo-tag">DATOS DE DEMOSTRACIÓN</span>
        </div>
        <div className="scenario-picker">
          <p id="events-scenario-label">Elige un estado de ejemplo</p>
          <div className="scenario-options" role="group" aria-labelledby="events-scenario-label">
            {scenarios.map((option) => (
              <Button
                key={option.id}
                type="button"
                variant="secondary"
                className="scenario-button"
                aria-pressed={scenario === option.id}
                onClick={() => { setResult({ kind: 'loading' }); setAnnouncement(''); onScenarioChange(option.id) }}
              >
                {option.label}
              </Button>
            ))}
          </div>
        </div>
        {result.kind === 'ready' ? (
          <div className="events-workspace">
            <aside className="events-side">
              <nav className="events-jobs events-card" aria-label="Jobs de demostración">
                <h3>Jobs</h3>
                <ul>
                  {result.jobs.map((job) => (
                    <li key={job.id}>
                      <button
                        type="button"
                        className="events-job"
                        aria-pressed={currentJobId === job.id}
                        onClick={() => { setSelectedJobId(job.id); setAnnouncement(`Job seleccionado: ${job.title}.`) }}
                      >
                        <span className="events-job-title">{job.title}</span>
                        <span className={`events-badge events-badge--${job.state}`}>{jobStateLabels[job.state]}</span>
                      </button>
                    </li>
                  ))}
                </ul>
              </nav>
              <ConnectionPanel connections={result.snapshot.connections} checkpoint={cursorCheckpoint(result.snapshot)} />
            </aside>
            <div className="events-main">
              <EventFeed events={result.snapshot.events} />
              <QuestionPanel
                key={result.snapshot.job.id}
                job={result.snapshot.job}
                checkpoint={result.snapshot.checkpoint}
                event={checkpointEvent(result.snapshot)}
                answers={result.snapshot.answers}
                onAnswer={(selections) => { void answer(selections) }}
              />
              <p className="events-note">El evento durable no transporta la pregunta del checkpoint: la pregunta es estado actual del Job y se consulta aparte.</p>
            </div>
          </div>
        ) : (
          <div className={`events-state events-state--${result.kind}`} aria-live="polite" aria-busy={result.kind === 'loading'}>
            <p>{result.kind === 'error' ? 'Este error es intencional; no se ha consultado ningún servicio.' : result.kind === 'empty' ? 'No hay eventos en este escenario. Puedes cambiar el estado de demostración.' : 'La carga queda detenida de forma intencional en este escenario.'}</p>
          </div>
        )}
      </Surface>
      <p className="events-announcement" role="status">{statusMessage}</p>
      <p className="events-announcement" role="alert">{result.kind === 'error' ? 'No se pudieron cargar los eventos de demostración.' : ''}</p>
    </div>
  )
}
