import { describe, expect, it } from 'vitest'
import { createDefaultTheme, themeTokens, type Theme } from './domain/theme'
import { effectiveMode, parseTheme, themeVariables } from './application/theme-service'

const complete: Theme = {
  schemaVersion: 1,
  mode: 'dark',
  overrides: { 'color-accent': '#9aa5f2', 'color-focus': '#aab3ff' },
}

describe('parseTheme', () => {
  it('accepts the minimal theme and defaults mode and overrides', () => {
    expect(parseTheme({ schemaVersion: 1 })).toEqual(createDefaultTheme())
  })

  it('accepts a complete theme with allowlisted overrides', () => {
    expect(parseTheme(complete)).toEqual(complete)
  })

  it('rejects unknown top-level fields', () => {
    expect(parseTheme({ schemaVersion: 1, name: 'custom' })).toEqual(createDefaultTheme())
  })

  it('rejects tokens outside the allowlist', () => {
    expect(parseTheme({ schemaVersion: 1, overrides: { 'color-background': '#ffffff' } })).toEqual(createDefaultTheme())
  })

  it('rejects invalid hex colors', () => {
    for (const value of ['red', '#fff', '#gggggg', 'rgb(0,0,0)', '#1234567']) {
      expect(parseTheme({ schemaVersion: 1, overrides: { 'color-accent': value } })).toEqual(createDefaultTheme())
    }
  })

  it('rejects unknown modes', () => {
    expect(parseTheme({ schemaVersion: 1, mode: 'sepia' })).toEqual(createDefaultTheme())
    expect(parseTheme({ schemaVersion: 1, mode: null })).toEqual(createDefaultTheme())
  })

  it('rejects other schema versions', () => {
    expect(parseTheme({ schemaVersion: 2 })).toEqual(createDefaultTheme())
    expect(parseTheme({ mode: 'dark' })).toEqual(createDefaultTheme())
  })

  it('falls back for non-object input', () => {
    for (const value of [null, undefined, 'theme', [], 1]) {
      expect(parseTheme(value)).toEqual(createDefaultTheme())
    }
  })

  it('rejects non-object overrides and non-string values', () => {
    expect(parseTheme({ schemaVersion: 1, overrides: [] })).toEqual(createDefaultTheme())
    expect(parseTheme({ schemaVersion: 1, overrides: { 'color-accent': 12 } })).toEqual(createDefaultTheme())
  })

  it('keeps every allowlisted token', () => {
    const overrides = Object.fromEntries(Object.keys(themeTokens).map((token) => [token, '#123abc']))
    expect(parseTheme({ schemaVersion: 1, overrides })).toEqual({ schemaVersion: 1, mode: 'system', overrides })
  })
})

describe('effectiveMode', () => {
  it('resolves system against prefers-color-scheme', () => {
    expect(effectiveMode('system', true)).toBe('dark')
    expect(effectiveMode('system', false)).toBe('light')
  })

  it('keeps explicit modes', () => {
    expect(effectiveMode('light', true)).toBe('light')
    expect(effectiveMode('dark', false)).toBe('dark')
  })
})

describe('themeVariables', () => {
  it('maps only the overrides present in the theme', () => {
    expect(themeVariables({ ...complete, mode: 'system' })).toEqual({
      '--color-accent': '#9aa5f2',
      '--color-focus': '#aab3ff',
    })
  })

  it('is empty without overrides', () => {
    expect(themeVariables(createDefaultTheme())).toEqual({})
  })
})
