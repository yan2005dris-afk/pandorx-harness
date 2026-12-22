import { describe, expect, it } from 'vitest'

import { chatCommands, filterCommands } from './commands'

describe('filterCommands', () => {
  it('keeps the commands whose id starts with the prefix', () => {
    expect(filterCommands('re').map((command) => command.id)).toEqual(['resume'])
    expect(filterCommands('c').map((command) => command.id)).toEqual(['clear', 'cancel'])
  })

  it('returns every command for an empty prefix or a bare slash', () => {
    const all = chatCommands.map((command) => command.id)
    expect(filterCommands('').map((command) => command.id)).toEqual(all)
    expect(filterCommands('/').map((command) => command.id)).toEqual(all)
  })

  it('returns no matches when nothing starts with the prefix', () => {
    expect(filterCommands('zzz')).toEqual([])
  })

  it('is case-insensitive and ignores surrounding spaces and the slash', () => {
    expect(filterCommands('/AG').map((command) => command.id)).toEqual(['agent'])
    expect(filterCommands('  He ').map((command) => command.id)).toEqual(['help'])
  })
})
