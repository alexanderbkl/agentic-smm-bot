"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, ArrowLeft, Briefcase, Camera, CheckCircle2, Link2, LoaderCircle, Mail, Music2, Send, X } from "lucide-react";
import { useClient } from "@/contexts/client-context";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { useIntegrations } from "@/hooks/use-integrations";
import { ApiError } from "@/lib/api";
import type { TranslationKey } from "@/lib/i18n";
import { formatInTimeZone } from "@/lib/timezone";
import { cn } from "@/lib/utils";
import type { Client, ClientPayload } from "@/types/api";

export type ClientProfileView = "details" | "instagram";

const FIELDS: { key: keyof ClientPayload; label: TranslationKey; placeholder: TranslationKey; multiline?: boolean }[] = [
  { key: "name", label: "wizard.name", placeholder: "wizard.namePlaceholder" },
  { key: "material", label: "wizard.material", placeholder: "wizard.materialPlaceholder", multiline: true },
  { key: "goals", label: "wizard.goals", placeholder: "wizard.goalsPlaceholder", multiline: true },
  { key: "platform", label: "wizard.platform", placeholder: "wizard.platformPlaceholder" },
  { key: "language", label: "wizard.language", placeholder: "wizard.languagePlaceholder" },
];

// Warn this long before the TikTok refresh token (and thus the connection) expires.
const TIKTOK_EXPIRY_WARNING_MS = 7 * 24 * 60 * 60 * 1000;

// Warn this long before the LinkedIn access token (~60 days, no refresh) expires.
const LINKEDIN_EXPIRY_WARNING_MS = 7 * 24 * 60 * 60 * 1000;

const inputClass =
  "mt-1.5 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] sm:text-sm";
const primaryButtonClass =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60";
const secondaryButtonClass =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-4 py-2 text-sm text-foreground transition-colors hover:bg-sidebar disabled:opacity-50";

function toPayload(client: Client): ClientPayload {
  return { name: client.name, material: client.material, goals: client.goals, platform: client.platform, language: client.language };
}

function errorMessage(error: unknown, fallback: string) {
  return error instanceof ApiError ? error.message : fallback;
}

function StatusBadge({ connected, label }: { connected: boolean; label: string }) {
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium",
        connected ? "border-[var(--accent)] text-[var(--accent)]" : "border-border text-foreground/70",
      )}
    >
      {connected ? <CheckCircle2 aria-hidden="true" className="h-3.5 w-3.5" /> : null}
      {label}
    </span>
  );
}

export function ClientProfileModal({
  client,
  initialView = "details",
  onClose,
}: {
  client: Client;
  initialView?: ClientProfileView;
  onClose: () => void;
}) {
  const { t, language, timeZone } = useI18n();
  const { notify } = useToast();
  const { updateClient, refreshClient, connectInstagram, getTikTokAuthorizeUrl, getLinkedInAuthorizeUrl } = useClient();
  const integrations = useIntegrations();
  const [view, setViewState] = useState<ClientProfileView>(initialView);
  const panelRef = useRef<HTMLDivElement>(null);
  const setView = useCallback((next: ClientProfileView) => {
    setViewState(next);
    panelRef.current?.scrollTo({ top: 0 });
  }, []);
  const [values, setValues] = useState<ClientPayload>(() => toPayload(client));
  const [detailsError, setDetailsError] = useState<string | null>(null);
  const [isSaving, setIsSaving] = useState(false);
  const [instagramAccountId, setInstagramAccountId] = useState("");
  const [instagramToken, setInstagramToken] = useState("");
  const [instagramError, setInstagramError] = useState<string | null>(null);
  const [isConnectingInstagram, setIsConnectingInstagram] = useState(false);
  const [tiktokError, setTikTokError] = useState<string | null>(null);
  const [isAuthorizingTikTok, setIsAuthorizingTikTok] = useState(false);
  const [linkedinError, setLinkedInError] = useState<string | null>(null);
  const [isAuthorizingLinkedIn, setIsAuthorizingLinkedIn] = useState(false);
  const isBusy = isSaving || isConnectingInstagram || isAuthorizingTikTok || isAuthorizingLinkedIn;

  // Hydrate connection status/expiries from GET /clients/{id}.
  useEffect(() => {
    void refreshClient(client.id).catch(() => undefined);
  }, [client.id, refreshClient]);

  const handleClose = useCallback(() => {
    if (!isBusy) {
      onClose();
    }
  }, [isBusy, onClose]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        handleClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [handleClose]);

  const handleSaveDetails = async (event: React.FormEvent) => {
    event.preventDefault();
    const missing = FIELDS.find(({ key }) => values[key].trim() === "");
    if (missing) {
      setDetailsError(t("wizard.required", { field: t(missing.label) }));
      return;
    }
    setIsSaving(true);
    setDetailsError(null);
    try {
      const payload = Object.fromEntries(FIELDS.map(({ key }) => [key, values[key].trim()])) as ClientPayload;
      const updated = await updateClient(client.id, payload);
      setValues(toPayload(updated));
      notify(t("clientProfile.saved"), "success");
    } catch (error) {
      setDetailsError(errorMessage(error, t("clientProfile.saveFailed")));
    } finally {
      setIsSaving(false);
    }
  };

  const handleConnectInstagram = async (event: React.FormEvent) => {
    event.preventDefault();
    const accountId = instagramAccountId.trim();
    const token = instagramToken.trim();
    if (!/^\d+$/.test(accountId)) {
      setInstagramError(t("instagram.accountIdInvalid"));
      return;
    }
    if (!token) {
      setInstagramError(t("wizard.required", { field: t("instagram.token") }));
      return;
    }
    setIsConnectingInstagram(true);
    setInstagramError(null);
    try {
      await connectInstagram(client.id, { account_id: accountId, access_token: token });
      setInstagramAccountId("");
      setInstagramToken("");
      notify(t("instagram.connected"), "success");
      setView("details");
    } catch (error) {
      setInstagramError(errorMessage(error, t("instagram.connectFailed")));
    } finally {
      setIsConnectingInstagram(false);
    }
  };

  const handleConnectTikTok = async () => {
    setIsAuthorizingTikTok(true);
    setTikTokError(null);
    try {
      const url = await getTikTokAuthorizeUrl(client.id);
      window.location.assign(url);
    } catch (error) {
      setTikTokError(
        error instanceof ApiError && error.status === 501 ? t("tiktok.unavailable") : errorMessage(error, t("tiktok.authorizeFailed")),
      );
      setIsAuthorizingTikTok(false);
    }
  };

  const handleConnectLinkedIn = async () => {
    setIsAuthorizingLinkedIn(true);
    setLinkedInError(null);
    try {
      const url = await getLinkedInAuthorizeUrl(client.id);
      window.location.assign(url);
    } catch (error) {
      setLinkedInError(
        error instanceof ApiError && error.status === 501 ? t("linkedin.unavailable") : errorMessage(error, t("linkedin.authorizeFailed")),
      );
      setIsAuthorizingLinkedIn(false);
    }
  };

  const instagramConnected = Boolean(client.instagram_connected);
  const tiktokConnected = Boolean(client.tiktok_connected);
  const refreshExpiry = client.tiktok_refresh_token_expires_at ? new Date(client.tiktok_refresh_token_expires_at).getTime() : null;
  // eslint-disable-next-line react-hooks/purity -- expiry warnings only need render-time precision.
  const now = Date.now();
  const tiktokExpired = refreshExpiry !== null && refreshExpiry <= now;
  const tiktokExpiringSoon = refreshExpiry !== null && !tiktokExpired && refreshExpiry - now < TIKTOK_EXPIRY_WARNING_MS;
  const tiktokOAuthDisabled = integrations.tiktokOAuthEnabled === false;
  const tiktokPaused = integrations.tiktokConnectPaused === true;
  const linkedinConnected = Boolean(client.linkedin_connected);
  const linkedinExpiry = client.linkedin_token_expires_at ? new Date(client.linkedin_token_expires_at).getTime() : null;
  const linkedinExpired = linkedinExpiry !== null && linkedinExpiry <= now;
  const linkedinExpiringSoon = linkedinExpiry !== null && !linkedinExpired && linkedinExpiry - now < LINKEDIN_EXPIRY_WARNING_MS;
  const linkedinOAuthDisabled = integrations.linkedinOAuthEnabled === false;
  const formatDate = (value?: string) => formatInTimeZone(value, timeZone, language);
  const telegramContactUrl = `https://t.me/${integrations.contactTelegram}`;

  return (
    <div
      aria-labelledby="client-profile-title"
      aria-modal="true"
      className="fixed inset-0 z-[60] flex items-end justify-center bg-black/50 p-0 sm:items-center sm:p-4"
      onClick={handleClose}
      role="dialog"
    >
      <div
        className="max-h-[100dvh] w-full max-w-2xl overflow-y-auto overscroll-contain rounded-t-[var(--radius)] border border-border bg-background p-4 pb-[max(1rem,env(safe-area-inset-bottom))] sm:max-h-[90dvh] sm:rounded-[var(--radius)] sm:p-6"
        onClick={(event) => event.stopPropagation()}
        ref={panelRef}
      >
        <div className="mb-5 flex items-start justify-between gap-4">
          <div className="flex min-w-0 items-start gap-2">
            {view === "instagram" ? (
              <button
                aria-label={t("common.back")}
                className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-[var(--radius-control)] border border-border text-foreground/70 transition-colors hover:bg-sidebar hover:text-foreground"
                disabled={isBusy}
                onClick={() => setView("details")}
                type="button"
              >
                <ArrowLeft className="h-4 w-4" />
              </button>
            ) : null}
            <div className="min-w-0">
              <h2 className="truncate text-xl font-semibold text-foreground" id="client-profile-title">
                {view === "instagram" ? t("instagram.title") : t("clientProfile.title")}
              </h2>
              <p className="mt-1 truncate text-sm text-foreground/70">{client.name}</p>
            </div>
          </div>
          <button
            aria-label={t("common.close")}
            className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-[var(--radius-control)] border border-border text-foreground/70 transition-colors hover:bg-sidebar hover:text-foreground"
            disabled={isBusy}
            onClick={handleClose}
            type="button"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {view === "details" ? (
          <div className="space-y-6">
            <form className="space-y-4" noValidate onSubmit={(event) => void handleSaveDetails(event)}>
              <h3 className="text-sm font-semibold uppercase tracking-wide text-foreground/70">{t("clientProfile.details")}</h3>
              {FIELDS.map(({ key, label, placeholder, multiline }) => {
                const id = `client-profile-${key}`;
                return (
                  <div key={key}>
                    <label className="block text-sm font-medium text-foreground" htmlFor={id}>{t(label)}</label>
                    {multiline ? (
                      <textarea
                        className={cn(inputClass, "min-h-24")}
                        id={id}
                        onChange={(event) => {
                          setValues((current) => ({ ...current, [key]: event.target.value }));
                          setDetailsError(null);
                        }}
                        placeholder={t(placeholder)}
                        required
                        value={values[key]}
                      />
                    ) : (
                      <input
                        className={inputClass}
                        id={id}
                        onChange={(event) => {
                          setValues((current) => ({ ...current, [key]: event.target.value }));
                          setDetailsError(null);
                        }}
                        placeholder={t(placeholder)}
                        required
                        type="text"
                        value={values[key]}
                      />
                    )}
                  </div>
                );
              })}
              {detailsError ? <p className="text-sm text-[var(--destructive)]" role="alert">{detailsError}</p> : null}
              <div className="flex justify-end">
                <button className={primaryButtonClass} disabled={isBusy} type="submit">
                  {isSaving ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null}
                  {t("clientProfile.save")}
                </button>
              </div>
            </form>

            <section aria-labelledby="client-profile-connections" className="space-y-3 border-t border-border pt-5">
              <h3 className="text-sm font-semibold uppercase tracking-wide text-foreground/70" id="client-profile-connections">
                {t("clientProfile.connections")}
              </h3>

              <div className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
                <div className="flex items-center justify-between gap-3">
                  <p className="flex items-center gap-2 text-sm font-medium">
                    <Camera aria-hidden="true" className="h-4 w-4" />
                    Instagram
                  </p>
                  <StatusBadge connected={instagramConnected} label={instagramConnected ? t("connection.connected") : t("connection.notConnected")} />
                </div>
                <p className="mt-2 text-sm text-foreground/70">{t("instagram.summary")}</p>
                <button className={cn(secondaryButtonClass, "mt-3 w-full sm:w-auto")} disabled={isBusy} onClick={() => setView("instagram")} type="button">
                  <Link2 aria-hidden="true" className="h-4 w-4" />
                  {instagramConnected ? t("instagram.update") : t("instagram.connect")}
                </button>
              </div>

              <div className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
                <div className="flex items-center justify-between gap-3">
                  <p className="flex items-center gap-2 text-sm font-medium">
                    <Music2 aria-hidden="true" className="h-4 w-4" />
                    TikTok
                  </p>
                  <StatusBadge
                    connected={tiktokConnected && !tiktokExpired}
                    label={tiktokExpired ? t("connection.expired") : tiktokConnected ? t("connection.connected") : t("connection.notConnected")}
                  />
                </div>
                <p className="mt-2 text-sm text-foreground/70">{t("tiktok.summary")}</p>
                {tiktokConnected ? (
                  <dl className="mt-3 grid gap-1 text-xs text-foreground/70 sm:grid-cols-2">
                    {client.tiktok_token_expires_at ? (
                      <div>
                        <dt className="inline">{t("tiktok.accessExpires")}: </dt>
                        <dd className="inline text-foreground">{formatDate(client.tiktok_token_expires_at)}</dd>
                      </div>
                    ) : null}
                    {client.tiktok_refresh_token_expires_at ? (
                      <div>
                        <dt className="inline">{t("tiktok.connectionExpires")}: </dt>
                        <dd className="inline text-foreground">{formatDate(client.tiktok_refresh_token_expires_at)}</dd>
                      </div>
                    ) : null}
                  </dl>
                ) : null}
                {tiktokExpired || tiktokExpiringSoon ? (
                  <p className="mt-3 flex items-start gap-2 text-sm text-[var(--destructive)]" role="status">
                    <AlertTriangle aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0" />
                    {tiktokExpired ? t("tiktok.expired") : t("tiktok.expiringSoon")}
                  </p>
                ) : null}
                {tiktokPaused ? (
                  <p className="mt-3 text-sm text-foreground/70" role="status">{t("tiktok.underReview")}</p>
                ) : tiktokOAuthDisabled ? (
                  <p className="mt-3 text-sm text-foreground/70">{t("tiktok.unavailable")}</p>
                ) : (
                  <>
                    <p className="mt-3 text-xs text-foreground/70">
                      {t("tiktok.oauthHint", { email: integrations.contactEmail, telegram: `@${integrations.contactTelegram}` })}
                    </p>
                    <button className={cn(primaryButtonClass, "mt-3 w-full sm:w-auto")} disabled={isBusy} onClick={() => void handleConnectTikTok()} type="button">
                      {isAuthorizingTikTok ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Link2 aria-hidden="true" className="h-4 w-4" />}
                      {tiktokConnected ? t("tiktok.reconnect") : t("tiktok.connect")}
                    </button>
                  </>
                )}
                {tiktokError ? <p className="mt-3 text-sm text-[var(--destructive)]" role="alert">{tiktokError}</p> : null}
              </div>

              <div className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
                <div className="flex items-center justify-between gap-3">
                  <p className="flex items-center gap-2 text-sm font-medium">
                    <Briefcase aria-hidden="true" className="h-4 w-4" />
                    LinkedIn
                  </p>
                  <StatusBadge
                    connected={linkedinConnected && !linkedinExpired}
                    label={linkedinExpired ? t("connection.expired") : linkedinConnected ? t("connection.connected") : t("connection.notConnected")}
                  />
                </div>
                <p className="mt-2 text-sm text-foreground/70">{t("linkedin.summary")}</p>
                {linkedinConnected && client.linkedin_token_expires_at ? (
                  <dl className="mt-3 text-xs text-foreground/70">
                    <dt className="inline">{t("linkedin.accessExpires")}: </dt>
                    <dd className="inline text-foreground">{formatDate(client.linkedin_token_expires_at)}</dd>
                  </dl>
                ) : null}
                {linkedinExpired || linkedinExpiringSoon ? (
                  <p className="mt-3 flex items-start gap-2 text-sm text-[var(--destructive)]" role="status">
                    <AlertTriangle aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0" />
                    {linkedinExpired ? t("linkedin.expired") : t("linkedin.expiringSoon")}
                  </p>
                ) : null}
                {linkedinOAuthDisabled ? (
                  <p className="mt-3 text-sm text-foreground/70">{t("linkedin.unavailable")}</p>
                ) : (
                  <button className={cn(primaryButtonClass, "mt-3 w-full sm:w-auto")} disabled={isBusy} onClick={() => void handleConnectLinkedIn()} type="button">
                    {isAuthorizingLinkedIn ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Link2 aria-hidden="true" className="h-4 w-4" />}
                    {linkedinConnected ? t("linkedin.reconnect") : t("linkedin.connect")}
                  </button>
                )}
                {linkedinError ? <p className="mt-3 text-sm text-[var(--destructive)]" role="alert">{linkedinError}</p> : null}
              </div>
            </section>
          </div>
        ) : (
          <div className="space-y-5">
            <section className="rounded-[var(--radius)] border border-border bg-sidebar p-4 text-sm text-foreground/80">
              <h3 className="font-semibold text-foreground">{t("instagram.guideTitle")}</h3>
              <ol className="mt-3 list-decimal space-y-2 pl-5">
                <li>{t("instagram.guide1")}</li>
                <li>{t("instagram.guide2")}</li>
                <li>{t("instagram.guide3")}</li>
                <li>{t("instagram.guide4")}</li>
              </ol>
              <p className="mt-4">{t("instagram.contactIntro")}</p>
              <div className="mt-3 flex flex-col gap-2 sm:flex-row">
                <a className={secondaryButtonClass} href={`mailto:${integrations.contactEmail}`}>
                  <Mail aria-hidden="true" className="h-4 w-4" />
                  {integrations.contactEmail}
                </a>
                <a className={secondaryButtonClass} href={telegramContactUrl} rel="noopener noreferrer" target="_blank">
                  <Send aria-hidden="true" className="h-4 w-4" />
                  @{integrations.contactTelegram}
                </a>
              </div>
            </section>

            <form autoComplete="off" className="space-y-4" noValidate onSubmit={(event) => void handleConnectInstagram(event)}>
              <div>
                <label className="block text-sm font-medium text-foreground" htmlFor="instagram-account-id">{t("instagram.accountId")}</label>
                <input
                  autoComplete="off"
                  className={inputClass}
                  id="instagram-account-id"
                  inputMode="numeric"
                  onChange={(event) => {
                    setInstagramAccountId(event.target.value);
                    setInstagramError(null);
                  }}
                  placeholder="17841400000000000"
                  required
                  type="text"
                  value={instagramAccountId}
                />
                <p className="mt-1 text-xs text-foreground/70">{t("instagram.accountIdHint")}</p>
              </div>
              <div>
                <label className="block text-sm font-medium text-foreground" htmlFor="instagram-token">{t("instagram.token")}</label>
                <input
                  autoComplete="off"
                  className={inputClass}
                  id="instagram-token"
                  onChange={(event) => {
                    setInstagramToken(event.target.value);
                    setInstagramError(null);
                  }}
                  required
                  spellCheck={false}
                  type="password"
                  value={instagramToken}
                />
                <p className="mt-1 text-xs text-foreground/70">{t("instagram.tokenHint")}</p>
              </div>
              {instagramConnected ? <p className="text-sm text-foreground/70">{t("instagram.replaceNotice")}</p> : null}
              {instagramError ? <p className="text-sm text-[var(--destructive)]" role="alert">{instagramError}</p> : null}
              <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
                <button className={secondaryButtonClass} disabled={isBusy} onClick={() => setView("details")} type="button">
                  {t("common.cancel")}
                </button>
                <button className={primaryButtonClass} disabled={isBusy} type="submit">
                  {isConnectingInstagram ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null}
                  {t("instagram.submit")}
                </button>
              </div>
            </form>
          </div>
        )}
      </div>
    </div>
  );
}
