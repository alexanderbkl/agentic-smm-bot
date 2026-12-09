"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { CalendarClock, Expand, ImagePlus, LoaderCircle, Pencil, Rocket, Trash2, Video } from "lucide-react";
import { ConfirmModal } from "@/components/confirm-modal";
import { EmptyState } from "@/components/empty-state";
import { CostBadge } from "@/components/cost-badge";
import { ImageEditModal } from "@/components/image-edit-modal";
import { MediaModal, type MediaModalItem } from "@/components/media-modal";
import { PostEditModal } from "@/components/post-edit-modal";
import { CostEstimate, VideoOptionsPicker, useVideoOptions } from "@/components/model-picker";
import { UploadMediaButton } from "@/components/upload-media-button";
import { useClient } from "@/contexts/client-context";
import { useI18n } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { usePolling } from "@/hooks/use-polling";
import { notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import { buildAuthenticatedMediaUrl, getPlatformCaptions } from "@/lib/media";
import { browserTimeZone, formatInTimeZone, localInputToIso, nowAsLocalInput } from "@/lib/timezone";
import { formatDateTime } from "@/lib/utils";
import type { GeneratedImage, GeneratedVideo, PostDraft, PostsResponse } from "@/types/api";

type MediaTarget =
  | { kind: "post"; post: PostDraft }
  | { kind: "image"; post: PostDraft; image: GeneratedImage }
  | { kind: "video"; post: PostDraft; video: GeneratedVideo };

const actionButton =
  "inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background disabled:opacity-60";

export function GalleryGrid() {
  const { activeClient } = useClient();
  const { notify } = useToast();
  const { t, timeZone, language } = useI18n();
  const zone = timeZone || browserTimeZone();
  const [posts, setPosts] = useState<PostDraft[]>([]);
  const [isLoading, setIsLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [schedulePostId, setSchedulePostId] = useState<number | null>(null);
  const [scheduleValue, setScheduleValue] = useState("");
  const [publishingKey, setPublishingKey] = useState<string | null>(null);
  const [modalItem, setModalItem] = useState<MediaModalItem | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<MediaTarget | null>(null);
  const [isDeleting, setIsDeleting] = useState(false);
  const [videoImageId, setVideoImageId] = useState<number | null>(null);
  const [isGeneratingVideo, setIsGeneratingVideo] = useState(false);
  const [editPostId, setEditPostId] = useState<number | null>(null);
  const [textEditPost, setTextEditPost] = useState<PostDraft | null>(null);
  // Videos generated from this page are attached to their parent post once they finish.
  const pendingVideos = useRef(new Map<number, number>());
  const [pendingCount, setPendingCount] = useState(0);
  const videoOptions = useVideoOptions();
  const clientId = activeClient?.id;

  const loadPosts = useCallback(async () => {
    if (!clientId) {
      return;
    }
    const response = await apiFetch<PostsResponse>(`/posts?client_id=${clientId}`);
    setPosts(response.posts ?? []);
  }, [clientId]);

  useEffect(() => {
    if (!clientId) {
      return;
    }
    const load = async () => {
      setIsLoading(true);
      setError(null);
      try {
        await loadPosts();
      } catch (caughtError) {
        setError(caughtError instanceof ApiError ? caughtError.message : "");
      } finally {
        setIsLoading(false);
      }
    };
    void load();
  }, [clientId, loadPosts]);

  usePolling({
    enabled: pendingCount > 0,
    intervalMs: 5000,
    callback: async () => {
      for (const [videoId, postId] of [...pendingVideos.current]) {
        try {
          const video = await apiFetch<GeneratedVideo>(`/videos/${videoId}`);
          if (video.status === "generating") {
            continue;
          }
          pendingVideos.current.delete(videoId);
          if (video.status === "cached") {
            await apiFetch<void>(`/videos/${videoId}/keep`, {
              method: "POST",
              body: JSON.stringify({ post_draft_id: postId }),
            });
            notify(t("gallery.videoAdded"), "success");
          } else {
            notify(t("gallery.videoFailed"), "error");
          }
        } catch {
          pendingVideos.current.delete(videoId);
        }
      }
      setPendingCount(pendingVideos.current.size);
      await loadPosts().catch(() => undefined);
    },
  });

  const publishPost = async (postId: number, platform: "instagram" | "tiktok" | "linkedin") => {
    setPublishingKey(`${postId}-${platform}`);
    try {
      const response = await apiFetch<{ media_id?: string; private?: boolean }>(`/posts/${postId}/publish`, {
        method: "POST",
        body: JSON.stringify({ platform }),
      });
      const platformLabel = { instagram: "Instagram", tiktok: "TikTok", linkedin: "LinkedIn" }[platform];
      // A private publish is a success with a caveat: TikTok keeps unaudited
      // apps on SELF_ONLY, so saying just "published" would be misleading.
      if (response?.private) {
        notify(t("post.publishedPrivate", { platform: platformLabel }), "success");
      } else {
        notify(t("post.published", { platform: platformLabel, id: response?.media_id ?? "" }), "success");
      }
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("post.publishFailed"), "error");
    } finally {
      setPublishingKey(null);
    }
  };

  const schedulePost = async (postId: number) => {
    const scheduledAt = scheduleValue ? localInputToIso(scheduleValue, zone) : null;
    if (!scheduledAt) {
      notify(t("post.chooseTime"), "error");
      return;
    }
    try {
      await apiFetch<void>(`/posts/${postId}/schedule`, {
        method: "POST",
        body: JSON.stringify({ scheduled_at: scheduledAt }),
      });
      notify(t("post.scheduledFor", { date: formatInTimeZone(scheduledAt, zone, language) }), "success");
      setPosts((current) => current.map((post) => (post.id === postId ? { ...post, scheduled_at: scheduledAt } : post)));
      setSchedulePostId(null);
      setScheduleValue("");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("post.scheduleFailed"), "error");
    }
  };

  const generateVideo = async (post: PostDraft, image: GeneratedImage) => {
    setIsGeneratingVideo(true);
    try {
      const created = await apiFetch<GeneratedVideo>("/videos", {
        method: "POST",
        body: JSON.stringify({
          image_id: image.id,
          language: activeClient?.language,
          model: videoOptions.provider || undefined,
          duration_seconds: videoOptions.duration,
        }),
      });
      pendingVideos.current.set(created.id, post.id);
      setPendingCount(pendingVideos.current.size);
      setVideoImageId(null);
      notifyMeChanged();
      notify(t("gallery.videoStarted"), "success");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("variation.videoFailed"), "error");
    } finally {
      setIsGeneratingVideo(false);
    }
  };

  const confirmDelete = async () => {
    if (!deleteTarget) {
      return;
    }
    setIsDeleting(true);
    try {
      if (deleteTarget.kind === "post") {
        await apiFetch<void>(`/posts/${deleteTarget.post.id}`, { method: "DELETE" });
        setPosts((current) => current.filter((post) => post.id !== deleteTarget.post.id));
        notify(t("gallery.postDeleted"), "success");
      } else if (deleteTarget.kind === "image") {
        await apiFetch<void>(`/images/${deleteTarget.image.id}/discard`, { method: "POST" });
        setPosts((current) =>
          current.map((post) =>
            post.id === deleteTarget.post.id
              ? { ...post, images: (post.images ?? []).filter((image) => image.id !== deleteTarget.image.id) }
              : post,
          ),
        );
        notify(t("gallery.imageDeleted"), "success");
      } else {
        await apiFetch<void>(`/videos/${deleteTarget.video.id}/discard`, { method: "POST" });
        setPosts((current) =>
          current.map((post) =>
            post.id === deleteTarget.post.id
              ? { ...post, videos: (post.videos ?? []).filter((video) => video.id !== deleteTarget.video.id) }
              : post,
          ),
        );
        notify(t("gallery.videoDeleted"), "success");
      }
      setDeleteTarget(null);
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("gallery.deleteFailed"), "error");
    } finally {
      setIsDeleting(false);
    }
  };

  if (!activeClient) {
    return <EmptyState />;
  }

  const deleteCopy =
    deleteTarget?.kind === "post"
      ? { title: t("gallery.deletePostTitle"), description: t("gallery.deletePostDescription") }
      : deleteTarget?.kind === "image"
        ? { title: t("gallery.deleteImageTitle"), description: t("gallery.deleteImageDescription") }
        : { title: t("gallery.deleteVideoTitle"), description: t("gallery.deleteVideoDescription") };

  return (
    <div className="mx-auto w-full max-w-6xl">
      <div className="mb-4 sm:mb-6">
        <h2 className="text-xl font-semibold text-foreground sm:text-2xl">{t("gallery.title")}</h2>
        <p className="mt-1 text-sm text-foreground/65">{t("gallery.subtitle", { name: activeClient.name })}</p>
      </div>

      {error !== null ? <div className="mb-4 rounded-[var(--radius)] border border-[var(--destructive)] px-4 py-3 text-sm text-[var(--destructive)]">{error || t("gallery.loadFailed")}</div> : null}

      {isLoading ? (
        <div className="flex min-h-64 items-center justify-center rounded-[var(--radius)] border border-border bg-sidebar text-foreground/70">
          <LoaderCircle className="mr-2 h-5 w-5 animate-spin" /> {t("gallery.loading")}
        </div>
      ) : null}

      {!isLoading ? (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {posts.map((post) => (
            <div key={post.id} className="min-w-0 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <p className="text-sm font-semibold text-foreground">{t("gallery.draft", { id: post.id })}</p>
                  <p className="mt-1 text-xs uppercase tracking-[0.12em] text-foreground/60">
                    {post.status === "draft" || post.status === "scheduled" || post.status === "published" ? t(`postStatus.${post.status}`) : post.status}
                  </p>
                  {post.scheduled_at ? (
                    <p className="mt-1 text-xs text-[var(--accent)]">{t("post.scheduledFor", { date: formatInTimeZone(post.scheduled_at, zone, language) })}</p>
                  ) : null}
                </div>
                <span className="text-right text-xs text-foreground/60">{formatDateTime(post.created_at)}</span>
              </div>

              <p className="mt-4 whitespace-pre-wrap break-words text-sm leading-6 text-foreground">{post.caption}</p>
              <PlatformCaptionSnippets post={post} />
              {post.hashtags?.length ? (
                <div className="mt-3 flex flex-wrap gap-2">
                  {post.hashtags.map((tag) => (
                    <span key={`${post.id}-${tag}`} className="rounded-full border border-border px-2 py-1 text-xs text-foreground/65">
                      {tag.startsWith("#") ? tag : `#${tag}`}
                    </span>
                  ))}
                </div>
              ) : null}

              {post.images?.length || post.videos?.length ? (
                <div className="mt-4 space-y-3">
                  {post.images?.map((image) => (
                    <div key={`image-${image.id}`} className="rounded-[var(--radius-control)] border border-border bg-background p-2">
                      {image.url ? (
                        <button
                          aria-label={t("media.enlarge")}
                          className="block w-full cursor-zoom-in rounded-[var(--radius-control)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--accent)]"
                          onClick={() => setModalItem({ kind: "images", media: image, alt: t("gallery.imageAlt", { image: image.id, post: post.id }) })}
                          type="button"
                        >
                          <img
                            alt={t("gallery.imageAlt", { image: image.id, post: post.id })}
                            className="max-h-80 w-full rounded-[var(--radius-control)] object-cover"
                            loading="lazy"
                            src={buildAuthenticatedMediaUrl(image, "images") ?? ""}
                          />
                        </button>
                      ) : null}
                      <div className="mt-2 flex items-center gap-2">
                        <CostBadge cost={image.cost_usd} free={image.provider === "user_upload"} />
                      </div>
                      <div className="mt-2 flex flex-wrap gap-2 [&>button]:min-w-[6.5rem] [&>button]:flex-1 [&>button]:whitespace-nowrap">
                        <button
                          className={actionButton}
                          onClick={() => setModalItem({ kind: "images", media: image })}
                          type="button"
                        >
                          <Expand className="h-4 w-4" /> {t("gallery.view")}
                        </button>
                        <button
                          className={actionButton}
                          onClick={() => setVideoImageId((current) => (current === image.id ? null : image.id))}
                          type="button"
                        >
                          <Video className="h-4 w-4" /> {t("gallery.video")}
                        </button>
                        <button
                          className={`${actionButton} !border-[var(--destructive)] text-[var(--destructive)]`}
                          onClick={() => setDeleteTarget({ kind: "image", post, image })}
                          type="button"
                        >
                          <Trash2 className="h-4 w-4" /> {t("common.delete")}
                        </button>
                      </div>
                      {videoImageId === image.id ? (
                        <div className="mt-3 space-y-3 rounded-[var(--radius-control)] border border-border bg-sidebar p-3">
                          <VideoOptionsPicker disabled={isGeneratingVideo} options={videoOptions} />
                          <CostEstimate cost={videoOptions.estimate} insufficient={videoOptions.insufficient} />
                          <button
                            className="inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                            disabled={isGeneratingVideo || videoOptions.insufficient}
                            onClick={() => void generateVideo(post, image)}
                            type="button"
                          >
                            {isGeneratingVideo ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Video className="h-4 w-4" />}
                            {t("gallery.generateVideo")}
                          </button>
                        </div>
                      ) : null}
                    </div>
                  ))}
                  {post.videos?.map((video) => (
                    <div key={`video-${video.id}`} className="rounded-[var(--radius-control)] border border-border bg-background p-2">
                      {video.url ? (
                        <video
                          className="max-h-80 w-full rounded-[var(--radius-control)]"
                          controls
                          preload="metadata"
                          src={buildAuthenticatedMediaUrl(video, "videos") ?? ""}
                        >
                          <track default kind="captions" label={t("media.generatedVideo")} srcLang="en" />
                        </video>
                      ) : null}
                      <div className="mt-2">
                        <CostBadge cost={video.cost_usd} free={video.provider === "user_upload"} />
                      </div>
                      <button
                        className={`${actionButton} mt-2 w-full !border-[var(--destructive)] text-[var(--destructive)]`}
                        onClick={() => setDeleteTarget({ kind: "video", post, video })}
                        type="button"
                      >
                        <Trash2 className="h-4 w-4" /> {t("gallery.deleteVideo")}
                      </button>
                    </div>
                  ))}
                </div>
              ) : null}

              <div className="mt-4 grid gap-2">
                <UploadMediaButton
                  className={actionButton}
                  getPostId={async () => post.id}
                  onUploaded={() => void loadPosts()}
                />
                <button className={actionButton} onClick={() => setEditPostId(post.id)} type="button">
                  <ImagePlus className="h-4 w-4" /> {t("edit.open")}
                </button>
                <button className={actionButton} onClick={() => setTextEditPost(post)} type="button">
                  <Pencil className="h-4 w-4" /> {t("postEdit.open")}
                </button>
                <button
                  className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                  disabled={publishingKey === `${post.id}-instagram`}
                  onClick={() => void publishPost(post.id, "instagram")}
                  type="button"
                >
                  <Rocket className="h-4 w-4" /> {t("post.publishTo", { platform: "Instagram" })}
                </button>
                <button
                  className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                  disabled={publishingKey === `${post.id}-tiktok`}
                  onClick={() => void publishPost(post.id, "tiktok")}
                  type="button"
                >
                  <Rocket className="h-4 w-4" /> {t("post.publishTo", { platform: "TikTok" })}
                </button>
                <button
                  className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                  disabled={publishingKey === `${post.id}-linkedin`}
                  onClick={() => void publishPost(post.id, "linkedin")}
                  type="button"
                >
                  <Rocket className="h-4 w-4" /> {t("post.publishTo", { platform: "LinkedIn" })}
                </button>
                <button
                  className={actionButton}
                  onClick={() => setSchedulePostId((current) => (current === post.id ? null : post.id))}
                  type="button"
                >
                  <CalendarClock className="h-4 w-4" /> {t("post.schedule")}
                </button>
                <button
                  className={`${actionButton} !border-[var(--destructive)] text-[var(--destructive)]`}
                  onClick={() => setDeleteTarget({ kind: "post", post })}
                  type="button"
                >
                  <Trash2 className="h-4 w-4" /> {t("common.delete")}
                </button>
              </div>

              {schedulePostId === post.id ? (
                <div className="mt-3 rounded-[var(--radius-control)] border border-border bg-background p-3">
                  <label className="mb-2 block text-xs text-foreground/60" htmlFor={`gallery-schedule-${post.id}`}>
                    {t("post.scheduleLabel", { zone })}
                  </label>
                  <input
                    id={`gallery-schedule-${post.id}`}
                    min={nowAsLocalInput(zone)}
                    className="min-h-11 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] sm:text-sm"
                    onChange={(event) => setScheduleValue(event.target.value)}
                    type="datetime-local"
                    value={scheduleValue}
                  />
                  <button
                    className="mt-3 min-h-11 w-full rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
                    onClick={() => void schedulePost(post.id)}
                    type="button"
                  >
                    {t("post.saveSchedule")}
                  </button>
                </div>
              ) : null}
            </div>
          ))}
        </div>
      ) : null}

      {!isLoading && posts.length === 0 ? (
        <div className="rounded-[var(--radius)] border border-dashed border-border bg-sidebar px-6 py-10 text-center text-sm text-foreground/65">
          {t("gallery.empty")}
        </div>
      ) : null}
      {textEditPost && activeClient ? (
        <PostEditModal
          client={activeClient}
          post={textEditPost}
          onClose={() => setTextEditPost(null)}
          onUpdated={(updated) =>
            setPosts((current) =>
              current.map((entry) =>
                entry.id === updated.id ? { ...entry, ...updated, images: entry.images, videos: entry.videos } : entry,
              ),
            )
          }
          onReload={loadPosts}
        />
      ) : null}
      {modalItem ? <MediaModal item={modalItem} onClose={() => setModalItem(null)} /> : null}
      {editPostId !== null && activeClient ? (
        <ImageEditModal
          client={activeClient}
          onClose={() => setEditPostId(null)}
          onUse={async (edited) => {
            try {
              await apiFetch<void>(`/images/${edited.id}/keep`, {
                method: "POST",
                body: JSON.stringify({ post_draft_id: editPostId }),
              });
              await loadPosts();
            } catch (caughtError) {
              notify(caughtError instanceof ApiError ? caughtError.message : t("edit.failed"), "error");
            }
          }}
        />
      ) : null}
      <ConfirmModal
        cancelLabel={t("common.cancel")}
        confirmLabel={t("common.delete")}
        description={deleteCopy.description}
        isBusy={isDeleting}
        onCancel={() => setDeleteTarget(null)}
        onConfirm={() => void confirmDelete()}
        open={deleteTarget !== null}
        title={deleteCopy.title}
      />
    </div>
  );
}

function PlatformCaptionSnippets({ post }: { post: PostDraft }) {
  const captions = getPlatformCaptions(post);
  const entries = [
    { key: "instagram", label: "Instagram", text: captions.instagram },
    { key: "tiktok", label: "TikTok", text: captions.tiktok },
    { key: "linkedin", label: "LinkedIn", text: captions.linkedin },
  ].filter((entry): entry is { key: string; label: string; text: string } => Boolean(entry.text));
  if (entries.length === 0) {
    return null;
  }
  return (
    <div className="mt-3 space-y-2">
      {entries.map((entry) => (
        <details key={entry.key} className="group rounded-[var(--radius-control)] border border-border bg-background px-3 py-2">
          <summary className="cursor-pointer list-none text-xs font-medium uppercase tracking-wide text-foreground/60">
            {entry.label}
            <span className="mt-1 block font-normal normal-case tracking-normal text-foreground/80 line-clamp-2 group-open:hidden">{entry.text}</span>
          </summary>
          <p className="mt-1 whitespace-pre-wrap break-words text-sm leading-6 text-foreground/90">{entry.text}</p>
        </details>
      ))}
    </div>
  );
}
