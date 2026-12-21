import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { languages, messages, type Language, type MessageKey } from './messages'

const languageStorageKey = 'pandorx.studio.language'

function loadLanguage(): Language {
  try {
    const stored = globalThis.localStorage?.getItem(languageStorageKey)
    if (stored && (languages as readonly string[]).includes(stored)) return stored as Language
  } catch {
    // Sin almacenamiento disponible se usa el idioma por defecto.
  }
  return 'es'
}

type I18n = {
  language: Language
  setLanguage: (language: Language) => void
  t: (key: MessageKey) => string
}

const I18nContext = createContext<I18n | null>(null)

export function I18nProvider({ children }: { children: ReactNode }) {
  const [language, setLanguage] = useState<Language>(() => loadLanguage())

  useEffect(() => {
    try {
      globalThis.localStorage?.setItem(languageStorageKey, language)
    } catch {
      // Mejor esfuerzo: el idioma queda solo en memoria.
    }
  }, [language])

  const value = useMemo<I18n>(() => ({
    language,
    setLanguage,
    t: (key) => messages[language][key],
  }), [language])

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n(): I18n {
  const value = useContext(I18nContext)
  if (!value) throw new Error('useI18n must be used inside I18nProvider')
  return value
}
