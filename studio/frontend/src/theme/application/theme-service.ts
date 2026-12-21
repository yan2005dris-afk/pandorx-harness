import {
  createDefaultTheme,
  themeModes,
  themeTokens,
  type Theme,
  type ThemeMode,
  type ThemeOverrides,
  type ThemeToken,
} from '../domain/theme'

export const themeStorageKey = 'pandorx.studio.theme'

const hexColor = /^#[0-9a-fA-F]{6}$/
const themeFields = new Set(['schemaVersion', 'mode', 'overrides'])
const allowedTokens = new Set<string>(Object.keys(themeTokens))

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** Validates an Aurora v1 theme; anything unknown or malformed falls back to Aurora. */
export function parseTheme(input: unknown): Theme {
  if (!isRecord(input) || input.schemaVersion !== 1) return createDefaultTheme()
  if (Object.keys(input).some((field) => !themeFields.has(field))) return createDefaultTheme()

  const rawMode = input.mode === undefined ? 'system' : input.mode
  if (typeof rawMode !== 'string' || !themeModes.includes(rawMode as ThemeMode)) return createDefaultTheme()
  const mode = rawMode as ThemeMode

  const overrides: ThemeOverrides = {}
  if (input.overrides !== undefined) {
    if (!isRecord(input.overrides)) return createDefaultTheme()
    for (const [token, value] of Object.entries(input.overrides)) {
      if (!allowedTokens.has(token) || typeof value !== 'string' || !hexColor.test(value)) return createDefaultTheme()
      overrides[token as ThemeToken] = value
    }
  }

  return { schemaVersion: 1, mode, overrides }
}

export function effectiveMode(mode: ThemeMode, prefersDark: boolean): 'light' | 'dark' {
  if (mode !== 'system') return mode
  return prefersDark ? 'dark' : 'light'
}

export type ThemeVariables = Partial<Record<`--${ThemeToken}`, string>>

/** CSS custom properties for the overrides present in the theme, and nothing else. */
export function themeVariables(theme: Theme): ThemeVariables {
  const variables: ThemeVariables = {}
  for (const [token, value] of Object.entries(theme.overrides)) {
    if (value) variables[`--${token as ThemeToken}`] = value
  }
  return variables
}

export function applyTheme(theme: Theme, root: HTMLElement, prefersDark: boolean): void {
  const mode = effectiveMode(theme.mode, prefersDark)
  root.dataset.theme = mode
  root.style.colorScheme = mode
  for (const token of Object.keys(themeTokens)) root.style.removeProperty(`--${token}`)
  for (const [property, value] of Object.entries(themeVariables(theme))) {
    root.style.setProperty(property, value)
  }
}

type ThemeStorage = Pick<Storage, 'getItem' | 'setItem'>

function browserStorage(): ThemeStorage | undefined {
  try {
    return globalThis.localStorage ?? undefined
  } catch {
    return undefined
  }
}

export function loadTheme(storage: ThemeStorage | undefined = browserStorage()): Theme {
  try {
    const raw = storage?.getItem(themeStorageKey)
    return raw ? parseTheme(JSON.parse(raw)) : createDefaultTheme()
  } catch {
    return createDefaultTheme()
  }
}

export function saveTheme(theme: Theme, storage: ThemeStorage | undefined = browserStorage()): void {
  try {
    storage?.setItem(themeStorageKey, JSON.stringify(theme))
  } catch {
    // Best effort: private mode or a full quota keeps the theme in memory only.
  }
}
