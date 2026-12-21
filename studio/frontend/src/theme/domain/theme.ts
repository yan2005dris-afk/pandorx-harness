export const themeModes = ['system', 'light', 'dark'] as const

export type ThemeMode = (typeof themeModes)[number]

/** Semantic tokens allowlisted by Aurora v1, with their Spanish labels. */
export const themeTokens = {
  'color-surface-canvas': 'Lienzo',
  'color-surface-raised': 'Superficie elevada',
  'color-surface-muted': 'Superficie atenuada',
  'color-text-primary': 'Texto primario',
  'color-text-secondary': 'Texto secundario',
  'color-accent': 'Acento',
  'color-accent-hover': 'Acento al pasar',
  'color-on-accent': 'Texto sobre acento',
  'color-border': 'Borde',
  'color-focus': 'Foco',
  'color-error': 'Error',
  'color-success': 'Éxito',
  'color-warning': 'Aviso',
  'color-disabled-surface': 'Superficie deshabilitada',
  'color-disabled-text': 'Texto deshabilitado',
} as const

export type ThemeToken = keyof typeof themeTokens

export type ThemeOverrides = Partial<Record<ThemeToken, string>>

export type Theme = {
  schemaVersion: 1
  mode: ThemeMode
  overrides: ThemeOverrides
}

export function createDefaultTheme(): Theme {
  return { schemaVersion: 1, mode: 'system', overrides: {} }
}
