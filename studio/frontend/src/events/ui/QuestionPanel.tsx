import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useI18n } from '../../shared/i18n/I18nProvider'
import { Badge, Button, Card, EmptyState } from '../../shared/ui/components'
import {
  answerErrorLabelKeys,
  answerStatusLabelKeys,
  jobStateLabelKeys,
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
  const { t } = useI18n()
  const [selections, setSelections] = useState<string[]>([])
  const outcomeRef = useRef<HTMLDivElement>(null)
  const latest = answers[0]
  const waitingForHuman = job.state === 'needs_input' || job.state === 'awaiting_review_approval'
  const stateTone = job.state === 'done' || job.state === 'cancelled' ? 'success' : job.state === 'failed' || job.state === 'expired' || job.state === 'skipped' ? 'error' : job.state === 'running' ? 'accent' : waitingForHuman || job.state === 'queued' ? 'warning' : 'neutral'

  useEffect(() => {
    if (latest) outcomeRef.current?.focus()
  }, [latest?.id])

  if (!checkpoint || job.state === 'awaiting_review_approval') {
    return (
      <EmptyState
        className={`events-question events-question--empty${waitingForHuman ? ' events-question--checkpoint' : ''}`}
        title={t('events.question.title')}
        description={<>{t('events.question.noneBefore')} <strong>{t(jobStateLabelKeys[job.state])}</strong>{t('events.question.noneAfter')} <code>needs_input</code>{t('events.question.noneTail')}</>}
        action={waitingForHuman ? <Badge tone={stateTone}>{t(jobStateLabelKeys[job.state])}</Badge> : undefined}
      />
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
    <Card className={`events-card events-question${waitingForHuman ? ' events-question--checkpoint' : ''}`} aria-labelledby="events-question-title">
      <div className="events-question-head">
        <h3 id="events-question-title">{t('events.question.title')}</h3>
        <Badge tone={stateTone}>{t(jobStateLabelKeys[job.state])}</Badge>
      </div>
      <p className="events-card-note">
        {t('events.question.noteBefore')} <code>needs_input</code> {t('events.question.noteAfter').replace('{cursor}', String(checkpoint.event_cursor))}{event ? ` (${event.created_at})` : ''}.
      </p>
      <p className="events-question-text">{checkpoint.question}</p>
      <form className="events-answer" onSubmit={submit}>
        <fieldset>
          <legend>{checkpoint.multi_select ? t('events.question.multiLegend') : t('events.question.singleLegend')}</legend>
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
              {option.recommended && <Badge className="events-recommended" tone="accent">{t('events.question.recommended')}</Badge>}
            </label>
          ))}
        </fieldset>
        <Button type="submit" variant={latest ? 'secondary' : 'primary'} className="events-submit">{t('events.question.submit')}</Button>
        {latest?.status === 'accepted' && <p className="events-card-note">{t('events.question.answered')} <code>not_respondable</code>.</p>}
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
            <p>{t('events.question.acceptedNote')}</p>
          </>
        ) : latest?.status === 'error' ? (
          <>
            <p><strong>{t('events.question.errorTitle')}</strong> · <code>{latest.error}</code>{latest.error ? `: ${t(answerErrorLabelKeys[latest.error])}` : ''}</p>
            <p>{t('events.question.errorNote')}</p>
          </>
        ) : (
          <p>{t('events.question.pending')}</p>
        )}
      </div>
      {answers.length > 1 && (
        <details className="events-answer-history">
          <summary>{t('events.question.history').replace('{count}', String(answers.length))}</summary>
          <ol>
            {answers.map((answer) => (
              <li key={answer.id}>
                <Badge tone={answer.status === 'accepted' ? 'success' : answer.status === 'error' ? 'error' : 'warning'}>{t(answerStatusLabelKeys[answer.status])}</Badge>
                <span>{answer.selections.length ? answer.selections.join(', ') : t('events.question.noSelection')}</span>
                {answer.error && <code>{answer.error}</code>}
              </li>
            ))}
          </ol>
        </details>
      )}
    </Card>
  )
}
