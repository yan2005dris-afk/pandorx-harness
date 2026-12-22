import { useEffect, useState } from 'react'
import { useI18n } from '../shared/i18n/I18nProvider'
import type { MessageKey } from '../shared/i18n/messages'
import { Button, Surface } from '../shared/ui/components'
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
}

export function OverviewPanel({ reader, scenario, onScenarioChange }: OverviewPanelProps) {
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
        <div><p className="eyebrow">{t('overview.eyebrow')}</p><h2 id="overview-title">{t('overview.title')}</h2></div>
        <span className="demo-tag">{t('overview.demoTag')}</span>
      </div>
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
      <div className={`state-panel state-panel--${result.kind}${result.kind === 'error' ? ' error-state' : ''}`} aria-live="polite" aria-busy={result.kind === 'loading'}>
        {result.kind === 'summary' && (
          <>
            <p className="eyebrow">{t('overview.summary.eyebrow')}</p>
            <h3>{result.workspace}</h3>
            <p>{t('overview.summary.data').replace('{repository}', result.repository)}</p>
            <dl className="metrics">
              <div className="metric"><dt>{t('overview.summary.profiles')}</dt><dd>{result.profiles}</dd></div>
              <div className="metric"><dt>{t('overview.summary.capabilities')}</dt><dd>{result.capabilities}</dd></div>
            </dl>
          </>
        )}
        {result.kind === 'loading' && <p role="status"><span className="loading-indicator" aria-hidden="true" />{t('overview.loading')}</p>}
        {result.kind === 'empty' && <div role="status"><h3>{t('overview.empty.title')}</h3><p>{t('overview.empty.body')}</p></div>}
        {result.kind === 'error' && <div role="alert"><h3>{t('overview.error.title')}</h3><p>{t('overview.error.body')}</p></div>}
      </div>
    </Surface>
  )
}
