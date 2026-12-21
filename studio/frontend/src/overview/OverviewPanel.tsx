import { useEffect, useState } from 'react'
import { Button, Surface } from '../shared/ui/components'
import type { DemoScenario, OverviewReader, OverviewResult } from './overview-reader'
import './overview.css'

const scenarios: { id: DemoScenario; label: string }[] = [
  { id: 'summary', label: 'Datos' },
  { id: 'loading', label: 'Carga' },
  { id: 'empty', label: 'Vacío' },
  { id: 'error', label: 'Error' },
]

type OverviewPanelProps = {
  reader: OverviewReader
  scenario: DemoScenario
  onScenarioChange: (scenario: DemoScenario) => void
}

export function OverviewPanel({ reader, scenario, onScenarioChange }: OverviewPanelProps) {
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
        <div><p className="eyebrow">Vista general</p><h2 id="overview-title">Tu espacio</h2></div>
        <span className="demo-tag">DATOS DE DEMOSTRACIÓN</span>
      </div>
      <div className="scenario-picker">
        <p id="scenario-label">Elige un estado de ejemplo</p>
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
              {option.label}
            </Button>
          ))}
        </div>
      </div>
      <div className={`state-panel state-panel--${result.kind}${result.kind === 'error' ? ' error-state' : ''}`} aria-live="polite" aria-busy={result.kind === 'loading'}>
        {result.kind === 'summary' && (
          <>
            <p className="eyebrow">Espacio de ejemplo</p>
            <h3>{result.workspace}</h3>
            <p>Datos sintéticos · {result.repository}</p>
            <dl className="metrics">
              <div className="metric"><dt>Perfiles de proveedor de muestra</dt><dd>{result.profiles}</dd></div>
              <div className="metric"><dt>Capacidades de muestra</dt><dd>{result.capabilities}</dd></div>
            </dl>
          </>
        )}
        {result.kind === 'loading' && <p role="status"><span className="loading-indicator" aria-hidden="true" />Cargando datos locales de demostración…</p>}
        {result.kind === 'empty' && <div role="status"><h3>No hay datos de muestra</h3><p>Este estado vacío es una vista de demostración; no se ha consultado ningún servicio.</p></div>}
        {result.kind === 'error' && <div role="alert"><h3>No se pudieron mostrar los datos de muestra</h3><p>Este error es intencional para la demostración; no se ha contactado ningún servicio.</p></div>}
      </div>
    </Surface>
  )
}