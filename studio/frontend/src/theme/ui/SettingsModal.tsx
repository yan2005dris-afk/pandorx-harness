import { useEffect, useRef, useState } from 'react'
import { Button } from '../../shared/ui/components'
import { IconClose } from '../../shared/ui/icons'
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

type SettingsCategory = 'appearance' | 'colors'

const categories: { id: SettingsCategory; label: string }[] = [
  { id: 'appearance', label: 'Apariencia' },
  { id: 'colors', label: 'Colores' },
]

function asHex(value: string): string {
  const color = value.trim().toLowerCase()
  if (/^#[0-9a-f]{6}$/.test(color)) return color
  if (/^#[0-9a-f]{3}$/.test(color)) return `#${[...color.slice(1)].map((part) => part + part).join('')}`
  const rgb = color.match(/^rgba?\((\d+),\s*(\d+),\s*(\d+)/)
  return rgb ? `#${rgb.slice(1, 4).map((channel) => Number(channel).toString(16).padStart(2, '0')).join('')}` : '#000000'
}

type SettingsModalProps = {
  theme: Theme
  onChange: (theme: Theme) => void
  onClose: () => void
}

export function SettingsModal({ theme, onChange, onClose }: SettingsModalProps) {
  const dialogRef = useRef<HTMLDialogElement>(null)
  const [category, setCategory] = useState<SettingsCategory>('appearance')
  const [currentColors, setCurrentColors] = useState<Partial<Record<ThemeToken, string>>>({})

  // `showModal` traps focus, handles Escape and restores focus on close.
  useEffect(() => {
    const dialog = dialogRef.current
    if (!dialog) return
    if (!dialog.open) dialog.showModal()
    dialog.querySelector<HTMLButtonElement>('.settings-categories button')?.focus()
  }, [])

  // App applies the theme in a layout effect, so these computed values are current.
  useEffect(() => {
    const styles = getComputedStyle(document.documentElement)
    const next: Partial<Record<ThemeToken, string>> = {}
    for (const token of Object.keys(themeTokens) as ThemeToken[]) {
      next[token] = styles.getPropertyValue(`--${token}`).trim()
    }
    setCurrentColors(next)
  }, [theme])

  function close() {
    dialogRef.current?.close()
  }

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

  const activeCategory = categories.find((item) => item.id === category) ?? categories[0]

  return (
    <dialog
      ref={dialogRef}
      className="settings-dialog"
      aria-labelledby="settings-title"
      onClose={onClose}
      onClick={(event) => {
        if (event.target === dialogRef.current) close()
      }}
    >
      <div className="settings-modal">
        <header className="settings-modal-header">
          <div>
            <p className="eyebrow">Ajustes</p>
            <h2 id="settings-title">Preferencias de Studio</h2>
            <p className="settings-hint">Se guardan en este navegador; nada se envía al harness.</p>
          </div>
          <button type="button" className="settings-close" aria-label="Cerrar ajustes" onClick={close}>
            <IconClose />
          </button>
        </header>

        <div className="settings-modal-body">
          <nav className="settings-categories" aria-label="Categorías de ajustes">
            {categories.map((item) => (
              <button
                key={item.id}
                type="button"
                aria-current={category === item.id ? 'true' : undefined}
                onClick={() => setCategory(item.id)}
              >
                {item.label}
              </button>
            ))}
          </nav>

          <div className="settings-content" role="region" aria-labelledby="settings-pane-title">
            <div className="settings-pane">
              <h3 id="settings-pane-title">{activeCategory.label}</h3>

              {category === 'appearance' ? (
                <>
                  <p className="settings-hint">
                    Elige cómo se resuelve el tema: sigue al sistema o fija claro u oscuro.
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
                </>
              ) : (
                <>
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
                </>
              )}
            </div>
          </div>
        </div>

        <footer className="settings-modal-footer">
          <Button type="button" variant="secondary" onClick={() => onChange(createDefaultTheme())}>
            Restablecer tema
          </Button>
          <Button type="button" onClick={close}>Cerrar</Button>
        </footer>
      </div>
    </dialog>
  )
}
