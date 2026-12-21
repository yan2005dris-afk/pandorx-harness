import { useEffect, useState } from 'react'
import { Button, Surface } from '../../shared/ui/components'
import {
  createDefaultTheme,
  themeModes,
  themeTokens,
  type Theme,
  type ThemeMode,
  type ThemeToken,
} from '../domain/theme'
import './settings.css'

const modeLabels: Record<ThemeMode, string> = { system: 'Sistema', light: 'Claro', dark: 'Oscuro' }

function asHex(value: string): string {
  const color = value.trim().toLowerCase()
  if (/^#[0-9a-f]{6}$/.test(color)) return color
  if (/^#[0-9a-f]{3}$/.test(color)) return `#${[...color.slice(1)].map((part) => part + part).join('')}`
  const rgb = color.match(/^rgba?\((\d+),\s*(\d+),\s*(\d+)/)
  return rgb ? `#${rgb.slice(1, 4).map((channel) => Number(channel).toString(16).padStart(2, '0')).join('')}` : '#000000'
}

type SettingsPanelProps = {
  theme: Theme
  onChange: (theme: Theme) => void
}

export function SettingsPanel({ theme, onChange }: SettingsPanelProps) {
  const [currentColors, setCurrentColors] = useState<Partial<Record<ThemeToken, string>>>({})

  // App applies the theme in a layout effect, so these computed values are current.
  useEffect(() => {
    const styles = getComputedStyle(document.documentElement)
    const next: Partial<Record<ThemeToken, string>> = {}
    for (const token of Object.keys(themeTokens) as ThemeToken[]) {
      next[token] = styles.getPropertyValue(`--${token}`).trim()
    }
    setCurrentColors(next)
  }, [theme])

  function setMode(mode: ThemeMode) {
    onChange({ ...theme, mode })
  }

  function setOverride(token: ThemeToken, value: string) {
    onChange({ ...theme, overrides: { ...theme.overrides, [token]: value } })
  }

  function clearOverride(token: ThemeToken) {
    const overrides = { ...theme.overrides }
    delete overrides[token]
    onChange({ ...theme, overrides })
  }

  return (
    <Surface className="settings-panel" aria-labelledby="settings-title">
      <div className="panel-heading">
        <div>
          <p className="eyebrow">Ajustes</p>
          <h2 id="settings-title">Tema de la interfaz</h2>
        </div>
        <span className="demo-tag">PREFERENCIAS LOCALES</span>
      </div>
      <p className="settings-intro">
        Elige el modo y personaliza los colores. Todo se guarda en este navegador; nada se envía al harness.
      </p>

      <fieldset className="settings-group">
        <legend>Modo</legend>
        <div className="settings-mode-options">
          {themeModes.map((mode) => (
            <label key={mode} className="settings-mode">
              <input
                type="radio"
                name="theme-mode"
                value={mode}
                checked={theme.mode === mode}
                onChange={() => setMode(mode)}
              />
              <span>{modeLabels[mode]}</span>
            </label>
          ))}
        </div>
      </fieldset>

      <fieldset className="settings-group">
        <legend>Colores</legend>
        <p className="settings-hint">
          El valor mostrado es el color efectivo del modo activo. Personaliza solo los que quieras cambiar.
        </p>
        <ul className="settings-color-list">
          {(Object.keys(themeTokens) as ThemeToken[]).map((token) => {
            const label = themeTokens[token]
            const override = theme.overrides[token]
            const current = currentColors[token] || override || '#000000'
            return (
              <li key={token} className="settings-color">
                <span className="settings-color-label">{label}</span>
                <span className="settings-color-value">{override ?? current}</span>
                <span className="settings-color-actions">
                  {override ? <span className="settings-color-badge">personalizado</span> : null}
                  <input
                    type="color"
                    value={asHex(override ?? current)}
                    aria-label={`Color de ${label}`}
                    onChange={(event) => setOverride(token, event.target.value)}
                  />
                  <button
                    type="button"
                    className="settings-color-remove"
                    aria-label={`Quitar personalización de ${label}`}
                    disabled={!override}
                    onClick={() => clearOverride(token)}
                  >
                    ×
                  </button>
                </span>
              </li>
            )
          })}
        </ul>
      </fieldset>

      <div className="actions">
        <Button type="button" variant="secondary" onClick={() => onChange(createDefaultTheme())}>
          Restablecer tema
        </Button>
      </div>
    </Surface>
  )
}
