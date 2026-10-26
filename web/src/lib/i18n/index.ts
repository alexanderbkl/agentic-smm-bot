import { de } from "@/lib/i18n/de";
import { en } from "@/lib/i18n/en";
import { es } from "@/lib/i18n/es";
import { ru } from "@/lib/i18n/ru";

export type Dict = { [K in keyof typeof en]: string };
export type TranslationKey = keyof Dict;
export type TranslationVars = Record<string, string | number>;

export const LANGUAGES = [
  { code: "en", name: "English" },
  { code: "es", name: "Español" },
  { code: "ru", name: "Русский" },
  { code: "de", name: "Deutsch" },
] as const;

export type Language = (typeof LANGUAGES)[number]["code"];

export const DEFAULT_LANGUAGE: Language = "en";

export const dictionaries: Record<Language, Dict> = { en, es, ru, de };

export function isLanguage(value: unknown): value is Language {
  return typeof value === "string" && LANGUAGES.some((language) => language.code === value);
}

export function translate(dict: Dict, key: TranslationKey, vars?: TranslationVars) {
  const template = dict[key] ?? en[key] ?? key;
  if (!vars) {
    return template;
  }
  return template.replace(/\{(\w+)\}/g, (match, name: string) => (name in vars ? String(vars[name]) : match));
}
