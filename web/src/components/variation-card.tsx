"use client";

import { useMemo, useState } from "react";
import { Image as ImageIcon, LoaderCircle, Pencil, RefreshCcw, Save, Trash2, Video } from "lucide-react";
import { CostEstimate, VideoOptionsPicker, useVideoOptions } from "@/components/model-picker";
import { notifyMeChanged } from "@/hooks/use-me";
import { usePolling } from "@/hooks/use-polling";
import { apiFetch, ApiError } from "@/lib/api";
import { buildAuthenticatedMediaUrl, getVariationHashtags, getVariationText } from "@/lib/media";
import { formatDateTime } from "@/lib/utils";
import { useToast } from "@/contexts/toast-context";
import type { Client, GeneratedImage, GeneratedVideo, PostDraft, PostVariation } from "@/types/api";

function serializeVariation(caption: string, hashtags: string[], imagePrompt: unknown) {
  return `Caption: ${caption}\nHashtags: ${hashtags.join(" ")}\nImage prompt: ${typeof imagePrompt === "string" ? imagePrompt : ""}`;
}

type VariationCardProps = {
  client: Client;
  topic: string;
  variation: PostVariation;
  variationIndex: number;
  model?: string;
  onRegenerate: () => void;
};

export function VariationCard({ client, topic, variation: baseVariation, variationIndex, model, onRegenerate }: VariationCardProps) {
  const { notify } = useToast();
  const videoOptions = useVideoOptions();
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
  // Tied to the variation it modified so a regenerate resets the edit.
  const [modified, setModified] = useState<{ base: PostVariation; value: PostVariation } | null>(null);
  const variation = modified?.base === baseVariation ? modified.value : baseVariation;
  const caption = useMemo(() => getVariationText(variation), [variation]);
  const hashtags = useMemo(() => getVariationHashtags(variation), [variation]);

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

  const saveDraft = async () => {
    if (draft) {
      notify("Draft already saved.", "info");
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
          caption,
          hashtags,
        }),
      });
      setDraft(created);
      notify("Draft saved.", "success");
      return created;
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : "Failed to save draft.";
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
          prompt: caption,
          variation_index: variationIndex,
          language: client.language,
        }),
      });
      setImage(created);
      notifyMeChanged();
      notify("Image generation started.", "success");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : "Failed to generate image.");
    } finally {
      setIsGeneratingImage(false);
    }
  };

  const keepImage = async () => {
    if (!image) {
      return;
    }

    setIsKeepingImage(true);
    try {
      const savedDraft = await saveDraft();
      await apiFetch<void>(`/images/${image.id}/keep`, {
        method: "POST",
        body: JSON.stringify({ post_draft_id: savedDraft.id }),
      });
      setImage((current) => (current ? { ...current, status: "saved", post_draft_id: savedDraft.id } : current));
      notify("Image kept for this draft.", "success");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : "Failed to keep image.");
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
      notify("Image discarded.", "info");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : "Failed to discard image.");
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
          original_text: serializeVariation(caption, hashtags, variation.image_prompt),
          instructions: trimmed,
          language: client.language,
          model: model || undefined,
        }),
      });
      notifyMeChanged();
      setModified({ base: baseVariation, value: response.variation });
      setDraft(null);
      setIsModifyOpen(false);
      setInstructions("");
      notify("Post idea updated.", "success");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : "Failed to modify post idea.");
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
      notify("Video generation started.", "success");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : "Failed to generate video.");
    } finally {
      setIsGeneratingVideo(false);
    }
  };

  const keepVideo = async () => {
    if (!video) {
      return;
    }

    setIsKeepingVideo(true);
    try {
      const savedDraft = await saveDraft();
      await apiFetch<void>(`/videos/${video.id}/keep`, {
        method: "POST",
        body: JSON.stringify({ post_draft_id: savedDraft.id }),
      });
      setVideo((current) => (current ? { ...current, status: "saved", post_draft_id: savedDraft.id } : current));
      notify("Video kept for this draft.", "success");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : "Failed to keep video.");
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
      notify("Video discarded.", "info");
    } catch (caughtError) {
      setActionError(caughtError instanceof ApiError ? caughtError.message : "Failed to discard video.");
    }
  };

  return (
    <div className="rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <p className="text-xs uppercase tracking-[0.16em] text-foreground/45">Variation {variationIndex + 1}</p>
          <p className="mt-2 whitespace-pre-wrap break-words text-sm leading-6 text-foreground">{caption || topic}</p>
        </div>
        {draft ? (
          <span className="rounded-full border border-[var(--accent)] px-2 py-1 text-[10px] uppercase tracking-wide text-[var(--accent)]">
            Saved draft
          </span>
        ) : null}
      </div>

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
        <button
          className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background"
          disabled={isSaving}
          onClick={() => void saveDraft()}
          type="button"
        >
          {isSaving ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Save className="h-4 w-4" />} 💾 Save
        </button>
        <button
          className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background"
          onClick={onRegenerate}
          type="button"
        >
          <RefreshCcw className="h-4 w-4" /> 🔄 Regenerate
        </button>
        <button
          className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background"
          onClick={() => setIsModifyOpen((open) => !open)}
          type="button"
        >
          <Pencil className="h-4 w-4" /> ✏️ Modify
        </button>
        <button
          className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background disabled:opacity-60"
          disabled={isGeneratingImage}
          onClick={() => void generateImage()}
          type="button"
        >
          {isGeneratingImage ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <ImageIcon className="h-4 w-4" />} 🎨 Generate Image
        </button>
      </div>

      {isModifyOpen ? (
        <div className="mt-3 rounded-[var(--radius-control)] border border-border bg-background p-3">
          <textarea
            className="w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none sm:text-sm transition-colors focus:border-[var(--accent)]"
            onChange={(event) => setInstructions(event.target.value)}
            placeholder="How should this post change? e.g. make it shorter and more playful"
            rows={3}
            value={instructions}
          />
          <button
            className="mt-3 inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
            disabled={isModifying || !instructions.trim()}
            onClick={() => void modifyVariation()}
            type="button"
          >
            {isModifying ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null} Apply changes
          </button>
        </div>
      ) : null}

      {actionError ? <p className="mt-3 text-sm text-[var(--destructive)]">{actionError}</p> : null}

      {image ? (
        <div className="mt-5 rounded-[var(--radius)] border border-border bg-background p-3 sm:p-4">
          <div className="flex items-center justify-between gap-3">
            <div>
              <p className="text-sm font-medium text-foreground">Media canvas</p>
              <p className="text-xs text-foreground/60">Image requested {formatDateTime(image.created_at)}</p>
            </div>
            <span className="rounded-full border border-border px-2 py-1 text-[10px] uppercase tracking-wide text-foreground/60">
              {image.status}
            </span>
          </div>

          {image.status === "generating" ? (
            <div className="mt-4 flex items-center gap-2 rounded-[var(--radius-control)] border border-border bg-sidebar px-3 py-4 text-sm text-foreground/70">
              <LoaderCircle className="h-4 w-4 animate-spin" /> ⏳ Generating image… polling every 3 seconds.
            </div>
          ) : null}

          {image.status === "failed" ? (
            <p className="mt-4 text-sm text-[var(--destructive)]">Image generation failed. Try again.</p>
          ) : null}

          {(image.status === "cached" || image.status === "saved") && image.url ? (
            <img
              alt={`Generated media for ${client.name}`}
              className="mt-4 w-full rounded-[var(--radius)] border border-border object-cover"
              src={buildAuthenticatedMediaUrl(image, "images") ?? ""}
            />
          ) : null}

          {image.status === "cached" || image.status === "saved" ? (
            <div className="mt-4 space-y-3 rounded-[var(--radius-control)] border border-border bg-sidebar p-3">
              <VideoOptionsPicker disabled={isGeneratingVideo} options={videoOptions} />
              <CostEstimate cost={videoOptions.estimate} insufficient={videoOptions.insufficient} />
            </div>
          ) : null}

          <div className="mt-4 flex flex-wrap gap-2">
            <button
              className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-sidebar disabled:opacity-60"
              disabled={(image.status !== "cached" && image.status !== "saved") || isGeneratingVideo || videoOptions.insufficient}
              onClick={() => void generateVideo()}
              type="button"
            >
              {isGeneratingVideo ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Video className="h-4 w-4" />} 🎬 Generate Video
            </button>
            <button
              className="min-h-11 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
              disabled={image.status !== "cached" || isKeepingImage}
              onClick={() => void keepImage()}
              type="button"
            >
              💾 Keep
            </button>
            <button
              className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-[var(--destructive)] px-3 py-2 text-sm text-[var(--destructive)] transition-colors hover:bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))]"
              onClick={() => void discardImage()}
              type="button"
            >
              <Trash2 className="h-4 w-4" /> 🚫 Discard
            </button>
          </div>
        </div>
      ) : null}

      {video ? (
        <div className="mt-5 rounded-[var(--radius)] border border-border bg-background p-3 sm:p-4">
          <div className="flex items-center justify-between gap-3">
            <div>
              <p className="text-sm font-medium text-foreground">Video cut</p>
              <p className="text-xs text-foreground/60">Requested {formatDateTime(video.created_at)}</p>
            </div>
            <span className="rounded-full border border-border px-2 py-1 text-[10px] uppercase tracking-wide text-foreground/60">
              {video.status}
            </span>
          </div>

          {video.status === "generating" ? (
            <div className="mt-4 flex items-center gap-2 rounded-[var(--radius-control)] border border-border bg-sidebar px-3 py-4 text-sm text-foreground/70">
              <LoaderCircle className="h-4 w-4 animate-spin" /> ⏳ Generating video… polling every 5 seconds.
            </div>
          ) : null}

          {video.status === "failed" ? (
            <p className="mt-4 text-sm text-[var(--destructive)]">Video generation failed. Try again.</p>
          ) : null}

          {(video.status === "cached" || video.status === "saved") && video.url ? (
            <video
              className="mt-4 w-full rounded-[var(--radius)] border border-border"
              controls
              src={buildAuthenticatedMediaUrl(video, "videos") ?? ""}
            >
              <track default kind="captions" label="Generated video" srcLang="en" />
            </video>
          ) : null}

          <div className="mt-4 flex flex-wrap gap-2">
            <button
              className="min-h-11 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
              disabled={video.status !== "cached" || isKeepingVideo}
              onClick={() => void keepVideo()}
              type="button"
            >
              💾 Keep
            </button>
            <button
              className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-[var(--destructive)] px-3 py-2 text-sm text-[var(--destructive)] transition-colors hover:bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))]"
              onClick={() => void discardVideo()}
              type="button"
            >
              <Trash2 className="h-4 w-4" /> 🚫 Discard
            </button>
          </div>
        </div>
      ) : null}
    </div>
  );
}
