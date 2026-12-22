import type { MessageKey } from '../../shared/i18n/messages'

export const themeModes = ['system', 'light', 'dark'] as const

export type ThemeMode = (typeof themeModes)[number]

/** Semantic tokens allowlisted by Aurora v1, with their message keys. */
export const themeTokens = {
  'color-surface-canvas': 'theme.token.surfaceCanvas',
  'color-surface-raised': 'theme.token.surfaceRaised',
  'color-surface-muted': 'theme.token.surfaceMuted',
  'color-text-primary': 'theme.token.textPrimary',
  'color-text-secondary': 'theme.token.textSecondary',
  'color-accent': 'theme.token.accent',
  'color-accent-hover': 'theme.token.accentHover',
  'color-on-accent': 'theme.token.onAccent',
  'color-border': 'theme.token.border',
  'color-focus': 'theme.token.focus',
  'color-error': 'theme.token.error',
  'color-success': 'theme.token.success',
  'color-warning': 'theme.token.warning',
  'color-disabled-surface': 'theme.token.disabledSurface',
  'color-disabled-text': 'theme.token.disabledText',
} as const satisfies Record<string, MessageKey>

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
