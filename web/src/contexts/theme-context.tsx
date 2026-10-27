"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useSyncExternalStore } from "react";
import { THEME_STORAGE_KEY } from "@/lib/auth";
import { DARK_MEDIA_QUERY, isThemePreference, type ThemePreference } from "@/lib/theme";

export type { ThemePreference };
type ThemeMode = "dark" | "light";

type ThemeContextValue = {
  /** The user's choice; "system" follows prefers-color-scheme. */
  preference: ThemePreference;
  /** The theme actually applied to the page. */
  mode: ThemeMode;
  setPreference: (preference: ThemePreference) => void;
  toggleMode: () => void;
};

const ThemeContext = createContext<ThemeContextValue | undefined>(undefined);
const THEME_CHANGED_EVENT = "smm:theme-changed";
const DARK_QUERY = DARK_MEDIA_QUERY;
// Used when localStorage is unavailable (e.g. blocked storage) so changes still apply to this tab.
let memoryPreference: ThemePreference = "system";

function readPreference(): ThemePreference {
  try {
    const stored = window.localStorage.getItem(THEME_STORAGE_KEY);
    return isThemePreference(stored) ? stored : "system";
  } catch {
    return memoryPreference;
  }
}

function subscribePreference(onChange: () => void) {
  const onStorage = (event: StorageEvent) => {
    if (event.key === THEME_STORAGE_KEY) {
      onChange();
    }
  };
  window.addEventListener("storage", onStorage);
  window.addEventListener(THEME_CHANGED_EVENT, onChange);
  return () => {
    window.removeEventListener("storage", onStorage);
    window.removeEventListener(THEME_CHANGED_EVENT, onChange);
  };
}

function readSystemDark() {
  return typeof window.matchMedia === "function" && window.matchMedia(DARK_QUERY).matches;
}

function subscribeSystemDark(onChange: () => void) {
  if (typeof window.matchMedia !== "function") {
    return () => undefined;
  }
  const query = window.matchMedia(DARK_QUERY);
  query.addEventListener("change", onChange);
  return () => query.removeEventListener("change", onChange);
}

export function ThemeProvider({ children }: { children: React.ReactNode }) {
  // Server snapshots match the server-rendered markup (system → light);
  // React re-renders with the real values right after hydration.
  const preference = useSyncExternalStore(subscribePreference, readPreference, () => "system" as ThemePreference);
  const systemDark = useSyncExternalStore(subscribeSystemDark, readSystemDark, () => false);
  const mode: ThemeMode = preference === "dark" || (preference === "system" && systemDark) ? "dark" : "light";

  useEffect(() => {
    // Resolve from live values: during hydration `mode` still reflects the server snapshot.
    const preferenceNow = readPreference();
    const dark = preferenceNow === "dark" || (preferenceNow === "system" && readSystemDark());
    document.documentElement.classList.toggle("dark", dark);
  }, [mode]);

  const setPreference = useCallback((next: ThemePreference) => {
    memoryPreference = next;
    try {
      if (next === "system") {
        window.localStorage.removeItem(THEME_STORAGE_KEY);
      } else {
        window.localStorage.setItem(THEME_STORAGE_KEY, next);
      }
    } catch {
      // Fall back to memoryPreference.
    }
    window.dispatchEvent(new Event(THEME_CHANGED_EVENT));
  }, []);

  const toggleMode = useCallback(() => {
    setPreference(mode === "dark" ? "light" : "dark");
  }, [mode, setPreference]);

  const value = useMemo(() => ({ preference, mode, setPreference, toggleMode }), [mode, preference, setPreference, toggleMode]);

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme() {
  const context = useContext(ThemeContext);
  if (!context) {
    throw new Error("useTheme must be used inside ThemeProvider");
  }

  return context;
}
