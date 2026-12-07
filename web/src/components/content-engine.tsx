"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { CalendarDays, Flame, ImagePlus, Lightbulb, LoaderCircle, Sparkles, X, Zap } from "lucide-react";
import { BulkPlanProgress } from "@/components/bulk-plan-progress";
import { EmptyState } from "@/components/empty-state";
import { LightMarkdown } from "@/components/light-markdown";
import { MediaModal, type MediaModalItem } from "@/components/media-modal";
import { CostEstimate, MediaTypeSelector, TextModelPicker, useImageEstimate, useMonthVideoEstimate, useTextModel } from "@/components/model-picker";
import { MessageComposer } from "@/components/message-composer";
import { VariationCard } from "@/components/variation-card";
import { useClient } from "@/contexts/client-context";
import {
  useContentEngine,
  type EngineMode,
  type RoastImageState,
} from "@/contexts/content-engine-context";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { formatUsd } from "@/hooks/use-pricing";
import { useMe, notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import { cn, createId } from "@/lib/utils";
import type { BulkPlanJob, BulkPlanStartResponse, PostIdeasResponse, RoastResponse } from "@/types/api";

const MAX_IMAGE_BYTES = 10 * 1024 * 1024;
const MONTH_COUNTS = [10, 11, 12, 13, 14, 15];
const JOB_STORAGE_PREFIX = "smm.bulkplan.job.";

const MODES: { key: EngineMode; icon: typeof Lightbulb }[] = [
  { key: "ideas", icon: Lightbulb },
  { key: "newsjack", icon: Zap },
  { key: "roast", icon: Flame },
  { key: "month", icon: CalendarDays },
];

function readFileAsDataUrl(file: File) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(file);
  });
}

/** Rebuilds a File from a persisted data URL so a restored roast image can be submitted again. */
async function dataUrlToFile(dataUrl: string, name: string) {
  const response = await fetch(dataUrl);
  const blob = await response.blob();
  return new File([blob], name, { type: blob.type || "image/png" });
}

export function ContentEngine() {
  const { activeClient } = useClient();
  const { notify } = useToast();
  const { t, language: uiLanguage } = useI18n();
  const { state, hydrated, setMode, setPrompt, setRoastImage, setMonthTheme, setMonthCount, setMonthMediaType, appendTurn, updateTurn, resumeSession } =
    useContentEngine();
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [modalItem, setModalItem] = useState<MediaModalItem | null>(null);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const textModel = useTextModel();
  const imageEstimate = useImageEstimate();
  const monthVideoEstimate = useMonthVideoEstimate();
  const { me } = useMe();

  const mode = state?.mode ?? "ideas";
  const prompt = state?.prompt ?? "";
  const roastImage = state?.roastImage ?? null;
  const monthTheme = state?.monthTheme ?? "";
  const monthCount = state?.monthCount ?? 12;
  const monthMediaType = state?.monthMediaType ?? "image";
  const turns = useMemo(() => state?.turns ?? [], [state?.turns]);
  // Task 3.1: the workspace is tabbed — each tab only renders its own feed.
  const visibleTurns = turns.filter((turn) => turn.kind === mode);

  const balance = me?.credit_balance_usd;
  const textInsufficient = balance != null && textModel.estimate != null && textModel.estimate > balance;
  const monthEstimate =
    textModel.estimate != null
      ? // Mirrors the backend: concepts are generated 3 per text call, plus one image per post.
        Math.ceil(monthCount / 3) * textModel.estimate + monthCount * (monthMediaType === "text" ? 0 : (imageEstimate.estimate ?? 0) + (monthMediaType === "video" ? monthVideoEstimate ?? 0 : 0))
      : null;
  const monthInsufficient = balance != null && monthEstimate != null && monthEstimate > balance;
  const clientId = activeClient?.id;

  useEffect(() => {
    const element = scrollRef.current;
    if (!element) {
      return;
    }

    element.scrollTop = element.scrollHeight;
  }, [visibleTurns]);

  // A media modal belongs to the client it was opened for; close it when
  // the active client changes.
  useEffect(() => {
    setModalItem(null);
  }, [clientId]);

  // "Resume" from the Generated content page arrives as /app?session=<id>.
  // This component mounts on that navigation (the provider above does not), so
  // a mount effect is the right place to pick the id up. It also waits for
  // clientId, because on a hard load of the deep link the client is still
  // resolving when this first runs. Read from window.location instead of
  // useSearchParams to keep /app statically prerendered.
  const resumedRef = useRef("");
  useEffect(() => {
    if (!clientId) {
      return;
    }
    const requested = Number(new URLSearchParams(window.location.search).get("session")) || 0;
    if (!requested) {
      return;
    }
    const key = `${clientId}:${requested}`;
    if (resumedRef.current === key) {
      return;
    }
    resumedRef.current = key;
    resumeSession(requested);
  }, [clientId, resumeSession]);

  // Resume a one-click-month job that was still running when the page was left.
  useEffect(() => {
    if (!clientId) {
      return;
    }
    const stored = window.localStorage.getItem(`${JOB_STORAGE_PREFIX}${clientId}`);
    if (!stored) {
      return;
    }
    if (turns.some((turn) => turn.kind === "month" && turn.jobId === stored)) {
      return;
    }
    appendTurn(clientId, { id: createId("turn"), kind: "month", theme: "", count: 0, status: "ready", jobId: stored });
  }, [appendTurn, clientId, turns]);

  const fetchIdeas = async (kind: "ideas" | "newsjack", topic: string) => {
    const path = kind === "newsjack" ? "/llm/newsjack-ideas" : "/llm/post-ideas";
    const body =
      kind === "newsjack"
        ? { client_id: activeClient?.id, trend_input: topic, language: activeClient?.language, model: textModel.provider || undefined }
        : { client_id: activeClient?.id, topic, language: activeClient?.language, model: textModel.provider || undefined };
    const response = await apiFetch<PostIdeasResponse>(path, { method: "POST", body: JSON.stringify(body) });
    return {
      variations: Array.isArray(response?.variations) ? response.variations : [],
      sessionId: response?.session_id,
    };
  };

  const requestIdeas = async (kind: "ideas" | "newsjack", topic: string) => {
    if (!clientId) {
      return;
    }
    const turnId = createId("turn");
    appendTurn(clientId, { id: turnId, kind, topic, status: "loading", variations: [] });
    setIsSubmitting(true);
    try {
      const { variations, sessionId } = await fetchIdeas(kind, topic);
      updateTurn(clientId, turnId, { status: "ready", variations, sessionId });
      notifyMeChanged();
      notify(t(kind === "newsjack" ? "engine.newsjackReady" : "engine.ideasReady"), "success");
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : t("engine.ideasFailed");
      updateTurn(clientId, turnId, { status: "error", error: message });
    } finally {
      setIsSubmitting(false);
    }
  };

  const regenerateTurn = async (turnId: string) => {
    if (!clientId) {
      return;
    }
    const turn = turns.find((item) => item.id === turnId);
    if (!turn || (turn.kind !== "ideas" && turn.kind !== "newsjack")) {
      return;
    }
    updateTurn(clientId, turnId, { status: "loading", error: undefined });
    try {
      const { variations, sessionId } = await fetchIdeas(turn.kind, turn.topic);
      updateTurn(clientId, turnId, { status: "ready", variations, sessionId });
      notifyMeChanged();
      notify(t("engine.regenerated"), "success");
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : t("engine.regenerateFailed");
      updateTurn(clientId, turnId, { status: "error", error: message });
    }
  };

  const requestRoast = async () => {
    if (!activeClient || !clientId) {
      return;
    }
    const text = prompt.trim();
    const image = roastImage;
    if (!text && !image) {
      notify(t("roast.needInput"), "error");
      return;
    }
    const turnId = createId("turn");
    appendTurn(clientId, { id: turnId, kind: "roast", text, imageDataUrl: image?.dataUrl, status: "loading" });
    setPrompt("");
    setRoastImage(null);
    setIsSubmitting(true);
    try {
      const form = new FormData();
      form.append("client_id", String(activeClient.id));
      if (text) {
        form.append("draft_text", text);
      }
      // The critique is read by the user, so it follows the UI language.
      form.append("language", uiLanguage);
      if (textModel.provider) {
        form.append("model", textModel.provider);
      }
      if (image) {
        // Reconstruct the File when only the persisted data URL survived.
        const file = image.file ?? (await dataUrlToFile(image.dataUrl, image.name));
        form.append("image", file, image.name);
      }
      const response = await apiFetch<RoastResponse>("/llm/roast", { method: "POST", body: form });
      updateTurn(clientId, turnId, {
        status: "ready",
        critique: response?.critique ?? "",
        cost: response?.cost_usd,
        sessionId: response?.session_id,
      });
      notifyMeChanged();
    } catch (caughtError) {
      updateTurn(clientId, turnId, { status: "error", error: caughtError instanceof ApiError ? caughtError.message : t("roast.failed") });
    } finally {
      setIsSubmitting(false);
    }
  };

  const requestMonth = async () => {
    if (!activeClient || !clientId || monthInsufficient) {
      return;
    }
    const theme = monthTheme.trim();
    const turnId = createId("turn");
    appendTurn(clientId, { id: turnId, kind: "month", theme, count: monthCount, status: "loading" });
    setIsSubmitting(true);
    try {
      const response = await apiFetch<BulkPlanStartResponse>("/posts/bulk-plan", {
        method: "POST",
        body: JSON.stringify({
          client_id: activeClient.id,
          theme: theme || undefined,
          language: activeClient.language,
          count: monthCount,
          model: textModel.provider || undefined,
          media_type: monthMediaType,
        }),
      });
      if (!response?.job_id) {
        throw new Error("missing job id");
      }
      window.localStorage.setItem(`${JOB_STORAGE_PREFIX}${activeClient.id}`, response.job_id);
      updateTurn(clientId, turnId, { status: "ready", jobId: response.job_id, total: response.total });
      setMonthTheme("");
      notify(t("month.started"), "success");
    } catch (caughtError) {
      updateTurn(clientId, turnId, { status: "error", error: caughtError instanceof ApiError ? caughtError.message : t("month.startFailed") });
    } finally {
      setIsSubmitting(false);
    }
  };

  const clearStoredJob = (jobId: string, job: BulkPlanJob | null) => {
    const key = `${JOB_STORAGE_PREFIX}${job?.client_id ?? clientId}`;
    if (window.localStorage.getItem(key) === jobId) {
      window.localStorage.removeItem(key);
    }
  };

  const handleSubmit = async () => {
    if (!activeClient || isSubmitting) {
      return;
    }
    if (mode === "roast") {
      await requestRoast();
      return;
    }
    if (mode === "month") {
      await requestMonth();
      return;
    }
    const topic = prompt.trim();
    if (!topic || textInsufficient) {
      return;
    }
    setPrompt("");
    await requestIdeas(mode, topic);
  };

  const pickRoastImage = async (file: File | undefined) => {
    if (!file) {
      return;
    }
    if (!file.type.startsWith("image/")) {
      notify(t("roast.notImage"), "error");
      return;
    }
    if (file.size > MAX_IMAGE_BYTES) {
      notify(t("roast.tooLarge"), "error");
      return;
    }
    try {
      setRoastImage({ file, dataUrl: await readFileAsDataUrl(file), name: file.name } satisfies RoastImageState);
    } catch {
      notify(t("roast.readFailed"), "error");
    }
  };

  if (!activeClient) {
    return <EmptyState />;
  }

  const placeholder = mode === "newsjack" ? t("newsjack.placeholder") : mode === "roast" ? t("roast.placeholder") : t("composer.placeholder");
  const submitLabel = mode === "newsjack" ? t("newsjack.submit") : mode === "roast" ? t("roast.submit") : t("composer.submit");

  return (
    <div className="mx-auto flex h-[calc(100dvh-7rem)] min-h-[22rem] w-full max-w-3xl flex-col sm:h-[calc(100dvh-9rem)] sm:min-h-[26rem]">
      <div className="mb-2 flex flex-col gap-2 sm:mb-4 sm:gap-3">
        <div className="hidden sm:block">
          <h2 className="text-2xl font-semibold text-foreground">{t("engine.title")}</h2>
          <p className="mt-1 text-sm text-foreground/65">
            {t("engine.creatingFor", { name: activeClient.name, language: activeClient.language })}
          </p>
        </div>
        <div
          aria-label={t("engine.modes")}
          className="-mx-1 flex gap-1 overflow-x-auto px-1 pb-0.5 [scrollbar-width:none]"
          role="tablist"
        >
          {MODES.map(({ key, icon: Icon }) => (
            <button
              key={key}
              aria-selected={mode === key}
              className={cn(
                "inline-flex min-h-9 shrink-0 items-center gap-1.5 rounded-full border px-3 py-1.5 text-xs font-medium transition-colors sm:min-h-10 sm:text-sm",
                mode === key
                  ? "border-[var(--accent)] bg-[color-mix(in_srgb,var(--accent)_14%,var(--bg))] text-foreground"
                  : "border-border text-foreground/70 hover:bg-sidebar hover:text-foreground",
              )}
              disabled={isSubmitting}
              onClick={() => setMode(key)}
              role="tab"
              type="button"
            >
              <Icon className="h-3.5 w-3.5" />
              {t(`mode.${key}`)}
            </button>
          ))}
        </div>
      </div>

      <div ref={scrollRef} className="min-h-0 flex-1 space-y-4 overflow-y-auto overscroll-contain pr-1 sm:space-y-6">
        {!hydrated ? (
          // While the new client's sessions hydrate, show a skeleton
          // instead of the previous client's feed or a premature intro.
          <LoadingSkeleton />
        ) : null}

        {hydrated && visibleTurns.length === 0 ? (
          <div className="rounded-[var(--radius)] border border-border bg-sidebar p-4 text-sm text-foreground/70 sm:p-6">
            <div className="flex items-center gap-3 text-foreground">
              <Sparkles className="h-5 w-5 text-[var(--accent)]" />
              <span className="font-medium">{t(`mode.${mode}.introTitle`)}</span>
            </div>
            <p className="mt-3 leading-6">{t(`mode.${mode}.intro`)}</p>
          </div>
        ) : null}

        {visibleTurns.map((turn) => (
          <div key={turn.id} className="space-y-3 sm:space-y-4">
            {turn.kind === "ideas" || turn.kind === "newsjack" ? (
              <>
                <div className="ml-auto max-w-[92%] break-words rounded-[var(--radius)] border border-border bg-background px-4 py-3 text-sm leading-6 text-foreground sm:max-w-[85%]">
                  {turn.kind === "newsjack" ? <span className="mr-1">⚡</span> : null}
                  {turn.topic}
                </div>
                <div className="space-y-3 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
                  <div className="flex items-center gap-2 text-sm font-medium text-foreground">
                    <Sparkles className="h-4 w-4 text-[var(--accent)]" /> {t(turn.kind === "newsjack" ? "engine.newsjackVariations" : "engine.variations")}
                  </div>
                  {turn.status === "loading" ? <LoadingSkeleton /> : null}
                  {turn.status === "error" ? <ErrorBox message={turn.error} /> : null}
                  {turn.status === "ready" && turn.variations.length === 0 ? (
                    <p className="text-sm text-foreground/60">{t("engine.noVariations")}</p>
                  ) : null}
                  {turn.status === "ready"
                    ? turn.variations.map((variation, index) => (
                        <VariationCard
                          key={`${turn.id}-${index}`}
                          client={activeClient}
                          model={textModel.provider}
                          sessionId={turn.sessionId}
                          onRegenerate={() => void regenerateTurn(turn.id)}
                          topic={turn.topic}
                          variation={variation}
                          variationIndex={index}
                        />
                      ))
                    : null}
                  {turn.status === "ready" && turn.alternates?.length ? (
                    <details className="rounded-[var(--radius-control)] border border-border bg-background px-3 py-2">
                      <summary className="cursor-pointer text-xs font-medium text-foreground/70">
                        {t("engine.previousVersions")} ({turn.alternates.length})
                      </summary>
                      <div className="mt-2 space-y-2">
                        {turn.alternates.map((alternate, index) => (
                          <p
                            key={`${turn.id}-alt-${index}`}
                            className="line-clamp-3 whitespace-pre-wrap border-t border-border pt-2 text-sm text-foreground/60"
                          >
                            {alternate.caption || alternate.caption_instagram || t("history.noPreview")}
                          </p>
                        ))}
                      </div>
                    </details>
                  ) : null}
                </div>
              </>
            ) : null}

            {turn.kind === "roast" ? (
              <>
                <div className="ml-auto max-w-[92%] space-y-2 break-words rounded-[var(--radius)] border border-border bg-background px-4 py-3 text-sm leading-6 text-foreground sm:max-w-[85%]">
                  {turn.imageDataUrl ? (
                    <button
                      aria-label={t("media.enlarge")}
                      className="block cursor-zoom-in overflow-hidden rounded-[var(--radius-control)] border border-border"
                      onClick={() => setModalItem({ kind: "src", src: turn.imageDataUrl ?? "", alt: t("roast.imageAlt") })}
                      type="button"
                    >
                      <img alt={t("roast.imageAlt")} className="max-h-48 w-auto object-contain" src={turn.imageDataUrl} />
                    </button>
                  ) : null}
                  {turn.text ? <p className="whitespace-pre-wrap">{turn.text}</p> : null}
                </div>
                <div className="space-y-3 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
                  <div className="flex items-center justify-between gap-2 text-sm font-medium text-foreground">
                    <span className="flex items-center gap-2">
                      <Flame className="h-4 w-4 text-[var(--accent)]" /> {t("roast.critique")}
                    </span>
                    {turn.cost != null ? <span className="text-xs font-normal text-foreground/60">{formatUsd(turn.cost)}</span> : null}
                  </div>
                  {turn.status === "loading" ? (
                    <div className="flex items-center gap-2 text-sm text-foreground/70">
                      <LoaderCircle className="h-4 w-4 animate-spin" /> {t("roast.loading")}
                    </div>
                  ) : null}
                  {turn.status === "error" ? <ErrorBox message={turn.error} /> : null}
                  {turn.status === "ready" ? <LightMarkdown text={turn.critique || t("roast.empty")} /> : null}
                </div>
              </>
            ) : null}

            {turn.kind === "month" ? (
              <>
                {turn.count > 0 ? (
                  <div className="ml-auto max-w-[92%] break-words rounded-[var(--radius)] border border-border bg-background px-4 py-3 text-sm leading-6 text-foreground sm:max-w-[85%]">
                    🗓 {t("month.request", { count: turn.count })}
                    {turn.theme ? ` — ${turn.theme}` : ""}
                  </div>
                ) : null}
                <div className="space-y-3 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
                  <div className="flex items-center gap-2 text-sm font-medium text-foreground">
                    <CalendarDays className="h-4 w-4 text-[var(--accent)]" /> {t("month.title")}
                  </div>
                  {turn.status === "loading" ? (
                    <div className="flex items-center gap-2 text-sm text-foreground/70">
                      <LoaderCircle className="h-4 w-4 animate-spin" /> {t("month.starting")}
                    </div>
                  ) : null}
                  {turn.status === "error" ? <ErrorBox message={turn.error} /> : null}
                  {turn.status === "ready" && turn.jobId ? (
                    <BulkPlanProgress initialTotal={turn.total} jobId={turn.jobId} onFinished={(job) => clearStoredJob(turn.jobId ?? "", job)} />
                  ) : null}
                </div>
              </>
            ) : null}
          </div>
        ))}
      </div>

      <div className="mt-2 space-y-2 sm:mt-4 sm:space-y-3">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <TextModelPicker
            disabled={isSubmitting}
            models={textModel.models}
            onChange={textModel.setProvider}
            provider={textModel.provider}
          />
          {mode === "month" ? (
            <CostEstimate compact cost={monthEstimate} insufficient={monthInsufficient} label={t("month.estimateTotal")} />
          ) : (
            <CostEstimate compact cost={textModel.estimate} insufficient={textInsufficient} />
          )}
          {isSubmitting ? (
            <span className="inline-flex items-center gap-1.5 text-xs text-foreground/60">
              <LoaderCircle className="h-3.5 w-3.5 animate-spin" /> {t("engine.working")}
            </span>
          ) : null}
        </div>

        {mode === "month" ? (
          <div className="rounded-[var(--radius)] border border-border bg-background p-2 sm:p-3">
            <div className="grid gap-2 sm:grid-cols-[1fr_auto]">
              <input
                aria-label={t("month.themeLabel")}
                className="min-h-11 w-full min-w-0 rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] disabled:opacity-60 sm:text-sm"
                disabled={isSubmitting}
                onChange={(event) => setMonthTheme(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter") {
                    event.preventDefault();
                    void handleSubmit();
                  }
                }}
                placeholder={t("month.themePlaceholder")}
                value={monthTheme}
              />
              <label className="flex min-h-11 items-center gap-2 text-sm text-foreground/80">
                {t("month.posts")}
                <select
                  className="min-h-11 rounded-[var(--radius-control)] border border-border bg-input px-2 text-sm text-foreground"
                  disabled={isSubmitting}
                  onChange={(event) => setMonthCount(Number(event.target.value))}
                  value={monthCount}
                >
                  {MONTH_COUNTS.map((count) => (
                    <option key={count} value={count}>{count}</option>
                  ))}
                </select>
              </label>
            </div>
            <div className="mt-2 flex flex-wrap items-center justify-between gap-2">
              <MediaTypeSelector
                disabled={isSubmitting}
                legend={t("month.mediaType")}
                onChange={setMonthMediaType}
                value={monthMediaType}
              />
              <button
                className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                disabled={isSubmitting || monthInsufficient}
                onClick={() => void handleSubmit()}
                type="button"
              >
                {isSubmitting ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <CalendarDays className="h-4 w-4" />}
                {t("month.submit")}
              </button>
            </div>
          </div>
        ) : (
          <MessageComposer
            allowEmpty={mode === "roast" && roastImage !== null}
            disabled={isSubmitting}
            header={
              mode === "roast" && roastImage ? (
                <div className="mb-2 flex items-center gap-2">
                  <div className="relative">
                    <img alt={t("roast.imageAlt")} className="h-16 w-16 rounded-[var(--radius-control)] border border-border object-cover" src={roastImage.dataUrl} />
                    <button
                      aria-label={t("roast.removeImage")}
                      className="absolute -right-2 -top-2 inline-flex h-6 w-6 items-center justify-center rounded-full border border-border bg-sidebar text-foreground"
                      onClick={() => setRoastImage(null)}
                      type="button"
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                  </div>
                  <span className="min-w-0 truncate text-xs text-foreground/60">{roastImage.name}</span>
                </div>
              ) : null
            }
            isSubmitting={isSubmitting}
            leading={
              mode === "roast" ? (
                <>
                  <input
                    ref={fileInputRef}
                    accept="image/*"
                    className="hidden"
                    onChange={(event) => {
                      void pickRoastImage(event.target.files?.[0]);
                      event.target.value = "";
                    }}
                    type="file"
                  />
                  <button
                    aria-label={t("roast.attachImage")}
                    className="inline-flex h-12 w-12 shrink-0 items-center justify-center rounded-[var(--radius-control)] border border-border text-foreground transition-colors hover:bg-sidebar disabled:opacity-60 sm:h-[52px] sm:w-[52px]"
                    disabled={isSubmitting}
                    onClick={() => fileInputRef.current?.click()}
                    title={t("roast.attachImage")}
                    type="button"
                  >
                    <ImagePlus className="h-4 w-4" />
                  </button>
                </>
              ) : null
            }
            onChange={setPrompt}
            onSubmit={() => void handleSubmit()}
            placeholder={placeholder}
            submitDisabled={textInsufficient}
            submitLabel={submitLabel}
            value={prompt}
          />
        )}
      </div>

      {modalItem ? <MediaModal item={modalItem} onClose={() => setModalItem(null)} /> : null}
    </div>
  );
}

function LoadingSkeleton() {
  return (
    <div className="space-y-3">
      {[0, 1, 2].map((item) => (
        <div key={item} className="animate-pulse rounded-[var(--radius)] border border-border bg-background p-4">
          <div className="h-4 w-20 rounded bg-sidebar" />
          <div className="mt-3 h-4 w-full rounded bg-sidebar" />
          <div className="mt-2 h-4 w-5/6 rounded bg-sidebar" />
          <div className="mt-4 h-10 w-full rounded bg-sidebar" />
        </div>
      ))}
    </div>
  );
}

function ErrorBox({ message }: { message?: string }) {
  return (
    <div className="rounded-[var(--radius-control)] border border-[var(--destructive)] bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))] px-4 py-3 text-sm text-[var(--destructive)]">
      {message}
    </div>
  );
}
