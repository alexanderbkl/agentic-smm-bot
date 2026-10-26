"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { useAuth } from "@/contexts/auth-context";
import { ME_REFRESH_EVENT } from "@/hooks/use-me";
import { apiFetch } from "@/lib/api";
import { DEFAULT_LANGUAGE, dictionaries, isLanguage, translate, type Language, type TranslationKey, type TranslationVars } from "@/lib/i18n";
import type { MeResponse } from "@/types/api";

const LANGUAGE_STORAGE_KEY = "smm.language";

type I18nContextValue = {
  language: Language;
  /** User's preferred IANA time zone from /me (null until known). */
  timeZone: string | null;
  setLanguage: (language: Language) => void;
  setTimeZone: (timeZone: string) => void;
  t: (key: TranslationKey, vars?: TranslationVars) => string;
};

const I18nContext = createContext<I18nContextValue | undefined>(undefined);

function detectInitialLanguage(): Language {
  if (typeof window === "undefined") {
    return DEFAULT_LANGUAGE;
  }
  const stored = window.localStorage.getItem(LANGUAGE_STORAGE_KEY);
  if (isLanguage(stored)) {
    return stored;
  }
  const browser = window.navigator.language?.slice(0, 2).toLowerCase();
  return isLanguage(browser) ? browser : DEFAULT_LANGUAGE;
}

export function I18nProvider({ children }: { children: React.ReactNode }) {
  const { isAuthenticated, isHydrated } = useAuth();
  const [language, setLanguageState] = useState<Language>(DEFAULT_LANGUAGE);
  const [timeZone, setTimeZone] = useState<string | null>(null);

  const setLanguage = useCallback((next: Language) => {
    setLanguageState(next);
    window.localStorage.setItem(LANGUAGE_STORAGE_KEY, next);
  }, []);

  useEffect(() => {
    setLanguageState(detectInitialLanguage());
  }, []);

  useEffect(() => {
    document.documentElement.lang = language;
  }, [language]);

  // /me is only requested when signed in: a 401 would bounce public pages to /login.
  useEffect(() => {
    if (!isHydrated || !isAuthenticated) {
      return undefined;
    }
    let active = true;
    const load = async () => {
      try {
        const me = await apiFetch<MeResponse>("/me");
        if (!active || !me) {
          return;
        }
        if (isLanguage(me.preferred_language)) {
          setLanguage(me.preferred_language);
        }
        if (me.timezone) {
          setTimeZone(me.timezone);
        }
      } catch {
        // Keep local preferences when /me is unavailable.
      }
    };
    void load();
    const onRefresh = () => void load();
    window.addEventListener(ME_REFRESH_EVENT, onRefresh);
    return () => {
      active = false;
      window.removeEventListener(ME_REFRESH_EVENT, onRefresh);
    };
  }, [isAuthenticated, isHydrated, setLanguage]);

  const t = useCallback(
    (key: TranslationKey, vars?: TranslationVars) => translate(dictionaries[language], key, vars),
    [language],
  );

  const value = useMemo(
    () => ({ language, timeZone, setLanguage, setTimeZone, t }),
    [language, setLanguage, t, timeZone],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n() {
  const context = useContext(I18nContext);
  if (!context) {
    throw new Error("useI18n must be used within I18nProvider");
  }
  return context;
}

export function useT() {
  return useI18n().t;
}
