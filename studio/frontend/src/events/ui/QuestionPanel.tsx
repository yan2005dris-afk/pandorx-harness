import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Button } from '../../shared/ui/components'
import {
  answerErrorLabels,
  answerStatusLabels,
  jobStateLabels,
  type CheckpointAnswer,
  type CheckpointQuestion,
  type DemoJob,
  type DurableJobEvent,
} from '../domain/event-console'

type QuestionPanelProps = {
  job: DemoJob
  checkpoint?: CheckpointQuestion
  event?: DurableJobEvent
  answers: CheckpointAnswer[]
  onAnswer: (selections: string[]) => void
}

export function QuestionPanel({ job, checkpoint, event, answers, onAnswer }: QuestionPanelProps) {
  const [selections, setSelections] = useState<string[]>([])
  const outcomeRef = useRef<HTMLDivElement>(null)
  const latest = answers[0]

  useEffect(() => {
    if (latest) outcomeRef.current?.focus()
  }, [latest?.id])

  if (!checkpoint) {
    return (
      <section className="events-card events-question" aria-labelledby="events-question-title">
        <h3 id="events-question-title">Checkpoint actual</h3>
        <p className="events-card-note">
          Sin pregunta vigente: el Job está en <strong>{jobStateLabels[job.state]}</strong>. La pregunta solo existe como estado actual del Job en <code>needs_input</code>, así que no hay nada que responder en esta demostración.
        </p>
      </section>
    )
  }

  function toggleOption(label: string) {
    setSelections((current) =>
      checkpoint?.multi_select
        ? current.includes(label) ? current.filter((item) => item !== label) : [...current, label]
        : [label],
    )
  }

  function submit(formEvent: FormEvent<HTMLFormElement>) {
    formEvent.preventDefault()
    onAnswer(selections)
  }

  return (
    <section className="events-card events-question" aria-labelledby="events-question-title">
      <div className="events-question-head">
        <h3 id="events-question-title">Checkpoint actual</h3>
        <span className={`events-badge events-badge--${job.state}`}>{jobStateLabels[job.state]}</span>
      </div>
      <p className="events-card-note">
        La pregunta es estado actual del Job, no contenido del evento: se une al evento <code>needs_input</code> del cursor {checkpoint.event_cursor}{event ? ` (${event.created_at})` : ''}.
      </p>
      <p className="events-question-text">{checkpoint.question}</p>
      <form className="events-answer" onSubmit={submit}>
        <fieldset>
          <legend>{checkpoint.multi_select ? 'Selecciona una o más opciones' : 'Selecciona una opción'}</legend>
          {checkpoint.options.map((option) => (
            <label key={option.label} className="events-option">
              <input
                type={checkpoint.multi_select ? 'checkbox' : 'radio'}
                name="checkpoint-option"
                value={option.label}
                checked={selections.includes(option.label)}
                onChange={() => toggleOption(option.label)}
              />
              <span className="events-option-label">{option.label}</span>
              {option.recommended && <span className="events-badge">Recomendada</span>}
            </label>
          ))}
        </fieldset>
        <Button type="submit" variant={latest ? 'secondary' : 'primary'} className="events-submit">Registrar respuesta en la demo</Button>
        {latest?.status === 'accepted' && <p className="events-card-note">La pregunta ya está respondida; un nuevo envío devolvería <code>not_respondable</code>.</p>}
      </form>
      <div
        ref={outcomeRef}
        tabIndex={-1}
        aria-live="polite"
        className={`events-outcome events-outcome--${latest?.status ?? 'pending'}`}
      >
        {latest?.status === 'accepted' ? (
          <>
            <p><strong>answer_accepted</strong> · <code>job_state: {latest.accepted?.job_state}</code> · <code>runner_status: {latest.accepted?.runner_status}</code></p>
            <p>Sin reanudación: no hay runner, el Job no se ejecuta y el feed no añade eventos. El estado del feed sigue siendo el último evento durable.</p>
          </>
        ) : latest?.status === 'error' ? (
          <>
            <p><strong>Error de respuesta</strong> · <code>{latest.error}</code>{latest.error ? `: ${answerErrorLabels[latest.error]}` : ''}</p>
            <p>El estado del Job no cambia y no se añaden eventos al feed.</p>
          </>
        ) : (
          <p>Pendiente: aún no se ha respondido en esta sesión de demostración.</p>
        )}
      </div>
      {answers.length > 1 && (
        <details className="events-answer-history">
          <summary>Historial de respuestas ({answers.length})</summary>
          <ol>
            {answers.map((answer) => (
              <li key={answer.id}>
                <span className={`events-badge events-badge--${answer.status}`}>{answerStatusLabels[answer.status]}</span>
                <span>{answer.selections.length ? answer.selections.join(', ') : 'sin selección'}</span>
                {answer.error && <code>{answer.error}</code>}
              </li>
            ))}
          </ol>
        </details>
      )}
    </section>
  )
}
