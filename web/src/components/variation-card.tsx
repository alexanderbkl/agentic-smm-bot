"use client";

import { useMemo, useRef, useState } from "react";
import { Expand, Image as ImageIcon, ImagePlus, LoaderCircle, Pencil, RefreshCcw, Save, Trash2, Video } from "lucide-react";
import { MediaModal, type MediaModalItem } from "@/components/media-modal";
import { CostBadge } from "@/components/cost-badge";
import { ImageEditModal } from "@/components/image-edit-modal";
import { CostEstimate, ImageModelPicker, VideoOptionsPicker, useImageModel, useVideoOptions } from "@/components/model-picker";
import { PostActions, type PostActionMode } from "@/components/post-actions";
import { UploadMediaButton, type UploadedMedia } from "@/components/upload-media-button";
import { useT } from "@/contexts/i18n-context";
import { notifyMeChanged } from "@/hooks/use-me";
import { usePolling } from "@/hooks/use-polling";
import { apiFetch, ApiError } from "@/lib/api";
import { buildAuthenticatedMediaUrl, getPlatformCaptions, getVariationHashtags, getVariationText } from "@/lib/media";
import { cn, formatDateTime } from "@/lib/utils";
import { useToast } from "@/contexts/toast-context";
import type { Client, GeneratedImage, GeneratedVideo, PostDraft, PostVariation } from "@/types/api";

function serializeVariation(caption: string, hashtags: string[], imagePrompt: unknown) {
  return `Caption: ${caption}\nHashtags: ${hashtags.join(" ")}\nImage prompt: ${typeof imagePrompt === "string" ? imagePrompt : ""}`;
}

type CaptionTab = "general" | "instagram" | "tiktok" | "linkedin";

type VariationCardProps = {
  client: Client;
  topic: string;
  variation: PostVariation;
  variationIndex: number;
  model?: string;
  sessionId?: number;
  onRegenerate: () => void;
};

const outlineButton =
  "inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background disabled:opacity-60";

export function VariationCard({ client, topic, variation: baseVariation, variationIndex, model, sessionId, onRegenerate }: VariationCardProps) {
  const { notify } = useToast();
  const t = useT();
  const videoOptions = useVideoOptions();
  const imageEstimate = useImageModel();
  const [isEditOpen, setIsEditOpen] = useState(false);
  const [draft, setDraft] = useState<PostDraft | null>(null);
  const [image, setImage] = useState<GeneratedImage | null>(null);
  const [video, setVideo] = useState<GeneratedVideo | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [isSaving, setIsSaving] = useState(false);
  const [isGeneratingImage, setIsGeneratingImage] = useState(false);
  const [isGeneratingVideo, setIsGeneratingVideo] = useState(false);
  const [isKeepingImage, setIsKeepingImage] = useState(false);
  const [isKeepingVideo, setIsKeepingVideo] = useState(false);
  const [isModifyOpen, setIsModifyOpen] = useState(false);
  const [instructions, setInstructions] = useState("");
  const [isModifying, setIsModifying] = useState(false);
  const [captionTab, setCaptionTab] = useState<CaptionTab>("general");
  const [postActionMode, setPostActionMode] = useState<PostActionMode>(null);
  const [modalItem, setModalItem] = useState<MediaModalItem | null>(null);
  const postActionsRef = useRef<HTMLDivElement | null>(null);
  // Tied to the variation it modified so a regenerate resets the edit.
  const [modified, setModified] = useState<{ base: PostVariation; value: PostVariation } | null>(null);
  const variation = modified?.base === baseVariation ? modified.value : baseVariation;
  const caption = useMemo(() => getVariationText(variation), [variation]);
  const hashtags = useMemo(() => getVariationHashtags(variation), [variation]);
  const imagePrompt = useMemo(() => {
    const prompt = typeof variation.image_prompt === "string" ? variation.image_prompt.trim() : "";
    return prompt || caption;
  }, [caption, variation.image_prompt]);
  const platformCaptions = useMemo(() => getPlatformCaptions(variation), [variation]);
  const captionTabs: { key: CaptionTab; label: string; text: string }[] = [
    { key: "general", label: t("variation.captionGeneral"), text: caption },
    ...(platformCaptions.instagram ? [{ key: "instagram" as const, label: "Instagram", text: platformCaptions.instagram }] : []),
    ...(platformCaptions.tiktok ? [{ key: "tiktok" as const, label: "TikTok", text: platformCaptions.tiktok }] : []),
    ...(platformCaptions.linkedin ? [{ key: "linkedin" as const, label: "LinkedIn", text: platformCaptions.linkedin }] : []),
  ];
  const activeCaption = captionTabs.find((tab) => tab.key === captionTab) ?? captionTabs[0];
  const imageReady = image?.status === "cached" || image?.status === "saved";
  const videoReady = video?.status === "cached" || video?.status === "saved";
  const hasKeptMedia = image?.status === "saved" || video?.status === "saved";
  const hasMedia = hasKeptMedia || imageReady || videoReady;

  usePolling({
    enabled: image?.status === "generating",
    intervalMs: 3000,
    callback: async () => {
      if (!image) {
        return;
      }

      const refreshed = await apiFetch<GeneratedImage>(`/images/${image.id}`);
      setImage(refreshed);
    },
  });

  usePolling({
    enabled: video?.status === "generating",
    intervalMs: 5000,
    callback: async () => {
      if (!video) {
        return;
      }

      const refreshed = await apiFetch<GeneratedVideo>(`/videos/${video.id}`);
      setVideo(refreshed);
    },
  });

  const openPostActions = (mode: Exclude<PostActionMode, null>) => {
    setPostActionMode(mode);
    window.requestAnimationFrame(() => {
      postActionsRef.current?.scrollIntoView({ behavior: "smooth", block: "center" });
    });
  };

  const postActionToastOptions = () => ({
    actions: [
      { label: `🚀 ${t("post.publishNow")}`, onClick: () => openPostActions("publish") },
      { label: `🗓 ${t("post.schedule")}`, onClick: () => openPostActions("schedule") },
    ],
  });

  const saveDraft = async (options?: { silent?: boolean }) => {
    if (draft) {
      if (!options?.silent) {
        notify(t("variation.alreadySaved"), "info", postActionToastOptions());
      }
      return draft;
    }

    setIsSaving(true);
    setActionError(null);
    try {
      const created = await apiFetch<PostDraft>("/posts", {
        method: "POST",
        body: JSON.stringify({
          client_id: client.id,
          variation_index: variationIndex,
          ...(sessionId ? { session_id: sessionId } : {}),
          caption,
          hashtags,
          image_prompt: imagePrompt,
          ...(platformCaptions.instagram ? { caption_instagram: platformCaptions.instagram } : {}),
          ...(platformCaptions.tiktok ? { caption_tiktok: platformCaptions.tiktok } : {}),
          ...(platformCaptions.linkedin ? { caption_linkedin: platformCaptions.linkedin } : {}),
        }),
      });
      setDraft(created);
      if (!options?.silent) {
        notify(t(imageReady ? "variation.savedWithImageHint" : "variation.saved"), "success", postActionToastOptions());
      }
      return created;
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : t("variation.saveFailed");
      setActionError(message);
      throw caughtError;
    } finally {
      setIsSaving(false);
    }
  };

  const generateImage = async () => {
    setIsGeneratingImage(true);
    setActionError(null);
    setVideo(null);
    try {
      const created = await apiFetch<GeneratedImage>("/images", {
        method: "POST",
        body: JSON.stringify({
          client_id: client.id,
          prompt: imagePrompt,
          variation_index: variationIndex,
          language: client.language,
          model: imageEstimate.provider || undefined,
        }),
      });
      setImage(created);
      notifyMeChanged();
      notify(t("variation.imageStarted"), "success");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : t("variation.imageFailed"));
    } finally {
      setIsGeneratingImage(false);
    }
  };

  const handleUploaded = (media: UploadedMedia) => {
    if (media.kind === "image") {
      setImage(media.image);
      setVideo(null);
    } else {
      setVideo(media.video);
    }
  };

  const keepImage = async () => {
    if (!image) {
      return;
    }

    setIsKeepingImage(true);
    try {
      const savedDraft = await saveDraft({ silent: true });
      await apiFetch<void>(`/images/${image.id}/keep`, {
        method: "POST",
        body: JSON.stringify({ post_draft_id: savedDraft.id }),
      });
      setImage((current) => (current ? { ...current, status: "saved", post_draft_id: savedDraft.id } : current));
      notify(t("variation.imageKept"), "success", postActionToastOptions());
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : t("variation.keepImageFailed"));
    } finally {
      setIsKeepingImage(false);
    }
  };

  const discardImage = async () => {
    if (!image) {
      return;
    }

    try {
      await apiFetch<void>(`/images/${image.id}/discard`, { method: "POST" });
      setImage(null);
      setVideo(null);
      notify(t("variation.imageDiscarded"), "info");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : t("variation.discardImageFailed"));
    }
  };

  const modifyVariation = async () => {
    const trimmed = instructions.trim();
    if (!trimmed) {
      return;
    }

    setIsModifying(true);
    setActionError(null);
    try {
      const response = await apiFetch<{ variation: PostVariation }>("/llm/post-ideas/modify", {
        method: "POST",
        body: JSON.stringify({
          client_id: client.id,
          ...(sessionId ? { session_id: sessionId, variation_index: variationIndex } : {}),
          original_text: serializeVariation(caption, hashtags, variation.image_prompt),
          instructions: trimmed,
          language: client.language,
          model: model || undefined,
        }),
      });
      notifyMeChanged();
      setModified({ base: baseVariation, value: response.variation });
      setDraft(null);
      setPostActionMode(null);
      setCaptionTab("general");
      setIsModifyOpen(false);
      setInstructions("");
      notify(t("variation.modified"), "success");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : t("variation.modifyFailed"));
    } finally {
      setIsModifying(false);
    }
  };

  const generateVideo = async () => {
    if (!image) {
      return;
    }

    setIsGeneratingVideo(true);
    setActionError(null);
    try {
      const created = await apiFetch<GeneratedVideo>("/videos", {
        method: "POST",
        body: JSON.stringify({
          image_id: image.id,
          language: client.language,
          model: videoOptions.provider || undefined,
          duration_seconds: videoOptions.duration,
        }),
      });
      setVideo(created);
      notifyMeChanged();
      notify(t("variation.videoStarted"), "success");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : t("variation.videoFailed"));
    } finally {
      setIsGeneratingVideo(false);
    }
  };

  // Lets publish/schedule work straight after generation: saves the draft and
  // attaches any not-yet-kept media before the publish request.
  const ensureDraft = async () => {
    const savedDraft = await saveDraft({ silent: true });
    if (image?.status === "cached") {
      await apiFetch<void>(`/images/${image.id}/keep`, {
        method: "POST",
        body: JSON.stringify({ post_draft_id: savedDraft.id }),
      });
      setImage((current) => (current ? { ...current, status: "saved", post_draft_id: savedDraft.id } : current));
    }
    if (video?.status === "cached") {
      await apiFetch<void>(`/videos/${video.id}/keep`, {
        method: "POST",
        body: JSON.stringify({ post_draft_id: savedDraft.id }),
      });
      setVideo((current) => (current ? { ...current, status: "saved", post_draft_id: savedDraft.id } : current));
    }
    return savedDraft.id;
  };

  const keepVideo = async () => {
    if (!video) {
      return;
    }

    setIsKeepingVideo(true);
    try {
      const savedDraft = await saveDraft({ silent: true });
      await apiFetch<void>(`/videos/${video.id}/keep`, {
        method: "POST",
        body: JSON.stringify({ post_draft_id: savedDraft.id }),
      });
      setVideo((current) => (current ? { ...current, status: "saved", post_draft_id: savedDraft.id } : current));
      notify(t("variation.videoKept"), "success", postActionToastOptions());
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : t("variation.keepVideoFailed"));
    } finally {
      setIsKeepingVideo(false);
    }
  };

  const discardVideo = async () => {
    if (!video) {
      return;
    }

    try {
      await apiFetch<void>(`/videos/${video.id}/discard`, { method: "POST" });
      setVideo(null);
      notify(t("variation.videoDiscarded"), "info");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : t("variation.discardVideoFailed"));
    }
  };

  return (
    <div className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <p className="text-xs uppercase tracking-[0.16em] text-foreground/60">{t("variation.title", { n: variationIndex + 1 })}</p>
        {draft ? (
          <span className="rounded-full border border-[var(--accent)] px-2 py-1 text-[10px] uppercase tracking-wide text-[var(--accent)]">
            {t("variation.savedBadge")}
          </span>
        ) : null}
      </div>

      {captionTabs.length > 1 ? (
        <div aria-label={t("variation.captionTabs")} className="mt-3 inline-flex flex-wrap gap-1 rounded-[var(--radius-control)] border border-border bg-background p-1" role="tablist">
          {captionTabs.map((tab) => (
            <button
              key={tab.key}
              aria-selected={activeCaption.key === tab.key}
              className={cn(
                "min-h-8 rounded-[var(--radius-control)] px-2.5 py-1 text-xs transition-colors",
                activeCaption.key === tab.key ? "bg-[var(--accent)] text-white" : "text-foreground/70 hover:bg-sidebar hover:text-foreground",
              )}
              onClick={() => setCaptionTab(tab.key)}
              role="tab"
              type="button"
            >
              {tab.label}
            </button>
          ))}
        </div>
      ) : null}

      <p className="mt-2 whitespace-pre-wrap break-words text-sm leading-6 text-foreground" role={captionTabs.length > 1 ? "tabpanel" : undefined}>
        {activeCaption.text || topic}
      </p>

      {hashtags.length > 0 ? (
        <div className="mt-4 flex flex-wrap gap-2">
          {hashtags.map((tag) => (
            <span key={`${variationIndex}-${tag}`} className="rounded-full border border-border px-2 py-1 text-xs text-foreground/70">
              {tag.startsWith("#") ? tag : `#${tag}`}
            </span>
          ))}
        </div>
      ) : null}

      <div className="mt-4 flex flex-wrap gap-2">
        <button className={outlineButton} disabled={isSaving} onClick={() => void saveDraft().catch(() => undefined)} type="button">
          {isSaving ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Save className="h-4 w-4" />} {t("variation.save")}
        </button>
        <button className={outlineButton} onClick={onRegenerate} type="button">
          <RefreshCcw className="h-4 w-4" /> {t("variation.regenerate")}
        </button>
        <button aria-expanded={isModifyOpen} className={outlineButton} onClick={() => setIsModifyOpen((open) => !open)} type="button">
          <Pencil className="h-4 w-4" /> {t("variation.modify")}
        </button>
        <div className="inline-flex flex-wrap items-center gap-2">
          <button
            className={outlineButton}
            disabled={isGeneratingImage || imageEstimate.insufficient}
            onClick={() => void generateImage()}
            type="button"
          >
            {isGeneratingImage ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <ImageIcon className="h-4 w-4" />} {t("variation.generateImage")}
          </button>
          <CostEstimate compact cost={imageEstimate.estimate} insufficient={imageEstimate.insufficient} />
        </div>
        <UploadMediaButton getPostId={async () => (await saveDraft({ silent: true })).id} onUploaded={handleUploaded} />
        <button className={outlineButton} onClick={() => setIsEditOpen(true)} type="button">
          <ImagePlus className="h-4 w-4" /> {t("edit.open")}
        </button>
      </div>
      <div className="mt-3">
        <ImageModelPicker disabled={isGeneratingImage} options={imageEstimate} />
      </div>

      {isModifyOpen ? (
        <div className="mt-3 rounded-[var(--radius-control)] border border-border bg-background p-3">
          <textarea
            aria-label={t("variation.modifyPlaceholder")}
            className="w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none sm:text-sm transition-colors focus:border-[var(--accent)]"
            onChange={(event) => setInstructions(event.target.value)}
            placeholder={t("variation.modifyPlaceholder")}
            rows={3}
            value={instructions}
          />
          <button
            className="mt-3 inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
            disabled={isModifying || !instructions.trim()}
            onClick={() => void modifyVariation()}
            type="button"
          >
            {isModifying ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null} {t("variation.applyChanges")}
          </button>
        </div>
      ) : null}

      {actionError ? <p className="mt-3 text-sm text-[var(--destructive)]">{actionError}</p> : null}

      {draft || hasMedia ? (
        <PostActions
          ref={postActionsRef}
          client={client}
          ensureDraft={ensureDraft}
          hasMedia={hasMedia}
          mode={postActionMode}
          onModeChange={setPostActionMode}
          postId={draft?.id ?? 0}
        />
      ) : null}

      {image ? (
        <div className="mt-5 rounded-[var(--radius)] border border-border bg-background p-3 sm:p-4">
          <div className="flex items-center justify-between gap-3">
            <div>
              <p className="text-sm font-medium text-foreground">{t("variation.mediaCanvas")}</p>
              <p className="text-xs text-foreground/60">{t("variation.imageRequested", { date: formatDateTime(image.created_at) })}</p>
            </div>
            <div className="flex flex-wrap items-center justify-end gap-2">
              <CostBadge cost={image.cost_usd} free={image.provider === "user_upload"} />
              <span className="rounded-full border border-border px-2 py-1 text-[10px] uppercase tracking-wide text-foreground/60">
                {t(`status.${image.status}`)}
              </span>
            </div>
          </div>

          {image.status === "generating" ? (
            <div className="mt-4 flex items-center gap-2 rounded-[var(--radius-control)] border border-border bg-sidebar px-3 py-4 text-sm text-foreground/70">
              <LoaderCircle className="h-4 w-4 animate-spin" /> {t("variation.imageGenerating")}
            </div>
          ) : null}

          {image.status === "failed" ? (
            <p className="mt-4 text-sm text-[var(--destructive)]">{t("variation.imageGenerationFailed")}</p>
          ) : null}

          {imageReady && image.url ? (
            <button
              aria-label={t("media.enlarge")}
              className="group relative mt-4 block w-full cursor-zoom-in overflow-hidden rounded-[var(--radius)] border border-border focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--accent)]"
              onClick={() => setModalItem({ kind: "images", media: image, alt: t("variation.imageAlt", { name: client.name }) })}
              type="button"
            >
              <img
                alt={t("variation.imageAlt", { name: client.name })}
                className="w-full object-cover"
                src={buildAuthenticatedMediaUrl(image, "images") ?? ""}
              />
              <span className="absolute right-2 top-2 inline-flex h-9 w-9 items-center justify-center rounded-full bg-black/60 text-white opacity-80 transition-opacity group-hover:opacity-100">
                <Expand className="h-4 w-4" />
              </span>
            </button>
          ) : null}

          {imageReady ? (
            <div className="mt-4 space-y-3 rounded-[var(--radius-control)] border border-border bg-sidebar p-3">
              <VideoOptionsPicker disabled={isGeneratingVideo} options={videoOptions} />
              <CostEstimate cost={videoOptions.estimate} insufficient={videoOptions.insufficient} />
            </div>
          ) : null}

          <div className="mt-4 flex flex-wrap gap-2">
            <button
              className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-sidebar disabled:opacity-60"
              disabled={!imageReady || isGeneratingVideo || videoOptions.insufficient}
              onClick={() => void generateVideo()}
              type="button"
            >
              {isGeneratingVideo ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Video className="h-4 w-4" />} {t("variation.generateVideo")}
            </button>
            <button
              className="min-h-11 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
              disabled={image.status !== "cached" || isKeepingImage}
              onClick={() => void keepImage()}
              type="button"
            >
              {image.status === "saved" ? t("variation.kept") : t("variation.keep")}
            </button>
            <button
              className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-[var(--destructive)] px-3 py-2 text-sm text-[var(--destructive)] transition-colors hover:bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))]"
              onClick={() => void discardImage()}
              type="button"
            >
              <Trash2 className="h-4 w-4" /> {t("variation.discard")}
            </button>
          </div>
        </div>
      ) : null}

      {video ? (
        <div className="mt-5 rounded-[var(--radius)] border border-border bg-background p-3 sm:p-4">
          <div className="flex items-center justify-between gap-3">
            <div>
              <p className="text-sm font-medium text-foreground">{t("variation.videoCut")}</p>
              <p className="text-xs text-foreground/60">{t("variation.requested", { date: formatDateTime(video.created_at) })}</p>
            </div>
            <div className="flex flex-wrap items-center justify-end gap-2">
              <CostBadge cost={video.cost_usd} free={video.provider === "user_upload"} />
              <span className="rounded-full border border-border px-2 py-1 text-[10px] uppercase tracking-wide text-foreground/60">
                {t(`status.${video.status}`)}
              </span>
            </div>
          </div>

          {video.status === "generating" ? (
            <div className="mt-4 flex items-center gap-2 rounded-[var(--radius-control)] border border-border bg-sidebar px-3 py-4 text-sm text-foreground/70">
              <LoaderCircle className="h-4 w-4 animate-spin" /> {t("variation.videoGenerating")}
            </div>
          ) : null}

          {video.status === "failed" ? (
            <p className="mt-4 text-sm text-[var(--destructive)]">{t("variation.videoGenerationFailed")}</p>
          ) : null}

          {(video.status === "cached" || video.status === "saved") && video.url ? (
            <video
              className="mt-4 w-full rounded-[var(--radius)] border border-border"
              controls
              src={buildAuthenticatedMediaUrl(video, "videos") ?? ""}
            >
              <track default kind="captions" label={t("media.generatedVideo")} srcLang="en" />
            </video>
          ) : null}

          <div className="mt-4 flex flex-wrap gap-2">
            <button
              className="min-h-11 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
              disabled={video.status !== "cached" || isKeepingVideo}
              onClick={() => void keepVideo()}
              type="button"
            >
              {video.status === "saved" ? t("variation.kept") : t("variation.keep")}
            </button>
            <button
              className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-[var(--destructive)] px-3 py-2 text-sm text-[var(--destructive)] transition-colors hover:bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))]"
              onClick={() => void discardVideo()}
              type="button"
            >
              <Trash2 className="h-4 w-4" /> {t("variation.discard")}
            </button>
          </div>
        </div>
      ) : null}

      {modalItem ? <MediaModal item={modalItem} onClose={() => setModalItem(null)} /> : null}
      {isEditOpen ? (
        <ImageEditModal
          client={client}
          onClose={() => setIsEditOpen(false)}
          onUse={(edited) => {
            setImage(edited);
            setVideo(null);
          }}
          useLabel={t("variation.mediaCanvas")}
        />
      ) : null}
    </div>
  );
}
