"use client";

import { useEffect, useMemo, useState } from "react";
import { Globe2, Languages, LoaderCircle, Save } from "lucide-react";
import { ApiTokensSection } from "@/components/api-tokens-section";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { notifyMeChanged, useMe } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import { dictionaries, isLanguage, LANGUAGES, translate } from "@/lib/i18n";
import { browserTimeZone, formatInTimeZone, supportedTimeZones } from "@/lib/timezone";
import type { MeResponse, SettingsOptions } from "@/types/api";

const fieldClass =
  "mt-2 block min-h-11 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] disabled:opacity-60 sm:text-sm";

export default function SettingsPage() {
  const { t, language, setLanguage, setTimeZone } = useI18n();
  const { notify } = useToast();
  const { me, isLoading: meLoading } = useMe();
  const [options, setOptions] = useState<SettingsOptions | null>(null);
  const [optionsError, setOptionsError] = useState(false);
  const [timezone, setTimezoneValue] = useState("");
  const [preferredLanguage, setPreferredLanguage] = useState("");
  const [isSaving, setIsSaving] = useState(false);
  const [now, setNow] = useState<string | null>(null);

  useEffect(() => {
    apiFetch<SettingsOptions>("/settings/options")
      .then((response) => setOptions(response ?? null))
      .catch(() => setOptionsError(true));
    setNow(new Date().toISOString());
  }, []);

  useEffect(() => {
    if (!me) {
      return;
    }
    setTimezoneValue((current) => current || me.timezone || "UTC");
    setPreferredLanguage((current) => current || (isLanguage(me.preferred_language) ? me.preferred_language : language));
  }, [language, me]);

  const timezoneOptions = useMemo(() => {
    const list = options?.timezones?.length
      ? options.timezones
      : supportedTimeZones().map((id) => ({ id, label: id.replace(/_/g, " ") }));
    // Make sure the current value is always selectable.
    if (timezone && !list.some((zone) => zone.id === timezone)) {
      return [{ id: timezone, label: timezone }, ...list];
    }
    return list;
  }, [options, timezone]);

  const languageOptions = useMemo(() => {
    const fromApi = options?.languages?.filter((item) => isLanguage(item.code)) ?? [];
    return fromApi.length > 0 ? fromApi : LANGUAGES.map((item) => ({ code: item.code, name: item.name }));
  }, [options]);

  const dirty = me != null && (timezone !== (me.timezone || "UTC") || preferredLanguage !== (me.preferred_language || ""));

  const save = async () => {
    setIsSaving(true);
    try {
      const updated = await apiFetch<MeResponse>("/me/settings", {
        method: "PUT",
        body: JSON.stringify({ timezone, preferred_language: preferredLanguage }),
      });
      const nextLanguage = updated?.preferred_language ?? preferredLanguage;
      if (isLanguage(nextLanguage)) {
        setLanguage(nextLanguage);
      }
      setTimeZone(updated?.timezone ?? timezone);
      notifyMeChanged();
      // Confirm in the newly selected language; `t` still holds the previous one.
      notify(
        isLanguage(nextLanguage)
          ? translate(dictionaries[nextLanguage], "settings.savedIn", { language: LANGUAGES.find((l) => l.code === nextLanguage)?.name ?? nextLanguage })
          : t("settings.saved"),
        "success",
      );
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("settings.saveFailed"), "error");
    } finally {
      setIsSaving(false);
    }
  };

  const loading = meLoading && !me;

  return (
    <div className="mx-auto w-full max-w-2xl space-y-4 sm:space-y-6">
      <div>
        <h2 className="text-xl font-semibold sm:text-2xl">{t("settings.title")}</h2>
        <p className="mt-1 text-sm text-foreground/65">{t("settings.subtitle")}</p>
      </div>

      {loading ? (
        <p className="flex items-center gap-2 text-sm text-foreground/60">
          <LoaderCircle className="h-4 w-4 animate-spin" /> {t("common.loading")}
        </p>
      ) : null}

      <form
        className="space-y-4 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-5"
        onSubmit={(event) => {
          event.preventDefault();
          void save();
        }}
      >
        <label className="block text-sm font-medium text-foreground" htmlFor="settings-language">
          <span className="flex items-center gap-2"><Languages className="h-4 w-4 text-[var(--accent)]" /> {t("settings.language")}</span>
          <select
            className={fieldClass}
            disabled={isSaving || loading}
            id="settings-language"
            onChange={(event) => setPreferredLanguage(event.target.value)}
            value={preferredLanguage}
          >
            {!preferredLanguage ? <option value="">—</option> : null}
            {languageOptions.map((item) => (
              <option key={item.code} value={item.code}>{item.name}</option>
            ))}
          </select>
          <span className="mt-1 block text-xs font-normal text-foreground/60">{t("settings.languageHint")}</span>
        </label>

        <label className="block text-sm font-medium text-foreground" htmlFor="settings-timezone">
          <span className="flex items-center gap-2"><Globe2 className="h-4 w-4 text-[var(--accent)]" /> {t("settings.timezone")}</span>
          <select
            className={fieldClass}
            disabled={isSaving || loading}
            id="settings-timezone"
            onChange={(event) => setTimezoneValue(event.target.value)}
            value={timezone}
          >
            {!timezone ? <option value="">—</option> : null}
            {timezoneOptions.map((zone) => (
              <option key={zone.id} value={zone.id}>{zone.label}</option>
            ))}
          </select>
          <span className="mt-1 block text-xs font-normal text-foreground/60">
            {t("settings.timezoneHint")}
            {timezone && now ? ` ${t("settings.localTime", { time: formatInTimeZone(now, timezone, language) })}` : ""}
          </span>
          {timezone && timezone !== browserTimeZone() ? (
            <button
              className="mt-2 text-xs font-normal text-[var(--accent)] underline"
              onClick={() => setTimezoneValue(browserTimeZone())}
              type="button"
            >
              {t("settings.useDeviceTimezone", { zone: browserTimeZone() })}
            </button>
          ) : null}
        </label>

        {optionsError ? <p className="text-xs text-foreground/60">{t("settings.optionsFallback")}</p> : null}

        <button
          className="inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60 sm:w-auto"
          disabled={isSaving || loading || !dirty || !timezone || !preferredLanguage}
          type="submit"
        >
          {isSaving ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Save className="h-4 w-4" />}
          {t("settings.save")}
        </button>
      </form>

      <ApiTokensSection />
    </div>
  );
}
