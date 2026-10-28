"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { CalendarDays, Flame, ImagePlus, Lightbulb, LoaderCircle, Sparkles, X, Zap } from "lucide-react";
import { BulkPlanProgress } from "@/components/bulk-plan-progress";
import { EmptyState } from "@/components/empty-state";
import { LightMarkdown } from "@/components/light-markdown";
import { MediaModal, type MediaModalItem } from "@/components/media-modal";
import { CostEstimate, TextModelPicker, useImageEstimate, useTextModel } from "@/components/model-picker";
import { MessageComposer } from "@/components/message-composer";
import { VariationCard } from "@/components/variation-card";
import { useClient } from "@/contexts/client-context";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { formatUsd } from "@/hooks/use-pricing";
import { useMe, notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import { cn, createId } from "@/lib/utils";
import type { BulkPlanJob, BulkPlanStartResponse, ContentSession, ContentSessionsResponse, PostIdeasResponse, PostVariation, RoastResponse } from "@/types/api";

type Mode = "ideas" | "newsjack" | "roast" | "month";
type TurnStatus = "loading" | "ready" | "error";

type IdeasTurn = { id: string; kind: "ideas" | "newsjack"; topic: string; status: TurnStatus; variations: PostVariation[]; sessionId?: number; error?: string };
type RoastTurn = { id: string; kind: "roast"; text: string; imageDataUrl?: string; status: TurnStatus; critique?: string; cost?: number; error?: string };
type MonthTurn = { id: string; kind: "month"; theme: string; count: number; status: TurnStatus; jobId?: string; total?: number; error?: string };
type ConversationTurn = IdeasTurn | RoastTurn | MonthTurn;

const MAX_IMAGE_BYTES = 10 * 1024 * 1024;
const MONTH_COUNTS = [10, 11, 12, 13, 14, 15];
const JOB_STORAGE_PREFIX = "smm.bulkplan.job.";

const MODES: { key: Mode; icon: typeof Lightbulb }[] = [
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

export function ContentEngine() {
  const { activeClient } = useClient();
  const { notify } = useToast();
  const { t, language: uiLanguage } = useI18n();
  const [mode, setMode] = useState<Mode>("ideas");
  const [prompt, setPrompt] = useState("");
  const [history, setHistory] = useState<ConversationTurn[]>([]);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [roastImage, setRoastImage] = useState<{ file: File; dataUrl: string } | null>(null);
  const [monthTheme, setMonthTheme] = useState("");
  const [monthCount, setMonthCount] = useState(12);
  const [monthWithImages, setMonthWithImages] = useState(true);
  const [modalItem, setModalItem] = useState<MediaModalItem | null>(null);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const textModel = useTextModel();
  const imageEstimate = useImageEstimate();
  const { me } = useMe();
  const balance = me?.credit_balance_usd;
  const textInsufficient = balance != null && textModel.estimate != null && textModel.estimate > balance;
  const monthEstimate =
    textModel.estimate != null
      ? // Mirrors the backend: concepts are generated 3 per text call, plus one image per post.
        Math.ceil(monthCount / 3) * textModel.estimate + monthCount * (monthWithImages ? imageEstimate.estimate ?? 0 : 0)
      : null;
  const monthInsufficient = balance != null && monthEstimate != null && monthEstimate > balance;
  const clientId = activeClient?.id;

  useEffect(() => {
    const element = scrollRef.current;
    if (!element) {
      return;
    }

    element.scrollTop = element.scrollHeight;
  }, [history]);

  // Resume a one-click-month job that was still running when the page was left.
  useEffect(() => {
    if (!clientId) {
      return;
    }
    const stored = window.localStorage.getItem(`${JOB_STORAGE_PREFIX}${clientId}`);
    if (!stored) {
      return;
    }
    setHistory((current) =>
      current.some((turn) => turn.kind === "month" && turn.jobId === stored)
        ? current
        : [...current, { id: createId("turn"), kind: "month", theme: "", count: 0, status: "ready", jobId: stored }],
    );
  }, [clientId]);

  // Restore the requested session (?session=ID, from the history page) or,
  // failing that, the latest unfinished one so a reload loses nothing. A
  // failed fetch just leaves the chat empty so the user can start fresh.
  useEffect(() => {
    if (!clientId) {
      return;
    }
    const requested = Number(new URLSearchParams(window.location.search).get("session")) || 0;
    let cancelled = false;
    apiFetch<ContentSessionsResponse>(`/clients/${clientId}/content-sessions?limit=${requested ? 100 : 1}`)
      .then((response) => {
        if (cancelled) {
          return;
        }
        const sessions = response?.sessions ?? [];
        const session: ContentSession | undefined = requested
          ? sessions.find((item) => item.id === requested)
          : sessions.find((item) => item.status === "active");
        if (!session || !session.variations?.length) {
          return;
        }
        const turn: IdeasTurn = {
          id: createId("turn"),
          kind: session.kind === "newsjack" ? "newsjack" : "ideas",
          topic: session.topic,
          status: "ready",
          variations: session.variations,
          sessionId: session.id,
        };
        setHistory((current) =>
          current.some((item) => item.kind !== "month" && item.kind !== "roast" && item.sessionId === session.id) ||
          current.some((item) => item.kind === "ideas" || item.kind === "newsjack")
            ? current
            : [turn, ...current],
        );
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [clientId]);

  const updateTurn = useCallback((turnId: string, patch: Partial<ConversationTurn>) => {
    setHistory((current) => current.map((turn) => (turn.id === turnId ? ({ ...turn, ...patch } as ConversationTurn) : turn)));
  }, []);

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
    const turnId = createId("turn");
    setHistory((current) => [...current, { id: turnId, kind, topic, status: "loading", variations: [] }]);
    setIsSubmitting(true);
    try {
      const { variations, sessionId } = await fetchIdeas(kind, topic);
      updateTurn(turnId, { status: "ready", variations, sessionId });
      notifyMeChanged();
      notify(t(kind === "newsjack" ? "engine.newsjackReady" : "engine.ideasReady"), "success");
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : t("engine.ideasFailed");
      updateTurn(turnId, { status: "error", error: message });
    } finally {
      setIsSubmitting(false);
    }
  };

  const regenerateTurn = async (turnId: string) => {
    const turn = history.find((item) => item.id === turnId);
    if (!turn || (turn.kind !== "ideas" && turn.kind !== "newsjack")) {
      return;
    }
    updateTurn(turnId, { status: "loading", error: undefined });
    try {
      const { variations, sessionId } = await fetchIdeas(turn.kind, turn.topic);
      updateTurn(turnId, { status: "ready", variations, sessionId });
      notifyMeChanged();
      notify(t("engine.regenerated"), "success");
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : t("engine.regenerateFailed");
      updateTurn(turnId, { status: "error", error: message });
    }
  };

  const requestRoast = async () => {
    if (!activeClient) {
      return;
    }
    const text = prompt.trim();
    const image = roastImage;
    if (!text && !image) {
      notify(t("roast.needInput"), "error");
      return;
    }
    const turnId = createId("turn");
    setHistory((current) => [...current, { id: turnId, kind: "roast", text, imageDataUrl: image?.dataUrl, status: "loading" }]);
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
        form.append("image", image.file, image.file.name);
      }
      const response = await apiFetch<RoastResponse>("/llm/roast", { method: "POST", body: form });
      updateTurn(turnId, { status: "ready", critique: response?.critique ?? "", cost: response?.cost_usd });
      notifyMeChanged();
    } catch (caughtError) {
      updateTurn(turnId, { status: "error", error: caughtError instanceof ApiError ? caughtError.message : t("roast.failed") });
    } finally {
      setIsSubmitting(false);
    }
  };

  const requestMonth = async () => {
    if (!activeClient || monthInsufficient) {
      return;
    }
    const theme = monthTheme.trim();
    const turnId = createId("turn");
    setHistory((current) => [...current, { id: turnId, kind: "month", theme, count: monthCount, status: "loading" }]);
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
          with_images: monthWithImages,
        }),
      });
      if (!response?.job_id) {
        throw new Error("missing job id");
      }
      window.localStorage.setItem(`${JOB_STORAGE_PREFIX}${activeClient.id}`, response.job_id);
      updateTurn(turnId, { status: "ready", jobId: response.job_id, total: response.total });
      setMonthTheme("");
      notify(t("month.started"), "success");
    } catch (caughtError) {
      updateTurn(turnId, { status: "error", error: caughtError instanceof ApiError ? caughtError.message : t("month.startFailed") });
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
      setRoastImage({ file, dataUrl: await readFileAsDataUrl(file) });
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
        {history.length === 0 ? (
          <div className="rounded-[var(--radius)] border border-border bg-sidebar p-4 text-sm text-foreground/70 sm:p-6">
            <div className="flex items-center gap-3 text-foreground">
              <Sparkles className="h-5 w-5 text-[var(--accent)]" />
              <span className="font-medium">{t(`mode.${mode}.introTitle`)}</span>
            </div>
            <p className="mt-3 leading-6">{t(`mode.${mode}.intro`)}</p>
          </div>
        ) : null}

        {history.map((turn) => (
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
              <label className="flex min-h-10 items-center gap-2 text-sm text-foreground/80">
                <input
                  checked={monthWithImages}
                  className="h-4 w-4 accent-[var(--accent)]"
                  disabled={isSubmitting}
                  onChange={(event) => setMonthWithImages(event.target.checked)}
                  type="checkbox"
                />
                {t("month.withImages")}
              </label>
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
                  <span className="min-w-0 truncate text-xs text-foreground/60">{roastImage.file.name}</span>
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
