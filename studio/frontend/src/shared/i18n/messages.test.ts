import { describe, expect, it } from 'vitest'
import { languages, messages } from './messages'

describe('message catalog', () => {
  it('has every language with the same keys as Spanish', () => {
    const reference = Object.keys(messages.es).sort()
    for (const language of languages) {
      expect(Object.keys(messages[language]).sort(), language).toEqual(reference)
    }
  })

  it('has no empty messages', () => {
    for (const language of languages) {
      for (const [key, value] of Object.entries(messages[language])) {
        expect(value.trim(), `${language}.${key}`).not.toBe('')
      }
    }
  })
})
