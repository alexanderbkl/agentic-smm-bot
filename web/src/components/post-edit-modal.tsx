"use client";

import { useEffect, useRef, useState } from "react";
import { LoaderCircle, Pencil, RefreshCcw, Save, Sparkles, X } from "lucide-react";
import { CostEstimate, ImageModelPicker, TextModelPicker, useImageModel, useTextModel } from "@/components/model-picker";
import { useT } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { notifyMeChanged } from "@/hooks/use-me";
import { usePolling } from "@/hooks/use-polling";
import { apiFetch, ApiError } from "@/lib/api";
import { buildAuthenticatedMediaUrl } from "@/lib/media";
import type { Client, GeneratedImage, PostDraft } from "@/types/api";

type Props = {
  client: Client;
  post: PostDraft;
  onClose: () => void;
  onUpdated: (post: PostDraft) => void;
  /** Reloads the gallery after media regeneration replaced the draft's assets. */
  onReload?: () => Promise<void> | void;
};

const fieldClass =
  "min-h-11 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] sm:text-sm";

const primaryButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60";

const outlineButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background disabled:opacity-60";

/** Edit a saved draft's text, rewrite it with AI, or regenerate its media (bot post-edit menu). */
export function PostEditModal({ client, post, onClose, onUpdated, onReload }: Props) {
  const t = useT();
  const { notify } = useToast();
  const textModel = useTextModel();
  const imageModel = useImageModel();
  const closeRef = useRef<HTMLButtonElement | null>(null);

  const [caption, setCaption] = useState(post.caption ?? "");
  const [captionInstagram, setCaptionInstagram] = useState(post.caption_instagram ?? "");
  const [captionTikTok, setCaptionTikTok] = useState(post.caption_tiktok ?? "");
  const [captionLinkedIn, setCaptionLinkedIn] = useState(post.caption_linkedin ?? "");
  const [hashtags, setHashtags] = useState((post.hashtags ?? []).join(" "));
  const [showPlatforms, setShowPlatforms] = useState(
    Boolean(post.caption_instagram || post.caption_tiktok || post.caption_linkedin),
  );

  const [isSaving, setIsSaving] = useState(false);
  const [instructions, setInstructions] = useState("");
  const [isRewriting, setIsRewriting] = useState(false);
  const [isRegenerating, setIsRegenerating] = useState(false);
  const [regenerated, setRegenerated] = useState<GeneratedImage | null>(null);
  const [error, setError] = useState<string | null>(null);

  const published = post.status === "published";

  useEffect(() => {
    closeRef.current?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  usePolling({
    enabled: regenerated?.status === "generating",
    intervalMs: 3000,
    callback: async () => {
      if (!regenerated) {
        return;
      }
      const refreshed = await apiFetch<GeneratedImage>(`/images/${regenerated.id}`);
      setRegenerated(refreshed);
      if (refreshed.status === "cached" || refreshed.status === "saved") {
        notify(t("postEdit.regenerateDone"), "success");
        await onReload?.();
      }
      if (refreshed.status === "failed") {
        notify(t("postEdit.regenerateFailed"), "error");
      }
    },
  });

  const applyText = (draft: PostDraft) => {
    setCaption(draft.caption ?? "");
    setCaptionInstagram(draft.caption_instagram ?? "");
    setCaptionTikTok(draft.caption_tiktok ?? "");
    setCaptionLinkedIn(draft.caption_linkedin ?? "");
    setHashtags((draft.hashtags ?? []).join(" "));
    onUpdated({ ...draft, images: post.images, videos: post.videos });
  };

  const save = async () => {
    if (!caption.trim() && !captionInstagram.trim() && !captionTikTok.trim() && !captionLinkedIn.trim()) {
      setError(t("postEdit.needCaption"));
      return;
    }
    setIsSaving(true);
    setError(null);
    try {
      const updated = await apiFetch<PostDraft>(`/posts/${post.id}`, {
        method: "PUT",
        body: JSON.stringify({
          caption,
          caption_instagram: captionInstagram,
          caption_tiktok: captionTikTok,
          caption_linkedin: captionLinkedIn,
          hashtags: hashtags.split(/[\s,]+/).map((tag) => tag.trim()).filter(Boolean),
        }),
      });
      applyText(updated);
      notify(t("postEdit.saved"), "success");
    } catch (caughtError) {
      setError(caughtError instanceof ApiError ? caughtError.message : t("postEdit.saveFailed"));
    } finally {
      setIsSaving(false);
    }
  };

  const rewrite = async () => {
    const trimmed = instructions.trim();
    if (!trimmed) {
      return;
    }
    setIsRewriting(true);
    setError(null);
    try {
      const updated = await apiFetch<PostDraft>(`/posts/${post.id}/text/rewrite`, {
        method: "POST",
        body: JSON.stringify({
          instructions: trimmed,
          language: client.language,
          model: textModel.provider || undefined,
        }),
      });
      applyText(updated);
      setInstructions("");
      setShowPlatforms(true);
      notifyMeChanged();
      notify(t("postEdit.rewritten"), "success");
    } catch (caughtError) {
      setError(caughtError instanceof ApiError ? caughtError.message : t("postEdit.rewriteFailed"));
    } finally {
      setIsRewriting(false);
    }
  };

  const regenerate = async () => {
    setIsRegenerating(true);
    setError(null);
    try {
      const image = await apiFetch<GeneratedImage>(`/posts/${post.id}/media/regenerate`, {
        method: "POST",
        body: JSON.stringify({ model: imageModel.provider || undefined }),
      });
      setRegenerated(image);
      notifyMeChanged();
      notify(t("postEdit.regenerateStarted"), "success");
    } catch (caughtError) {
      setError(caughtError instanceof ApiError ? caughtError.message : t("postEdit.regenerateFailed"));
    } finally {
      setIsRegenerating(false);
    }
  };

  return (
    <div className="fixed inset-0 z-[70] flex items-center justify-center bg-black/70 p-2 sm:p-4" onClick={onClose}>
      <div
        aria-label={t("postEdit.title")}
        aria-modal="true"
        className="relative max-h-full w-full max-w-2xl overflow-y-auto overscroll-contain rounded-[var(--radius)] border border-border bg-background p-4"
        onClick={(event) => event.stopPropagation()}
        role="dialog"
      >
        <button
          ref={closeRef}
          aria-label={t("common.close")}
          className="absolute right-2 top-2 inline-flex h-11 w-11 items-center justify-center rounded-full text-foreground/70 hover:bg-sidebar"
          onClick={onClose}
          type="button"
        >
          <X className="h-5 w-5" />
        </button>
        <h3 className="pr-10 text-lg font-semibold text-foreground">{t("postEdit.title", { id: post.id })}</h3>
        <p className="mt-1 text-sm text-foreground/65">{t("postEdit.hint")}</p>

        {published ? (
          <p className="mt-3 rounded-[var(--radius-control)] border border-border bg-sidebar px-3 py-2 text-sm text-foreground/70">
            {t("postEdit.publishedHint")}
          </p>
        ) : null}

        <div className="mt-4 space-y-3">
          <label className="block text-xs uppercase tracking-wide text-foreground/60" htmlFor="post-edit-caption">
            {t("postEdit.caption")}
            <textarea
              className={`${fieldClass} mt-1.5 normal-case tracking-normal`}
              disabled={published}
              id="post-edit-caption"
              onChange={(event) => setCaption(event.target.value)}
              rows={5}
              value={caption}
            />
          </label>

          <div>
            <button
              aria-expanded={showPlatforms}
              className={outlineButton}
              onClick={() => setShowPlatforms((open) => !open)}
              type="button"
            >
              <Pencil className="h-4 w-4" /> {t("postEdit.platforms")}
            </button>
          </div>

          {showPlatforms ? (
            <div className="space-y-3 rounded-[var(--radius-control)] border border-border bg-sidebar p-3">
              {([
                { key: "instagram", label: "Instagram", value: captionInstagram, set: setCaptionInstagram },
                { key: "tiktok", label: "TikTok", value: captionTikTok, set: setCaptionTikTok },
                { key: "linkedin", label: "LinkedIn", value: captionLinkedIn, set: setCaptionLinkedIn },
              ] as const).map((field) => (
                <label key={field.key} className="block text-xs uppercase tracking-wide text-foreground/60" htmlFor={`post-edit-${field.key}`}>
                  {field.label}
                  <textarea
                    className={`${fieldClass} mt-1.5 normal-case tracking-normal`}
                    disabled={published}
                    id={`post-edit-${field.key}`}
                    onChange={(event) => field.set(event.target.value)}
                    rows={3}
                    value={field.value}
                  />
                </label>
              ))}
            </div>
          ) : null}

          <label className="block text-xs uppercase tracking-wide text-foreground/60" htmlFor="post-edit-hashtags">
            {t("postEdit.hashtags")}
            <input
              className={`${fieldClass} mt-1.5 normal-case tracking-normal`}
              disabled={published}
              id="post-edit-hashtags"
              onChange={(event) => setHashtags(event.target.value)}
              placeholder="#tag #another"
              value={hashtags}
            />
            <span className="mt-1 block text-xs normal-case tracking-normal text-foreground/50">{t("postEdit.hashtagsHint")}</span>
          </label>
        </div>

        {error ? <p className="mt-3 text-sm text-[var(--destructive)]">{error}</p> : null}

        <button className={`${primaryButton} mt-4 w-full`} disabled={published || isSaving} onClick={() => void save()} type="button">
          {isSaving ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Save className="h-4 w-4" />}
          {isSaving ? t("postEdit.saving") : t("postEdit.save")}
        </button>

        <section aria-labelledby="post-edit-ai-heading" className="mt-5 rounded-[var(--radius)] border border-border bg-sidebar p-3">
          <h4 className="flex items-center gap-2 text-sm font-semibold text-foreground" id="post-edit-ai-heading">
            <Sparkles className="h-4 w-4 text-[var(--accent)]" /> {t("postEdit.rewriteTitle")}
          </h4>
          <p className="mt-1 text-xs text-foreground/60">{t("postEdit.rewriteHint")}</p>
          <textarea
            aria-label={t("postEdit.rewritePlaceholder")}
            className={`${fieldClass} mt-2`}
            disabled={published || isRewriting}
            onChange={(event) => setInstructions(event.target.value)}
            placeholder={t("postEdit.rewritePlaceholder")}
            rows={2}
            value={instructions}
          />
          <div className="mt-2">
            <TextModelPicker disabled={published || isRewriting} models={textModel.models} onChange={textModel.setProvider} provider={textModel.provider} />
          </div>
          <CostEstimate compact cost={textModel.estimate} />
          <button
            className={`${outlineButton} mt-2 w-full`}
            disabled={published || isRewriting || !instructions.trim()}
            onClick={() => void rewrite()}
            type="button"
          >
            {isRewriting ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Sparkles className="h-4 w-4" />}
            {isRewriting ? t("postEdit.rewriting") : t("postEdit.rewrite")}
          </button>
        </section>

        <section aria-labelledby="post-edit-media-heading" className="mt-4 rounded-[var(--radius)] border border-border bg-sidebar p-3">
          <h4 className="flex items-center gap-2 text-sm font-semibold text-foreground" id="post-edit-media-heading">
            <RefreshCcw className="h-4 w-4 text-[var(--accent)]" /> {t("postEdit.mediaTitle")}
          </h4>
          <p className="mt-1 text-xs text-foreground/60">{t("postEdit.mediaHint")}</p>
          <div className="mt-2">
            <ImageModelPicker disabled={published || isRegenerating} options={imageModel} />
          </div>
          <CostEstimate compact cost={imageModel.estimate} insufficient={imageModel.insufficient} />
          <button
            className={`${outlineButton} mt-2 w-full`}
            disabled={published || isRegenerating || imageModel.insufficient || regenerated?.status === "generating"}
            onClick={() => void regenerate()}
            type="button"
          >
            {isRegenerating || regenerated?.status === "generating" ? (
              <LoaderCircle className="h-4 w-4 animate-spin" />
            ) : (
              <RefreshCcw className="h-4 w-4" />
            )}
            {regenerated?.status === "generating" ? t("postEdit.regenerating") : t("postEdit.regenerate")}
          </button>
          {regenerated?.status === "generating" ? (
            <p className="mt-2 text-xs text-foreground/60">{t("postEdit.regeneratingHint")}</p>
          ) : null}
          {regenerated?.status === "failed" ? (
            <p className="mt-2 text-xs text-[var(--destructive)]">{t("postEdit.regenerateFailed")}</p>
          ) : null}
          {regenerated && (regenerated.status === "cached" || regenerated.status === "saved") && regenerated.url ? (
            <img
              alt={t("postEdit.mediaTitle")}
              className="mt-3 w-full rounded-[var(--radius-control)] border border-border"
              src={buildAuthenticatedMediaUrl(regenerated, "images") ?? ""}
            />
          ) : null}
        </section>
      </div>
    </div>
  );
}
