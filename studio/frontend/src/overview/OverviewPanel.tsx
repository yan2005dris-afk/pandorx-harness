import { useEffect, useState } from 'react'
import { useI18n } from '../shared/i18n/I18nProvider'
import type { MessageKey } from '../shared/i18n/messages'
import { Badge, Button, EmptyState, Surface } from '../shared/ui/components'
import type { DemoScenario, OverviewReader, OverviewResult } from './overview-reader'
import './overview.css'

const scenarios: { id: DemoScenario; label: MessageKey }[] = [
  { id: 'summary', label: 'overview.scenario.summary' },
  { id: 'loading', label: 'overview.scenario.loading' },
  { id: 'empty', label: 'overview.scenario.empty' },
  { id: 'error', label: 'overview.scenario.error' },
]

type OverviewPanelProps = {
  reader: OverviewReader
  scenario: DemoScenario
  onScenarioChange: (scenario: DemoScenario) => void
  hasWorkspace?: boolean
}

export function OverviewPanel({ reader, scenario, onScenarioChange, hasWorkspace = false }: OverviewPanelProps) {
  const { t } = useI18n()
  const [result, setResult] = useState<OverviewResult>({ kind: 'loading' })

  useEffect(() => {
    let active = true
    setResult({ kind: 'loading' })
    void reader.read().then((next) => {
      if (active) setResult(next)
    }).catch(() => {
      if (active) setResult({ kind: 'error' })
    })
    return () => { active = false }
  }, [reader])

  return (
    <Surface className="overview-card" aria-labelledby="overview-title">
      <div className="panel-heading">
        <h2 id="overview-title">{t('overview.title')}</h2>
        <Badge tone="neutral">{t('overview.demoTag')}</Badge>
      </div>
      {!hasWorkspace && (
        <div className="scenario-picker">
          <p id="scenario-label">{t('overview.scenario.label')}</p>
          <div className="scenario-options" role="group" aria-labelledby="scenario-label">
            {scenarios.map((option) => (
              <Button
                key={option.id}
                type="button"
                variant="secondary"
                className="scenario-button"
                aria-pressed={scenario === option.id}
                onClick={() => onScenarioChange(option.id)}
              >
                {t(option.label)}
              </Button>
            ))}
          </div>
        </div>
      )}
      {result.kind === 'summary' ? (
        <div className="overview-summary">
            <p className="eyebrow">{t('overview.summary.eyebrow')}</p>
            <h3>{result.workspace}</h3>
            <p>{t('overview.summary.data').replace('{repository}', result.repository)}</p>
            <dl className="metrics">
              <div className="metric"><dt>{t('overview.summary.profiles')}</dt><dd>{result.profiles}</dd></div>
              <div className="metric"><dt>{t('overview.summary.capabilities')}</dt><dd>{result.capabilities}</dd></div>
            </dl>
        </div>
      ) : (
        <EmptyState
          className={`overview-state overview-state--${result.kind}`}
          title={result.kind === 'loading' ? t('overview.loading') : result.kind === 'empty' ? t('overview.empty.title') : t('overview.error.title')}
          description={result.kind === 'empty' ? t('overview.empty.body') : result.kind === 'error' ? t('overview.error.body') : undefined}
          role={result.kind === 'error' ? 'alert' : 'status'}
          aria-live={result.kind === 'error' ? 'assertive' : 'polite'}
          aria-busy={result.kind === 'loading'}
        />
      )}
    </Surface>
  )
}
