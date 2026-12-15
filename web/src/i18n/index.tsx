import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import { api } from '../lib/api'
import type { ReactNode } from 'react'
import en from './locales/en.json'
import ru from './locales/ru.json'

export type Locale = 'en' | 'ru'
export type TranslateVars = Record<string, string | number>

const dictionaries: Record<Locale, Record<string, string>> = {
  en: en as Record<string, string>,
  ru: ru as Record<string, string>
}

const STORAGE_KEY = 'mail2one.locale'

function initialLocale(): Locale {
  const saved = localStorage.getItem(STORAGE_KEY)
  if (saved === 'en' || saved === 'ru') return saved
  return navigator.language.toLowerCase().startsWith('ru') ? 'ru' : 'en'
}

interface I18nValue {
  locale: Locale
  setLocale: (locale: Locale) => void
  /** Перевод ключа с подстановкой {переменных} из vars. */
  t: (key: string, vars?: TranslateVars) => string
}

const I18nContext = createContext<I18nValue | null>(null)

function interpolate(template: string, vars: TranslateVars): string {
  return template.replace(/\{(\w+)\}/g, (match: string, name: string) =>
    Object.prototype.hasOwnProperty.call(vars, name) ? String(vars[name]) : match
  )
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(initialLocale)

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next)
    localStorage.setItem(STORAGE_KEY, next)
    document.documentElement.lang = next
    // Язык — индивидуальная настройка, сохраняем в профиль.
    void api.savePreferences({ locale: next }).catch(() => undefined)
  }, [])

  // Английский всегда база. Если перевода нет, показываем английский,
  // а не пустую строку и не ключ.
  const t = useCallback(
    (key: string, vars?: TranslateVars) => {
      const template = dictionaries[locale][key] ?? dictionaries.en[key] ?? key
      return vars ? interpolate(template, vars) : template
    },
    [locale]
  )

  useEffect(() => {
    document.documentElement.lang = locale
  }, [locale])

  const value = useMemo(() => ({ locale, setLocale, t }), [locale, setLocale, t])
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n(): I18nValue {
  const value = useContext(I18nContext)
  if (!value) throw new Error('useI18n вне I18nProvider')
  return value
}
