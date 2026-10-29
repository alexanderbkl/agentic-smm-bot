"use client";

import { useEffect, useRef, useState } from "react";
import {
  AppWindow,
  CalendarDays,
  Check,
  Flame,
  Lightbulb,
  LoaderCircle,
  Pencil,
  Play,
  RefreshCcw,
  RotateCcw,
  Save,
  Sparkles,
  Wallet,
  Zap,
} from "lucide-react";
import { DEMO_CLIENT, DEMO_TOPIC, DEMO_VARIATIONS, type DemoVariation } from "@/components/tutorial/demo";
import { TutorialFocus } from "@/components/tutorial/tutorial-focus";
import { useT } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { cn } from "@/lib/utils";

// The Stage pane: a self-contained simulation of the real Content Console.
// The .tutorial-stage CSS scope forces the app's dark theme on a soft neutral
// backdrop so recordings look identical regardless of the user's theme.

type MediaStep = "none" | "imageLoading" | "image" | "videoLoading" | "video";
type PublishStep = "idle" | "publishing" | "published";

const outlineButton =
  "inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background disabled:opacity-60";
const primaryButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-5 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60";

function InstagramGlyph({ className }: { className?: string }) {
  return (
    <svg aria-hidden="true" className={className} fill="none" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" viewBox="0 0 24 24">
      <rect width="20" height="20" x="2" y="2" rx="5" ry="5" />
      <path d="M16 11.37A4 4 0 1 1 12.63 8 4 4 0 0 1 16 11.37z" />
      <line x1="17.5" x2="17.51" y1="6.5" y2="6.5" />
    </svg>
  );
}

/** Hand-built "AI-generated" artwork: a sunrise stretch scene. */
function StretchArtwork({ label, className }: { label: string; className?: string }) {
  return (
    <svg aria-label={label} className={cn("h-auto w-full rounded-[var(--radius-control)]", className)} fill="none" role="img" viewBox="0 0 640 360">
      <defs>
        <linearGradient id="tutorial-sunrise" x1="0" x2="0" y1="0" y2="1">
          <stop offset="0%" stopColor="#ffd9a3" />
          <stop offset="55%" stopColor="#f8a77e" />
          <stop offset="100%" stopColor="#e76f51" />
        </linearGradient>
      </defs>
      <rect width="640" height="360" fill="url(#tutorial-sunrise)" />
      <circle cx="508" cy="112" r="46" fill="#fff3dc" opacity="0.95" />
      <circle cx="508" cy="112" r="64" fill="#fff3dc" opacity="0.25" />
      <path d="M0 268 Q 160 232 320 262 T 640 250 V 360 H 0 Z" fill="#b85c3f" opacity="0.45" />
      <path d="M0 302 Q 200 272 420 296 T 640 288 V 360 H 0 Z" fill="#8f4329" opacity="0.5" />
      <g stroke="#3a2a22" strokeLinecap="round" strokeLinejoin="round" strokeWidth="13">
        <circle cx="316" cy="98" r="17" fill="#3a2a22" stroke="none" />
        <path d="M316 118 C 318 142 312 166 300 188" />
        <path d="M311 138 L 258 108" />
        <path d="M315 138 L 372 112" />
        <path d="M300 188 L 244 252" />
        <path d="M302 188 L 344 258" />
      </g>
    </svg>
  );
}

function ClientBar({ connected = false }: { connected?: boolean }) {
  const t = useT();
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="flex min-w-0 items-center gap-3">
        <span aria-hidden="true" className="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-[var(--accent)] text-sm font-bold text-white">
          {DEMO_CLIENT.name.charAt(0)}
        </span>
        <div className="min-w-0">
          <p className="truncate text-sm font-semibold text-foreground">{DEMO_CLIENT.name}</p>
          <p className="truncate text-xs text-foreground/60">
            {DEMO_CLIENT.platform} · {DEMO_CLIENT.language}
          </p>
        </div>
      </div>
      {connected ? (
        <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--accent)] px-2.5 py-1 text-xs font-medium text-[var(--accent)]">
          <span className="inline-flex h-4 w-4 items-center justify-center rounded-full bg-[var(--accent)]">
            <Check className="h-2.5 w-2.5 text-white" />
          </span>
          <InstagramGlyph className="h-3.5 w-3.5" />
          {t("tutorial.stage.instagramConnected")}
        </span>
      ) : null}
    </div>
  );
}

function ModeChips() {
  const t = useT();
  const modes = [
    { key: "ideas", label: t("tutorial.stage.ideas"), icon: Lightbulb, active: true },
    { key: "newsjack", label: t("tutorial.stage.newsjack"), icon: Zap, active: false },
    { key: "roast", label: t("tutorial.stage.roast"), icon: Flame, active: false },
    { key: "month", label: t("tutorial.stage.month"), icon: CalendarDays, active: false },
  ];
  return (
    <div className="flex flex-wrap gap-2">
      {modes.map(({ key, label, icon: Icon, active }) => (
        <span
          key={key}
          className={cn(
            "inline-flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] border px-3 py-2 text-sm",
            active ? "border-transparent bg-[var(--accent)] font-semibold text-white" : "border-border text-foreground/70",
          )}
        >
          <Icon aria-hidden="true" className="h-4 w-4" />
          {label}
        </span>
      ))}
    </div>
  );
}

function VariationCardMock({
  index,
  variation,
  focusTabs = false,
  onSave,
}: {
  index: number;
  variation: DemoVariation;
  focusTabs?: boolean;
  onSave?: () => void;
}) {
  const t = useT();
  const [tab, setTab] = useState<"instagram" | "tiktok">("instagram");
  const [saved, setSaved] = useState(false);
  const caption = tab === "instagram" ? variation.instagram : variation.tiktok;

  return (
    <div className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-xs uppercase tracking-[0.16em] text-foreground/60">
          {t("tutorial.stage.variation")} {index + 1}
        </p>
        <div className="flex flex-wrap gap-2">
          <button
            className={outlineButton}
            onClick={() => {
              setSaved(true);
              onSave?.();
            }}
            type="button"
          >
            <Save className="h-4 w-4" /> {t("tutorial.stage.save")}
          </button>
          <button className={outlineButton} type="button">
            <RefreshCcw className="h-4 w-4" /> {t("tutorial.stage.regenerate")}
          </button>
          <button className={outlineButton} type="button">
            <Pencil className="h-4 w-4" /> {t("tutorial.stage.modify")}
          </button>
        </div>
      </div>
      <TutorialFocus active={focusTabs} className="mt-3 inline-block">
        <div aria-label={t("tutorial.stage.captionTabs")} className="inline-flex flex-wrap gap-1 rounded-[var(--radius-control)] border border-border bg-background p-1" role="tablist">
          {(["instagram", "tiktok"] as const).map((key) => (
            <button
              key={key}
              aria-selected={tab === key}
              className={cn(
                "min-h-8 rounded-[var(--radius-control)] px-2.5 py-1 text-xs transition-colors",
                tab === key ? "bg-[var(--accent)] text-white" : "text-foreground/70 hover:bg-sidebar hover:text-foreground",
              )}
              onClick={() => setTab(key)}
              role="tab"
              type="button"
            >
              {key === "instagram" ? t("tutorial.stage.instagramTab") : t("tutorial.stage.tiktokTab")}
            </button>
          ))}
        </div>
      </TutorialFocus>
      {saved ? (
        <span className="mt-2 inline-block rounded-full border border-[var(--accent)] px-2 py-1 text-[10px] uppercase tracking-wide text-[var(--accent)]">
          {t("tutorial.stage.draftSaved")}
        </span>
      ) : null}
      <p className="mt-2 whitespace-pre-wrap break-words text-sm leading-6 text-foreground" role="tabpanel">
        {caption}
      </p>
      <div className="mt-4 flex flex-wrap gap-2">
        {variation.hashtags.map((tag) => (
          <span key={tag} className="rounded-full border border-border px-2 py-1 text-xs text-foreground/70">
            #{tag}
          </span>
        ))}
      </div>
      <p className="mt-4 flex items-start gap-2 rounded-[var(--radius-control)] border border-border bg-background px-3 py-2 text-xs leading-5 text-foreground/70">
        <Sparkles aria-hidden="true" className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--accent)]" />
        <span>
          <span className="font-semibold text-foreground">{t("tutorial.stage.imagePrompt")}:</span> {variation.imagePrompt}
        </span>
      </p>
    </div>
  );
}

function VideoThumb({ label }: { label: string }) {
  const t = useT();
  const [previewing, setPreviewing] = useState(false);

  return (
    <div className="relative overflow-hidden rounded-[var(--radius-control)] border border-border">
      <StretchArtwork label={label} className="rounded-none" />
      <span className="absolute left-2 top-2 rounded-full bg-[var(--accent)] px-2 py-1 text-[10px] font-semibold uppercase tracking-wide text-white">
        {t("tutorial.stage.reel")}
      </span>
      <span className="absolute bottom-2 right-2 rounded-full bg-black/70 px-2 py-1 text-[10px] font-medium text-white">
        {t("tutorial.stage.duration")}
      </span>
      <button
        aria-label={t("tutorial.stage.playVideo")}
        className="absolute inset-0 flex items-center justify-center bg-black/30 transition-colors hover:bg-black/45"
        onClick={() => {
          setPreviewing(true);
          window.setTimeout(() => setPreviewing(false), 1600);
        }}
        type="button"
      >
        {previewing ? (
          <LoaderCircle className="h-8 w-8 animate-spin text-white" />
        ) : (
          <span className="inline-flex h-14 w-14 items-center justify-center rounded-full bg-white/95 shadow-lg">
            <Play className="ml-1 h-6 w-6 fill-black text-black" />
          </span>
        )}
      </button>
    </div>
  );
}

export function TutorialStage({ step }: { step: number }) {
  const t = useT();
  const { notify } = useToast();
  const [prompt, setPrompt] = useState(DEMO_TOPIC);
  const [isGenerating, setIsGenerating] = useState(false);
  const [variationsReady, setVariationsReady] = useState(false);
  const [mediaStep, setMediaStep] = useState<MediaStep>("none");
  const [publishStep, setPublishStep] = useState<PublishStep>("idle");
  const timers = useRef<number[]>([]);

  useEffect(
    () => () => {
      timers.current.forEach((id) => window.clearTimeout(id));
    },
    [],
  );

  // Leaving Scene 3 cancels pending fake-generation timers.
  useEffect(() => {
    if (step === 4) {
      timers.current.forEach((id) => window.clearTimeout(id));
      timers.current = [];
    }
  }, [step]);

  const runLater = (fn: () => void, ms: number) => {
    timers.current.push(window.setTimeout(fn, ms));
  };

  const reset = () => {
    timers.current.forEach((id) => window.clearTimeout(id));
    timers.current = [];
    setPrompt(DEMO_TOPIC);
    setIsGenerating(false);
    setVariationsReady(false);
    setMediaStep("none");
    setPublishStep("idle");
  };

  const generateContent = () => {
    if (isGenerating || variationsReady) {
      return;
    }
    setIsGenerating(true);
    runLater(() => {
      setIsGenerating(false);
      setVariationsReady(true);
    }, 900);
  };

  const generateImage = () => {
    if (mediaStep !== "none") {
      return;
    }
    setMediaStep("imageLoading");
    runLater(() => setMediaStep("image"), 1400);
  };

  const generateVideo = () => {
    if (mediaStep !== "image") {
      return;
    }
    setMediaStep("videoLoading");
    runLater(() => setMediaStep("video"), 1400);
  };

  const publish = () => {
    if (publishStep !== "idle") {
      return;
    }
    setPublishStep("publishing");
    runLater(() => {
      setPublishStep("published");
      notify(t("tutorial.stage.publishedToast"), "success");
    }, 900);
  };

  // Scene 4 shows the finished draft; map any half-done Scene 3 state onto a
  // presentable result instead of forcing a regeneration.
  const scene4Media: "image" | "video" = mediaStep === "image" || mediaStep === "imageLoading" ? "image" : "video";

  return (
    <section
      aria-label={t("tutorial.stageLabel")}
      className="tutorial-stage relative flex min-h-[540px] min-w-0 flex-1 flex-col overflow-hidden rounded-[var(--radius)] border border-border lg:h-[calc(100dvh-8.5rem)] lg:min-h-[600px]"
    >
      <div className="tutorial-no-scrollbar min-h-0 flex-1 overflow-y-auto overscroll-contain p-3 sm:p-5">
        <div className="mx-auto flex w-full max-w-3xl flex-col overflow-hidden rounded-[var(--radius)] border border-border bg-background shadow-2xl">
          <div className="flex shrink-0 items-center justify-between gap-3 border-b border-border bg-sidebar px-4 py-2.5">
            <div className="flex min-w-0 items-center gap-2">
              <AppWindow aria-hidden="true" className="h-4 w-4 shrink-0 text-[var(--accent)]" />
              <p className="truncate text-sm font-semibold text-foreground">{t("tutorial.stage.appName")}</p>
              <span className="hidden rounded-full border border-border px-2 py-0.5 text-[10px] uppercase tracking-wide text-foreground/60 sm:inline">
                {t("tutorial.stage.preview")}
              </span>
            </div>
            <div className="flex shrink-0 items-center gap-2">
              <span className="hidden items-center gap-1.5 rounded-full border border-border px-2.5 py-1 text-xs text-foreground/70 sm:inline-flex">
                <Wallet aria-hidden="true" className="h-3.5 w-3.5" />
                {t("tutorial.stage.credits", { amount: DEMO_CLIENT.credit })}
              </span>
              <button
                aria-label={t("tutorial.resetDemo")}
                className="inline-flex h-9 w-9 items-center justify-center rounded-[var(--radius-control)] border border-border text-foreground/70 transition-colors hover:bg-background hover:text-foreground"
                onClick={reset}
                title={t("tutorial.resetDemo")}
                type="button"
              >
                <RotateCcw className="h-4 w-4" />
              </button>
            </div>
          </div>

          <div key={step} className="tutorial-fade px-4 py-6 sm:px-6">
          {step === 1 ? (
            <div className="space-y-5">
              <ClientBar />
              <ModeChips />
              <div className="rounded-[var(--radius)] border border-border bg-background p-3 sm:p-4">
                <textarea
                  aria-label={t("tutorial.stage.promptPlaceholder")}
                  className="min-h-[92px] w-full resize-none rounded-[var(--radius-control)] border border-border bg-input px-3 py-2.5 text-sm leading-6 text-foreground outline-none transition-colors focus:border-[var(--accent)]"
                  onChange={(event) => setPrompt(event.target.value)}
                  rows={3}
                  value={prompt}
                />
                <div className="mt-3 flex justify-center">
                  <button className={cn(primaryButton, "tutorial-focus w-full sm:w-auto")} disabled={isGenerating} onClick={generateContent} type="button">
                    {isGenerating ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Sparkles className="h-4 w-4" />}
                    {t("tutorial.stage.generateContent")}
                  </button>
                </div>
                {variationsReady ? (
                  <p className="mt-3 inline-flex items-center gap-2 rounded-full border border-[var(--accent)] bg-[color-mix(in_srgb,var(--accent)_12%,transparent)] px-3 py-1.5 text-xs font-medium text-[var(--accent)]">
                    <Check className="h-3.5 w-3.5" />
                    {t("tutorial.stage.variationsReady")}
                  </p>
                ) : null}
              </div>
            </div>
          ) : null}

          {step === 2 ? (
            <div className="space-y-4">
              <ClientBar />
              {DEMO_VARIATIONS.map((variation, index) => (
                <VariationCardMock
                  key={index}
                  focusTabs={index === 0}
                  index={index}
                  onSave={index === 0 ? () => notify(t("tutorial.stage.draftSaved"), "success") : undefined}
                  variation={variation}
                />
              ))}
            </div>
          ) : null}

          {step === 3 ? (
            <div className="space-y-4">
              <ClientBar />
              <div className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p className="text-xs uppercase tracking-[0.16em] text-foreground/60">
                    {t("tutorial.stage.variation")} 1
                  </p>
                  <span className="rounded-full border border-[var(--accent)] px-2 py-1 text-[10px] uppercase tracking-wide text-[var(--accent)]">
                    {t("tutorial.stage.draftSaved")}
                  </span>
                </div>
                <p className="mt-2 whitespace-pre-wrap break-words text-sm leading-6 text-foreground/80">{DEMO_VARIATIONS[0].instagram}</p>
                <div className="mt-4 rounded-[var(--radius-control)] border border-border bg-background p-3 sm:p-4">
                  <p className="text-sm font-semibold text-foreground">{t("tutorial.stage.mediaCanvas")}</p>

                  {mediaStep === "none" ? (
                    <div className="mt-3 flex justify-center">
                      <button className={cn(primaryButton, "tutorial-focus w-full sm:w-auto")} onClick={generateImage} type="button">
                        {t("tutorial.stage.generateImage")}
                      </button>
                    </div>
                  ) : null}

                  {mediaStep === "imageLoading" ? (
                    <div className="mt-3 flex h-40 items-center justify-center gap-3 rounded-[var(--radius-control)] border border-dashed border-border text-sm text-foreground/70">
                      <LoaderCircle className="h-5 w-5 animate-spin text-[var(--accent)]" />
                      {t("tutorial.stage.generatingImage")}
                    </div>
                  ) : null}

                  {mediaStep === "image" || mediaStep === "videoLoading" || mediaStep === "video" ? (
                    <div className="mt-3 space-y-3">
                      <StretchArtwork label={t("tutorial.stage.imageAlt")} />
                      {mediaStep === "image" ? (
                        <div className="flex justify-center">
                          <button className={cn(primaryButton, "tutorial-focus w-full sm:w-auto")} onClick={generateVideo} type="button">
                            {t("tutorial.stage.generateVideo")}
                          </button>
                        </div>
                      ) : null}
                      {mediaStep === "videoLoading" ? (
                        <div className="flex items-center justify-center gap-3 rounded-[var(--radius-control)] border border-dashed border-border py-4 text-sm text-foreground/70">
                          <LoaderCircle className="h-5 w-5 animate-spin text-[var(--accent)]" />
                          {t("tutorial.stage.generatingVideo")}
                        </div>
                      ) : null}
                      {mediaStep === "video" ? (
                        <TutorialFocus>
                          <VideoThumb label={t("tutorial.stage.imageAlt")} />
                        </TutorialFocus>
                      ) : null}
                    </div>
                  ) : null}
                </div>
              </div>
            </div>
          ) : null}

          {step === 4 ? (
            <div className="space-y-4">
              <ClientBar connected />
              <div className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p className="text-xs uppercase tracking-[0.16em] text-foreground/60">
                    {t("tutorial.stage.variation")} 1
                  </p>
                  {publishStep === "published" ? (
                    <span className="inline-flex items-center gap-1.5 rounded-full bg-[var(--accent)] px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wide text-white">
                      <Check className="h-3 w-3" />
                      {t("tutorial.stage.published")}
                    </span>
                  ) : (
                    <span className="rounded-full border border-[var(--accent)] px-2 py-1 text-[10px] uppercase tracking-wide text-[var(--accent)]">
                      {t("tutorial.stage.draftSaved")}
                    </span>
                  )}
                </div>
                <p className="mt-2 line-clamp-3 whitespace-pre-wrap break-words text-sm leading-6 text-foreground/80">{DEMO_VARIATIONS[0].instagram}</p>
                <div className="mt-4 space-y-3">
                  {scene4Media === "video" ? (
                    <VideoThumb label={t("tutorial.stage.imageAlt")} />
                  ) : (
                    <StretchArtwork label={t("tutorial.stage.imageAlt")} />
                  )}
                  {publishStep === "idle" ? (
                    <div className="flex justify-center">
                      <button className={cn(primaryButton, "tutorial-focus w-full sm:w-auto")} onClick={publish} type="button">
                        {t("tutorial.stage.publish")}
                      </button>
                    </div>
                  ) : null}
                  {publishStep === "publishing" ? (
                    <div className="flex justify-center">
                      <button className={cn(primaryButton, "w-full sm:w-auto")} disabled type="button">
                        <LoaderCircle className="h-4 w-4 animate-spin" />
                        {t("tutorial.stage.publishing")}
                      </button>
                    </div>
                  ) : null}
                  {publishStep === "published" ? (
                    <div className="flex justify-center">
                      <p className="text-sm font-medium text-[var(--accent)]">{t("tutorial.stage.publishedToast")}</p>
                    </div>
                  ) : null}
                </div>
              </div>
            </div>
          ) : null}
          </div>
        </div>
      </div>
    </section>
  );
}
