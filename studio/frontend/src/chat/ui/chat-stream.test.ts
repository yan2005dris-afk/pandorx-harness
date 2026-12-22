import { describe, expect, it } from 'vitest'

import { appendDelta, mergeMessages } from './chat-stream'

describe('appendDelta', () => {
  it('accumulates the fragments in arrival order', () => {
    let stream = ''
    for (const delta of ['Hola', ', ', 'mundo']) stream = appendDelta(stream, delta)
    expect(stream).toBe('Hola, mundo')
  })

  it('keeps the text when the fragment is empty', () => {
    expect(appendDelta('Hola', '')).toBe('Hola')
    expect(appendDelta('', '')).toBe('')
  })
})

describe('mergeMessages', () => {
  const stored = [
    { id: 'm1', role: 'user', content: 'hola' },
    { id: 'm2', role: 'assistant', content: '¿en qué te ayudo?' },
  ]

  it('returns the stored turns when there is no stream', () => {
    expect(mergeMessages(stored, '')).toEqual(stored)
  })

  it('starts the live bubble on an empty conversation', () => {
    expect(mergeMessages([], 'Hola')).toEqual([{ id: 'live-stream', role: 'assistant', content: 'Hola', live: true }])
    expect(mergeMessages([], '')).toEqual([])
  })

  it('appends the live answer after the stored turns without mutating them', () => {
    const merged = mergeMessages(stored, 'claro')
    expect(merged.map((message) => message.content)).toEqual(['hola', '¿en qué te ayudo?', 'claro'])
    expect(merged[2]).toMatchObject({ role: 'assistant', live: true })
    expect(stored).toHaveLength(2)
  })
})
