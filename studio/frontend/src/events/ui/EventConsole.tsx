import { useEffect, useRef, useState } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import type { MessageKey } from '../../shared/i18n/messages'
import { Badge, Button, Card, EmptyState } from '../../shared/ui/components'
import type { EventConsoleActions } from '../application/event-console'
import { checkpointEvent, cursorCheckpoint, jobStateLabelKeys } from '../domain/event-console'
import type { EventConsoleResult, EventConsoleScenario } from '../ports/event-console-reader'
import { ConnectionPanel } from './ConnectionPanel'
import { EventFeed } from './EventFeed'
import { QuestionPanel } from './QuestionPanel'
import './events.css'

const scenarios: { id: EventConsoleScenario; label: MessageKey }[] = [
  { id: 'sample', label: 'events.scenario.sample' },
  { id: 'loading', label: 'events.scenario.loading' },
  { id: 'empty', label: 'events.scenario.empty' },
  { id: 'error', label: 'events.scenario.error' },
]

type EventConsoleProps = {
  actions: EventConsoleActions
  scenario: EventConsoleScenario
  onScenarioChange: (scenario: EventConsoleScenario) => void
}

export function EventConsole({ actions, scenario, onScenarioChange }: EventConsoleProps) {
  const { t } = useI18n()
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
          ? t('events.answer.accepted')
          : t('events.answer.rejected').replace('{code}', String(outcome.answer.error)))
      }
      // Se relee del mock: la respuesta se registra fuera de la UI y el feed no cambia.
      setResult(await actions.read(jobId))
    } catch {
      setAnnouncement(t('events.answer.registerError'))
    }
  }

  const currentJobId = result.kind === 'ready' ? result.snapshot.job.id : selectedJobId
  const statusMessage = result.kind === 'loading'
    ? t('events.status.loading')
    : result.kind === 'empty'
      ? t('events.status.empty')
      : result.kind === 'error' ? '' : announcement

  return (
    <div className="events-view">
      <section className="events-surface" aria-labelledby="events-title">
        <div className="events-heading">
          <div>
            <h2 id="events-title" ref={headingRef} tabIndex={-1}>{t('events.title')}</h2>
            <p>{t('events.description')}</p>
          </div>
          <Badge className="demo-tag" tone="neutral">{t('events.demoTag')}</Badge>
        </div>
        <div className="scenario-picker">
          <p id="events-scenario-label">{t('events.scenario.label')}</p>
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
                {t(option.label)}
              </Button>
            ))}
          </div>
        </div>
        {result.kind === 'ready' ? (
          <div className="events-workspace">
            <aside className="events-side">
              <Card className="events-jobs events-card">
                <nav aria-label={t('events.jobsNav')}>
                  <h3>{t('events.jobsTitle')}</h3>
                  <ul>
                    {result.jobs.map((job) => (
                      <li key={job.id}>
                        <button
                          type="button"
                          className="events-job"
                          aria-pressed={currentJobId === job.id}
                          onClick={() => { setSelectedJobId(job.id); setAnnouncement(t('events.jobSelected').replace('{title}', job.title)) }}
                        >
                          <span className="events-job-title">{job.title}</span>
                          <Badge tone={job.state === 'done' || job.state === 'cancelled' ? 'success' : job.state === 'failed' || job.state === 'expired' || job.state === 'skipped' ? 'error' : job.state === 'running' ? 'accent' : job.state === 'queued' || job.state === 'needs_input' || job.state === 'awaiting_review_approval' ? 'warning' : 'neutral'}>{t(jobStateLabelKeys[job.state])}</Badge>
                        </button>
                      </li>
                    ))}
                  </ul>
                </nav>
              </Card>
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
              <p className="events-note">{t('events.checkpointNote')}</p>
            </div>
          </div>
        ) : (
          <EmptyState
            className={`events-state events-state--${result.kind}`}
            title={result.kind === 'error' ? t('events.state.error') : result.kind === 'empty' ? t('events.state.empty') : t('events.state.loading')}
            description={result.kind === 'error' ? t('events.loadError') : undefined}
            aria-live="polite"
            aria-busy={result.kind === 'loading'}
          />
        )}
      </section>
      <p className="events-announcement" role="status">{statusMessage}</p>
      <p className="events-announcement" role="alert">{result.kind === 'error' ? t('events.loadError') : ''}</p>
    </div>
  )
}
