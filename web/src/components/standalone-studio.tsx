"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { Image as ImageIcon, ImagePlus, LoaderCircle, Trash2, Upload, Video, X } from "lucide-react";
import { CostBadge } from "@/components/cost-badge";
import { EmptyState } from "@/components/empty-state";
import { ImageEditModal } from "@/components/image-edit-modal";
import { MediaModal, type MediaModalItem } from "@/components/media-modal";
import { CostEstimate, ImageModelPicker, VideoOptionsPicker, useImageModel, useVideoOptions } from "@/components/model-picker";
import { useClient } from "@/contexts/client-context";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { usePolling } from "@/hooks/use-polling";
import { notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import { buildAuthenticatedMediaUrl } from "@/lib/media";
import { cn, formatDateTime } from "@/lib/utils";
import type { GeneratedImage, GeneratedVideo, ImagesResponse } from "@/types/api";

type StudioMode = "image" | "video";

const MAX_SOURCE_BYTES = 50 * 1024 * 1024;

const outlineButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background disabled:opacity-60";

const primaryButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60";

const fieldClass =
  "min-h-11 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] sm:text-sm";

/** Standalone image and video creation, mirroring the bot's client-menu wizards. */
export function StandaloneStudio() {
  const { activeClient } = useClient();
  const { notify } = useToast();
  const { t } = useI18n();
  const imageModel = useImageModel();
  const videoOptions = useVideoOptions();
  const clientId = activeClient?.id;

  const [mode, setMode] = useState<StudioMode>("image");

  // Image generation state.
  const [imagePrompt, setImagePrompt] = useState("");
  const [image, setImage] = useState<GeneratedImage | null>(null);
  const [isGeneratingImage, setIsGeneratingImage] = useState(false);
  const [imageKept, setImageKept] = useState(false);
  const [editOpen, setEditOpen] = useState(false);
  const [modalItem, setModalItem] = useState<MediaModalItem | null>(null);

  // Video generation state.
  const [sourceKind, setSourceKind] = useState<"upload" | "library">("upload");
  const [uploadedFile, setUploadedFile] = useState<File | null>(null);
  const [uploadedPreview, setUploadedPreview] = useState<string | null>(null);
  const [selectedImage, setSelectedImage] = useState<GeneratedImage | null>(null);
  const [libraryImages, setLibraryImages] = useState<GeneratedImage[]>([]);
  const [libraryLoading, setLibraryLoading] = useState(false);
  const [videoPrompt, setVideoPrompt] = useState("");
  const [negativePrompt, setNegativePrompt] = useState("");
  const [video, setVideo] = useState<GeneratedVideo | null>(null);
  const [isGeneratingVideo, setIsGeneratingVideo] = useState(false);
  const [videoKept, setVideoKept] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const source = buildSource(sourceKind, uploadedFile, uploadedPreview, selectedImage);

  useEffect(() => {
    if (!uploadedFile) {
      setUploadedPreview(null);
      return undefined;
    }
    const url = URL.createObjectURL(uploadedFile);
    setUploadedPreview(url);
    return () => URL.revokeObjectURL(url);
  }, [uploadedFile]);

  usePolling({
    enabled: image?.status === "generating",
    intervalMs: 3000,
    callback: async () => {
      if (!image) {
        return;
      }
      const refreshed = await apiFetch<GeneratedImage>(`/images/${image.id}`);
      setImage(refreshed);
      if (refreshed.status === "cached" || refreshed.status === "saved") {
        notify(t("studio.imageReady"), "success");
      }
      if (refreshed.status === "failed") {
        notify(t("studio.imageFailed"), "error");
      }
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
      if (refreshed.status === "cached") {
        notify(t("studio.videoReady"), "success", {
          actions: [{ label: t("studio.openVideos"), onClick: () => { window.location.href = "/videos"; } }],
        });
      }
      if (refreshed.status === "failed") {
        notify(t("studio.videoFailed"), "error");
      }
    },
  });

  const loadLibrary = useCallback(async () => {
    if (!clientId) {
      return;
    }
    setLibraryLoading(true);
    try {
      const response = await apiFetch<ImagesResponse>(`/images?client_id=${clientId}`);
      setLibraryImages(
        (response.images ?? []).filter((entry) => entry.status === "cached" || entry.status === "saved"),
      );
    } catch {
      setLibraryImages([]);
    } finally {
      setLibraryLoading(false);
    }
  }, [clientId]);

  useEffect(() => {
    if (mode === "video" && sourceKind === "library" && clientId) {
      void loadLibrary();
    }
  }, [clientId, loadLibrary, mode, sourceKind]);

  const generateImage = async () => {
    if (!clientId) {
      return;
    }
    const prompt = imagePrompt.trim();
    if (!prompt) {
      notify(t("studio.promptRequired"), "error");
      return;
    }
    setIsGeneratingImage(true);
    setImageKept(false);
    try {
      const created = await apiFetch<GeneratedImage>("/images", {
        method: "POST",
        body: JSON.stringify({
          client_id: clientId,
          prompt,
          variation_index: -1,
          language: activeClient?.language,
          model: imageModel.provider || undefined,
          standalone: true,
        }),
      });
      setImage(created);
      notifyMeChanged();
      notify(t("studio.imageStarted"), "success");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("studio.imageFailed"), "error");
    } finally {
      setIsGeneratingImage(false);
    }
  };

  const keepImage = async () => {
    if (!image) {
      return;
    }
    try {
      await apiFetch<void>(`/images/${image.id}/keep`, { method: "POST", body: JSON.stringify({}) });
      setImageKept(true);
      notify(t("studio.imageKept"), "success", {
        actions: [{ label: t("studio.openPosts"), onClick: () => { window.location.href = "/gallery"; } }],
      });
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("studio.keepFailed"), "error");
    }
  };

  const discardImage = async () => {
    if (!image) {
      return;
    }
    try {
      await apiFetch<void>(`/images/${image.id}/discard`, { method: "POST" });
      setImage(null);
      setImageKept(false);
      notify(t("studio.imageDiscarded"), "info");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("studio.discardFailed"), "error");
    }
  };

  const selectImageForVideo = (entry: GeneratedImage) => {
    setMode("video");
    setSourceKind("library");
    setSelectedImage(entry);
    setUploadedFile(null);
  };

  const pickFile = (file: File) => {
    if (file.size > MAX_SOURCE_BYTES) {
      notify(t("studio.fileTooBig"), "error");
      return;
    }
    const accepted = file.type.startsWith("image/") || file.type.startsWith("video/");
    if (!accepted) {
      notify(t("studio.fileType"), "error");
      return;
    }
    setSourceKind("upload");
    setSelectedImage(null);
    setUploadedFile(file);
  };

  const generateVideo = async () => {
    if (!clientId) {
      return;
    }
    if (sourceKind === "upload" && !uploadedFile) {
      notify(t("studio.sourceRequired"), "error");
      return;
    }
    if (sourceKind === "library" && !selectedImage) {
      notify(t("studio.sourceRequired"), "error");
      return;
    }
    setIsGeneratingVideo(true);
    setVideoKept(false);
    try {
      let created: GeneratedVideo;
      if (sourceKind === "library" && selectedImage) {
        created = await apiFetch<GeneratedVideo>("/videos", {
          method: "POST",
          body: JSON.stringify({
            image_id: selectedImage.id,
            language: activeClient?.language,
            prompt: videoPrompt.trim() || undefined,
            negative_prompt: negativePrompt.trim() || undefined,
            model: videoOptions.provider || undefined,
            duration_seconds: videoOptions.duration,
            standalone: true,
          }),
        });
      } else if (uploadedFile) {
        const form = new FormData();
        form.append("client_id", String(clientId));
        form.append("language", activeClient?.language ?? "");
        form.append("standalone", "true");
        form.append("model", videoOptions.provider || "");
        form.append("duration_seconds", String(videoOptions.duration));
        form.append("prompt", videoPrompt.trim());
        form.append("negative_prompt", negativePrompt.trim());
        form.append("source_type", uploadedFile.type.startsWith("video/") ? "video" : "image");
        form.append("source", uploadedFile);
        created = await apiFetch<GeneratedVideo>("/videos", { method: "POST", body: form });
      } else {
        return;
      }
      setVideo(created);
      notifyMeChanged();
      notify(t("studio.videoStarted"), "success");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("studio.videoFailed"), "error");
    } finally {
      setIsGeneratingVideo(false);
    }
  };

  const keepVideo = async () => {
    if (!video) {
      return;
    }
    try {
      await apiFetch<void>(`/videos/${video.id}/keep`, { method: "POST", body: JSON.stringify({}) });
      setVideoKept(true);
      notify(t("studio.videoKept"), "success", {
        actions: [{ label: t("studio.openPosts"), onClick: () => { window.location.href = "/gallery"; } }],
      });
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("studio.keepFailed"), "error");
    }
  };

  const discardVideo = async () => {
    if (!video) {
      return;
    }
    try {
      await apiFetch<void>(`/videos/${video.id}/discard`, { method: "POST" });
      setVideo(null);
      setVideoKept(false);
      notify(t("studio.videoDiscarded"), "info");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("studio.discardFailed"), "error");
    }
  };

  if (!activeClient) {
    return <EmptyState />;
  }

  return (
    <div className="mx-auto w-full max-w-4xl">
      <div className="mb-4 sm:mb-6">
        <h2 className="text-xl font-semibold text-foreground sm:text-2xl">{t("studio.title")}</h2>
        <p className="mt-1 text-sm text-foreground/65">{t("studio.subtitle", { name: activeClient.name })}</p>
      </div>

      <div aria-label={t("studio.modes")} className="inline-flex flex-wrap gap-1 rounded-[var(--radius-control)] border border-border bg-sidebar p-1" role="tablist">
        {([
          { value: "image", label: `🖼 ${t("studio.imageTab")}`, icon: ImageIcon },
          { value: "video", label: `🎬 ${t("studio.videoTab")}`, icon: Video },
        ] as const).map((entry) => {
          const Icon = entry.icon;
          return (
            <button
              key={entry.value}
              aria-selected={mode === entry.value}
              className={cn(
                "inline-flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] px-3 py-1.5 text-sm transition-colors",
                mode === entry.value ? "bg-[var(--accent)] text-white" : "text-foreground/70 hover:bg-background hover:text-foreground",
              )}
              onClick={() => setMode(entry.value)}
              role="tab"
              type="button"
            >
              <Icon className="h-4 w-4" /> {entry.label}
            </button>
          );
        })}
      </div>

      {mode === "image" ? (
        <section aria-labelledby="studio-image-heading" className="mt-4 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-5" role="tabpanel">
          <h3 className="text-base font-semibold text-foreground" id="studio-image-heading">{t("studio.imageTitle")}</h3>
          <p className="mt-1 text-sm text-foreground/65">{t("studio.imageHint")}</p>

          <label className="mt-4 block text-xs uppercase tracking-wide text-foreground/60" htmlFor="studio-image-prompt">
            {t("studio.promptLabel")}
            <textarea
              className={`${fieldClass} mt-1.5 normal-case tracking-normal`}
              id="studio-image-prompt"
              onChange={(event) => setImagePrompt(event.target.value)}
              placeholder={t("studio.promptPlaceholder")}
              rows={4}
              value={imagePrompt}
            />
          </label>

          <div className="mt-4">
            <ImageModelPicker disabled={isGeneratingImage} options={imageModel} />
          </div>
          <div className="mt-3 flex flex-wrap items-center gap-3">
            <CostEstimate cost={imageModel.estimate} insufficient={imageModel.insufficient} />
          </div>

          <div className="mt-4 flex flex-wrap gap-2">
            <button
              className={primaryButton}
              disabled={isGeneratingImage || imageModel.insufficient || !imagePrompt.trim()}
              onClick={() => void generateImage()}
              type="button"
            >
              {isGeneratingImage ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <ImageIcon className="h-4 w-4" />}
              {t("studio.generateImage")}
            </button>
            <button className={outlineButton} onClick={() => setEditOpen(true)} type="button">
              <ImagePlus className="h-4 w-4" /> {t("studio.editPhotos")}
            </button>
          </div>

          {image ? (
            <div className="mt-5 rounded-[var(--radius)] border border-border bg-background p-3 sm:p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <p className="text-sm font-medium text-foreground">{t("studio.imageResult")}</p>
                  <p className="text-xs text-foreground/60">{formatDateTime(image.created_at)}</p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <CostBadge cost={image.cost_usd} />
                  <span className="rounded-full border border-border px-2 py-0.5 text-[10px] uppercase tracking-wide text-foreground/60">
                    {t(`status.${image.status}`)}
                  </span>
                </div>
              </div>

              {image.status === "generating" ? (
                <div className="mt-4 flex min-h-48 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border bg-sidebar text-sm text-foreground/70">
                  <LoaderCircle className="h-4 w-4 animate-spin" /> {t("studio.imageGenerating")}
                </div>
              ) : null}
              {image.status === "failed" ? (
                <p className="mt-4 rounded-[var(--radius-control)] border border-[var(--destructive)] px-3 py-4 text-sm text-[var(--destructive)]">
                  {t("studio.imageFailed")}
                </p>
              ) : null}
              {image.url && (image.status === "cached" || image.status === "saved") ? (
                <button
                  aria-label={t("media.enlarge")}
                  className="mt-4 block w-full cursor-zoom-in overflow-hidden rounded-[var(--radius-control)] border border-border focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--accent)]"
                  onClick={() => setModalItem({ kind: "images", media: image, alt: t("studio.imageResult") })}
                  type="button"
                >
                  <img alt={t("studio.imageResult")} className="max-h-96 w-full object-contain" src={buildAuthenticatedMediaUrl(image, "images") ?? ""} />
                </button>
              ) : null}

              <div className="mt-4 flex flex-wrap gap-2">
                <button
                  className={primaryButton}
                  disabled={imageKept || image.status === "generating" || image.status === "failed" || Boolean(image.post_draft_id)}
                  onClick={() => void keepImage()}
                  type="button"
                >
                  {imageKept || image.post_draft_id ? t("studio.kept") : t("studio.keep")}
                </button>
                {(image.status === "cached" || image.status === "saved") && !image.post_draft_id && !imageKept ? (
                  <button className={outlineButton} onClick={() => selectImageForVideo(image)} type="button">
                    <Video className="h-4 w-4" /> {t("studio.useForVideo")}
                  </button>
                ) : null}
                <button
                  className={`${outlineButton} !border-[var(--destructive)] text-[var(--destructive)]`}
                  onClick={() => void discardImage()}
                  type="button"
                >
                  <Trash2 className="h-4 w-4" /> {t("studio.discard")}
                </button>
              </div>
            </div>
          ) : null}
        </section>
      ) : (
        <section aria-labelledby="studio-video-heading" className="mt-4 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-5" role="tabpanel">
          <h3 className="text-base font-semibold text-foreground" id="studio-video-heading">{t("studio.videoTitle")}</h3>
          <p className="mt-1 text-sm text-foreground/65">{t("studio.videoHint")}</p>

          <fieldset className="mt-4">
            <legend className="mb-1.5 text-xs uppercase tracking-wide text-foreground/60">{t("studio.sourceLabel")}</legend>
            <div className="flex flex-wrap gap-2">
              {(["upload", "library"] as const).map((entry) => (
                <label
                  key={entry}
                  className={cn(
                    "flex min-h-11 cursor-pointer items-center gap-2 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors",
                    sourceKind === entry ? "border-[var(--accent)] bg-background" : "border-border hover:bg-background",
                  )}
                >
                  <input
                    checked={sourceKind === entry}
                    className="accent-[var(--accent)]"
                    name="video-source"
                    onChange={() => setSourceKind(entry)}
                    type="radio"
                  />
                  {entry === "upload" ? t("studio.sourceUpload") : t("studio.sourceLibrary")}
                </label>
              ))}
            </div>
          </fieldset>

          {sourceKind === "upload" ? (
            <div className="mt-3 rounded-[var(--radius-control)] border border-border bg-background p-3">
              <input
                ref={fileInputRef}
                accept="image/png,image/jpeg,image/webp,image/gif,video/mp4,video/webm"
                aria-label={t("studio.chooseFile")}
                className="sr-only"
                onChange={(event) => {
                  const file = event.target.files?.[0];
                  event.target.value = "";
                  if (file) {
                    pickFile(file);
                  }
                }}
                tabIndex={-1}
                type="file"
              />
              {uploadedFile && uploadedPreview ? (
                <div className="space-y-3">
                  {uploadedFile.type.startsWith("video/") ? (
                    <video className="max-h-64 w-full rounded-[var(--radius-control)] border border-border" controls src={uploadedPreview}>
                      <track default kind="captions" label={t("media.videoPreview")} srcLang="en" />
                    </video>
                  ) : (
                    <img alt={t("studio.uploadedSource")} className="max-h-64 w-full rounded-[var(--radius-control)] border border-border object-contain" src={uploadedPreview} />
                  )}
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <p className="min-w-0 truncate text-xs text-foreground/65">
                      {uploadedFile.type.startsWith("video/") ? t("studio.videoSourceNote") : t("studio.uploadedSource")}
                    </p>
                    <button className={outlineButton} onClick={() => setUploadedFile(null)} type="button">
                      <X className="h-4 w-4" /> {t("studio.removeFile")}
                    </button>
                  </div>
                </div>
              ) : (
                <button className={outlineButton} onClick={() => fileInputRef.current?.click()} type="button">
                  <Upload className="h-4 w-4" /> {t("studio.chooseFile")}
                </button>
              )}
              <p className="mt-2 text-xs text-foreground/55">{t("studio.fileHint")}</p>
            </div>
          ) : (
            <div className="mt-3 rounded-[var(--radius-control)] border border-border bg-background p-3">
              {libraryLoading ? (
                <p className="flex items-center gap-2 text-sm text-foreground/65">
                  <LoaderCircle className="h-4 w-4 animate-spin" /> {t("studio.loadingImages")}
                </p>
              ) : null}
              {!libraryLoading && libraryImages.length === 0 ? (
                <div className="text-sm text-foreground/65">
                  <p>{t("studio.noSourceImages")}</p>
                  <Link className={`${outlineButton} mt-3`} href="/images">
                    <ImageIcon className="h-4 w-4" /> {t("studio.openImages")}
                  </Link>
                </div>
              ) : null}
              <div className="grid max-h-80 grid-cols-2 gap-2 overflow-y-auto sm:grid-cols-3">
                {libraryImages.map((entry) => (
                  <button
                    key={entry.id}
                    aria-pressed={selectedImage?.id === entry.id}
                    className={cn(
                      "overflow-hidden rounded-[var(--radius-control)] border p-1 text-left transition-colors",
                      selectedImage?.id === entry.id ? "border-[var(--accent)]" : "border-border hover:border-[var(--accent)]",
                    )}
                    onClick={() => setSelectedImage(entry)}
                    type="button"
                  >
                    {entry.url ? (
                      <img
                        alt={t("library.imageAlt", { id: entry.id })}
                        className="h-24 w-full rounded-[calc(var(--radius-control)-2px)] object-cover"
                        loading="lazy"
                        src={buildAuthenticatedMediaUrl(entry, "images") ?? ""}
                      />
                    ) : (
                      <div className="flex h-24 items-center justify-center text-xs text-foreground/50">#{entry.id}</div>
                    )}
                    <span className="mt-1 block truncate px-1 text-[10px] text-foreground/55">#{entry.id}</span>
                  </button>
                ))}
              </div>
            </div>
          )}

          <label className="mt-4 block text-xs uppercase tracking-wide text-foreground/60" htmlFor="studio-video-prompt">
            {t("studio.videoPromptLabel")}
            <textarea
              className={`${fieldClass} mt-1.5 normal-case tracking-normal`}
              id="studio-video-prompt"
              onChange={(event) => setVideoPrompt(event.target.value)}
              placeholder={t("studio.videoPromptPlaceholder")}
              rows={3}
              value={videoPrompt}
            />
          </label>
          <label className="mt-3 block text-xs uppercase tracking-wide text-foreground/60" htmlFor="studio-video-negative">
            {t("studio.negativePromptLabel")}
            <textarea
              className={`${fieldClass} mt-1.5 normal-case tracking-normal`}
              id="studio-video-negative"
              onChange={(event) => setNegativePrompt(event.target.value)}
              placeholder={t("studio.negativePromptPlaceholder")}
              rows={2}
              value={negativePrompt}
            />
          </label>

          <div className="mt-4">
            <VideoOptionsPicker disabled={isGeneratingVideo} options={videoOptions} />
          </div>
          <div className="mt-3">
            <CostEstimate cost={videoOptions.estimate} insufficient={videoOptions.insufficient} />
          </div>

          <button
            className={`${primaryButton} mt-4`}
            disabled={
              isGeneratingVideo ||
              videoOptions.insufficient ||
              (sourceKind === "upload" ? !uploadedFile : !selectedImage)
            }
            onClick={() => void generateVideo()}
            type="button"
          >
            {isGeneratingVideo ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Video className="h-4 w-4" />}
            {t("studio.generateVideo")}
          </button>

          {video ? (
            <div className="mt-5 rounded-[var(--radius)] border border-border bg-background p-3 sm:p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <p className="text-sm font-medium text-foreground">{t("studio.videoResult")}</p>
                  <p className="text-xs text-foreground/60">{formatDateTime(video.created_at)}</p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <CostBadge cost={video.cost_usd} />
                  <span className="rounded-full border border-border px-2 py-0.5 text-[10px] uppercase tracking-wide text-foreground/60">
                    {t(`status.${video.status}`)}
                  </span>
                </div>
              </div>

              {video.status === "generating" ? (
                <div className="mt-4 flex min-h-48 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border bg-sidebar text-sm text-foreground/70">
                  <LoaderCircle className="h-4 w-4 animate-spin" /> {t("studio.videoGenerating")}
                </div>
              ) : null}
              {video.status === "failed" ? (
                <p className="mt-4 rounded-[var(--radius-control)] border border-[var(--destructive)] px-3 py-4 text-sm text-[var(--destructive)]">
                  {t("studio.videoFailed")}
                </p>
              ) : null}
              {video.url && (video.status === "cached" || video.status === "saved") ? (
                <video className="mt-4 w-full rounded-[var(--radius-control)] border border-border" controls src={buildAuthenticatedMediaUrl(video, "videos") ?? ""}>
                  <track default kind="captions" label={t("media.generatedVideo")} srcLang="en" />
                </video>
              ) : null}

              <div className="mt-4 flex flex-wrap gap-2">
                <button
                  className={primaryButton}
                  disabled={videoKept || video.status === "generating" || video.status === "failed" || Boolean(video.post_draft_id)}
                  onClick={() => void keepVideo()}
                  type="button"
                >
                  {videoKept || video.post_draft_id ? t("studio.kept") : t("studio.keep")}
                </button>
                <button
                  className={`${outlineButton} !border-[var(--destructive)] text-[var(--destructive)]`}
                  onClick={() => void discardVideo()}
                  type="button"
                >
                  <Trash2 className="h-4 w-4" /> {t("studio.discard")}
                </button>
              </div>
            </div>
          ) : null}

          {source ? <p className="mt-3 text-xs text-foreground/55">{t("studio.sourceSelected", { source: source.label })}</p> : null}
        </section>
      )}

      {modalItem ? <MediaModal item={modalItem} onClose={() => setModalItem(null)} /> : null}
      {editOpen ? (
        <ImageEditModal
          client={activeClient}
          onClose={() => setEditOpen(false)}
          onUse={(edited) => {
            setImage(edited);
            setImageKept(false);
            setMode("image");
          }}
          useLabel={t("studio.useImage")}
        />
      ) : null}
      <p className="mt-6 text-xs text-foreground/55">
        <Link className="text-[var(--accent)] underline-offset-2 hover:underline" href="/gallery">
          {t("studio.openPosts")}
        </Link>
        {" · "}
        <Link className="text-[var(--accent)] underline-offset-2 hover:underline" href="/images">
          {t("studio.openImages")}
        </Link>
        {" · "}
        <Link className="text-[var(--accent)] underline-offset-2 hover:underline" href="/videos">
          {t("studio.openVideos")}
        </Link>
      </p>
    </div>
  );
}

function buildSource(
  kind: "upload" | "library",
  file: File | null,
  previewUrl: string | null,
  image: GeneratedImage | null,
): { label: string } | null {
  if (kind === "upload") {
    if (!file || !previewUrl) {
      return null;
    }
    return { label: file.name };
  }
  if (!image) {
    return null;
  }
  return { label: `#${image.id}` };
}
