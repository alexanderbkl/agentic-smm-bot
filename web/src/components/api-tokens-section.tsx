"use client";

import { useCallback, useEffect, useState } from "react";
import { Check, Copy, KeyRound, LoaderCircle, Plus, Trash2 } from "lucide-react";
import { ConfirmModal } from "@/components/confirm-modal";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { apiFetch, ApiError } from "@/lib/api";
import { formatInTimeZone } from "@/lib/timezone";
import type { ApiToken, ApiTokenList, CreatedApiToken } from "@/types/api";

const fieldClass =
  "mt-2 block min-h-11 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] disabled:opacity-60 sm:text-sm";

const EXPIRY_OPTIONS = [
  { days: 0, key: "apiTokens.expiryNever" },
  { days: 30, key: "apiTokens.expiry30" },
  { days: 90, key: "apiTokens.expiry90" },
  { days: 365, key: "apiTokens.expiry365" },
] as const;

export function ApiTokensSection() {
  const { t, language, timeZone } = useI18n();
  const { notify } = useToast();
  const [tokens, setTokens] = useState<ApiToken[] | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  const [name, setName] = useState("");
  const [expiryDays, setExpiryDays] = useState<number>(90);
  const [isCreating, setIsCreating] = useState(false);
  const [created, setCreated] = useState<CreatedApiToken | null>(null);
  const [copied, setCopied] = useState(false);
  const [revokeTarget, setRevokeTarget] = useState<ApiToken | null>(null);
  const [isRevoking, setIsRevoking] = useState(false);

  const load = useCallback(async () => {
    try {
      const response = await apiFetch<ApiTokenList>("/settings/tokens");
      setTokens(response?.tokens ?? []);
      setLoadFailed(false);
    } catch {
      setLoadFailed(true);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const formatDate = (value?: string | null) => (value ? formatInTimeZone(value, timeZone, language) : t("apiTokens.never"));

  const create = async () => {
    setIsCreating(true);
    try {
      const expiresAt = expiryDays > 0 ? new Date(Date.now() + expiryDays * 86_400_000).toISOString() : undefined;
      const response = await apiFetch<CreatedApiToken>("/settings/tokens", {
        method: "POST",
        body: JSON.stringify({ name: name.trim(), expires_at: expiresAt }),
      });
      setCreated(response);
      setCopied(false);
      setName("");
      await load();
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("apiTokens.createFailed"), "error");
    } finally {
      setIsCreating(false);
    }
  };

  const copy = async () => {
    if (!created) {
      return;
    }
    try {
      await navigator.clipboard.writeText(created.raw_token);
      setCopied(true);
    } catch {
      notify(t("apiTokens.copyFailed"), "error");
    }
  };

  const revoke = async () => {
    if (!revokeTarget) {
      return;
    }
    setIsRevoking(true);
    try {
      await apiFetch<void>(`/settings/tokens/${revokeTarget.id}`, { method: "DELETE" });
      if (created?.id === revokeTarget.id) {
        setCreated(null);
      }
      notify(t("apiTokens.revoked"), "success");
      setRevokeTarget(null);
      await load();
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("apiTokens.revokeFailed"), "error");
    } finally {
      setIsRevoking(false);
    }
  };

  return (
    <section className="space-y-4 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-5">
      <div>
        <h3 className="flex items-center gap-2 text-base font-semibold">
          <KeyRound className="h-4 w-4 text-[var(--accent)]" /> {t("apiTokens.title")}
        </h3>
        <p className="mt-1 text-sm text-foreground/65">{t("apiTokens.subtitle")}</p>
      </div>

      {created ? (
        <div className="space-y-2 rounded-[var(--radius-control)] border border-[var(--accent)] p-3" role="status">
          <p className="text-sm font-medium">{t("apiTokens.createdTitle", { name: created.name })}</p>
          <p className="text-xs text-foreground/70">{t("apiTokens.createdWarning")}</p>
          <div className="flex flex-col gap-2 sm:flex-row">
            <code className="block flex-1 break-all rounded-[var(--radius-control)] bg-input px-3 py-2 text-xs">{created.raw_token}</code>
            <button
              className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-3 text-sm"
              onClick={() => void copy()}
              type="button"
            >
              {copied ? <Check className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
              {copied ? t("apiTokens.copied") : t("apiTokens.copy")}
            </button>
          </div>
          <button className="text-xs text-[var(--accent)] underline" onClick={() => setCreated(null)} type="button">
            {t("apiTokens.dismiss")}
          </button>
        </div>
      ) : null}

      <form
        className="flex flex-col gap-3 sm:flex-row sm:items-end"
        onSubmit={(event) => {
          event.preventDefault();
          void create();
        }}
      >
        <label className="block flex-1 text-sm font-medium" htmlFor="api-token-name">
          {t("apiTokens.name")}
          <input
            className={fieldClass}
            disabled={isCreating}
            id="api-token-name"
            maxLength={100}
            onChange={(event) => setName(event.target.value)}
            placeholder={t("apiTokens.namePlaceholder")}
            value={name}
          />
        </label>
        <label className="block text-sm font-medium sm:w-40" htmlFor="api-token-expiry">
          {t("apiTokens.expiry")}
          <select
            className={fieldClass}
            disabled={isCreating}
            id="api-token-expiry"
            onChange={(event) => setExpiryDays(Number(event.target.value))}
            value={expiryDays}
          >
            {EXPIRY_OPTIONS.map((option) => (
              <option key={option.days} value={option.days}>{t(option.key)}</option>
            ))}
          </select>
        </label>
        <button
          className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
          disabled={isCreating || !name.trim()}
          type="submit"
        >
          {isCreating ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Plus className="h-4 w-4" />}
          {t("apiTokens.create")}
        </button>
      </form>

      {loadFailed ? <p className="text-xs text-foreground/60">{t("apiTokens.loadFailed")}</p> : null}
      {tokens === null && !loadFailed ? (
        <p className="flex items-center gap-2 text-sm text-foreground/60">
          <LoaderCircle className="h-4 w-4 animate-spin" /> {t("common.loading")}
        </p>
      ) : null}
      {tokens?.length === 0 ? <p className="text-sm text-foreground/60">{t("apiTokens.empty")}</p> : null}
      {tokens && tokens.length > 0 ? (
        <ul className="divide-y divide-border rounded-[var(--radius-control)] border border-border">
          {tokens.map((token) => (
            <li className="flex items-start justify-between gap-3 p-3" key={token.id}>
              <div className="min-w-0 text-sm">
                <p className="truncate font-medium">{token.name}</p>
                <p className="font-mono text-xs text-foreground/60">{token.prefix}…</p>
                <p className="mt-1 text-xs text-foreground/60">
                  {t("apiTokens.meta", {
                    created: formatDate(token.created_at),
                    lastUsed: formatDate(token.last_used_at),
                    expires: formatDate(token.expires_at),
                  })}
                </p>
              </div>
              <button
                aria-label={t("apiTokens.revoke")}
                className="inline-flex min-h-9 items-center gap-1 rounded-[var(--radius-control)] border border-border px-2 text-xs text-red-500 hover:bg-red-500/10"
                onClick={() => setRevokeTarget(token)}
                type="button"
              >
                <Trash2 className="h-4 w-4" /> {t("apiTokens.revoke")}
              </button>
            </li>
          ))}
        </ul>
      ) : null}

      <ConfirmModal
        cancelLabel={t("common.cancel")}
        confirmLabel={t("apiTokens.revoke")}
        description={t("apiTokens.revokeDescription", { name: revokeTarget?.name ?? "" })}
        isBusy={isRevoking}
        onCancel={() => setRevokeTarget(null)}
        onConfirm={() => void revoke()}
        open={revokeTarget !== null}
        title={t("apiTokens.revokeTitle")}
      />
    </section>
  );
}
