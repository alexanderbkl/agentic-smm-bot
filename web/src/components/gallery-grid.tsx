"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { CalendarClock, Expand, LoaderCircle, Rocket, Trash2, Video } from "lucide-react";
import { ConfirmModal } from "@/components/confirm-modal";
import { EmptyState } from "@/components/empty-state";
import { MediaModal, type MediaModalItem } from "@/components/media-modal";
import { CostEstimate, VideoOptionsPicker, useVideoOptions } from "@/components/model-picker";
import { useClient } from "@/contexts/client-context";
import { useToast } from "@/contexts/toast-context";
import { usePolling } from "@/hooks/use-polling";
import { notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import { buildAuthenticatedMediaUrl } from "@/lib/media";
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
        setError(caughtError instanceof ApiError ? caughtError.message : "Failed to load posts.");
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
            notify("Video added to the post.", "success");
          } else {
            notify("Video generation failed.", "error");
          }
        } catch {
          pendingVideos.current.delete(videoId);
        }
      }
      setPendingCount(pendingVideos.current.size);
      await loadPosts().catch(() => undefined);
    },
  });

  const publishPost = async (postId: number, platform: "instagram" | "tiktok") => {
    setPublishingKey(`${postId}-${platform}`);
    try {
      const response = await apiFetch<{ media_id: string }>(`/posts/${postId}/publish`, {
        method: "POST",
        body: JSON.stringify({ platform }),
      });
      notify(`Published to ${platform} (${response.media_id}).`, "success");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : "Failed to publish post.", "error");
    } finally {
      setPublishingKey(null);
    }
  };

  const schedulePost = async (postId: number) => {
    if (!scheduleValue) {
      notify("Choose a schedule time first.", "error");
      return;
    }
    try {
      await apiFetch<void>(`/posts/${postId}/schedule`, {
        method: "POST",
        body: JSON.stringify({ scheduled_at: new Date(scheduleValue).toISOString() }),
      });
      notify("Post scheduled.", "success");
      setSchedulePostId(null);
      setScheduleValue("");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : "Failed to schedule post.", "error");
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
      notify("Video generation started. It will appear on this post when ready.", "success");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : "Failed to generate video.", "error");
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
        notify("Post deleted.", "success");
      } else if (deleteTarget.kind === "image") {
        await apiFetch<void>(`/images/${deleteTarget.image.id}/discard`, { method: "POST" });
        setPosts((current) =>
          current.map((post) =>
            post.id === deleteTarget.post.id
              ? { ...post, images: (post.images ?? []).filter((image) => image.id !== deleteTarget.image.id) }
              : post,
          ),
        );
        notify("Image deleted.", "success");
      } else {
        await apiFetch<void>(`/videos/${deleteTarget.video.id}/discard`, { method: "POST" });
        setPosts((current) =>
          current.map((post) =>
            post.id === deleteTarget.post.id
              ? { ...post, videos: (post.videos ?? []).filter((video) => video.id !== deleteTarget.video.id) }
              : post,
          ),
        );
        notify("Video deleted.", "success");
      }
      setDeleteTarget(null);
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : "Failed to delete.", "error");
    } finally {
      setIsDeleting(false);
    }
  };

  if (!activeClient) {
    return <EmptyState />;
  }

  const deleteCopy =
    deleteTarget?.kind === "post"
      ? { title: "Delete this post?", description: "The post and its attached images and videos will be removed." }
      : deleteTarget?.kind === "image"
        ? { title: "Delete this image?", description: "This image will be removed from the post." }
        : { title: "Delete this video?", description: "This video will be removed from the post." };

  return (
    <div className="mx-auto w-full max-w-6xl">
      <div className="mb-4 sm:mb-6">
        <h2 className="text-xl font-semibold text-foreground sm:text-2xl">Posts</h2>
        <p className="mt-1 text-sm text-foreground/65">Saved drafts and their media for {activeClient.name}</p>
      </div>

      {error ? <div className="mb-4 rounded-[var(--radius)] border border-[var(--destructive)] px-4 py-3 text-sm text-[var(--destructive)]">{error}</div> : null}

      {isLoading ? (
        <div className="flex min-h-64 items-center justify-center rounded-[var(--radius)] border border-border bg-sidebar text-foreground/70">
          <LoaderCircle className="mr-2 h-5 w-5 animate-spin" /> Loading posts…
        </div>
      ) : null}

      {!isLoading ? (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {posts.map((post) => (
            <div key={post.id} className="min-w-0 rounded-[var(--radius)] border border-border bg-sidebar p-3 sm:p-4">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <p className="text-sm font-semibold text-foreground">Draft #{post.id}</p>
                  <p className="mt-1 text-xs uppercase tracking-[0.12em] text-foreground/50">{post.status}</p>
                </div>
                <span className="text-right text-xs text-foreground/50">{formatDateTime(post.created_at)}</span>
              </div>

              <p className="mt-4 whitespace-pre-wrap break-words text-sm leading-6 text-foreground">{post.caption}</p>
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
                         
                        <img
                          alt={`Image ${image.id} for draft ${post.id}`}
                          className="max-h-80 w-full rounded-[var(--radius-control)] object-cover"
                          loading="lazy"
                          src={buildAuthenticatedMediaUrl(image, "images") ?? ""}
                        />
                      ) : null}
                      <div className="mt-2 grid grid-cols-1 gap-2 min-[400px]:grid-cols-3">
                        <button
                          className={actionButton}
                          onClick={() => setModalItem({ kind: "images", media: image })}
                          type="button"
                        >
                          <Expand className="h-4 w-4" /> View
                        </button>
                        <button
                          className={actionButton}
                          onClick={() => setVideoImageId((current) => (current === image.id ? null : image.id))}
                          type="button"
                        >
                          <Video className="h-4 w-4" /> Video
                        </button>
                        <button
                          className={`${actionButton} !border-[var(--destructive)] text-[var(--destructive)]`}
                          onClick={() => setDeleteTarget({ kind: "image", post, image })}
                          type="button"
                        >
                          <Trash2 className="h-4 w-4" /> Delete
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
                            Generate video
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
                          <track default kind="captions" label="Generated video" srcLang="en" />
                        </video>
                      ) : null}
                      <button
                        className={`${actionButton} mt-2 w-full !border-[var(--destructive)] text-[var(--destructive)]`}
                        onClick={() => setDeleteTarget({ kind: "video", post, video })}
                        type="button"
                      >
                        <Trash2 className="h-4 w-4" /> Delete video
                      </button>
                    </div>
                  ))}
                </div>
              ) : null}

              <div className="mt-4 grid gap-2">
                <button
                  className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                  disabled={publishingKey === `${post.id}-instagram`}
                  onClick={() => void publishPost(post.id, "instagram")}
                  type="button"
                >
                  <Rocket className="h-4 w-4" /> Publish to Instagram
                </button>
                <button
                  className="inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                  disabled={publishingKey === `${post.id}-tiktok`}
                  onClick={() => void publishPost(post.id, "tiktok")}
                  type="button"
                >
                  <Rocket className="h-4 w-4" /> Publish to TikTok
                </button>
                <button
                  className={actionButton}
                  onClick={() => setSchedulePostId((current) => (current === post.id ? null : post.id))}
                  type="button"
                >
                  <CalendarClock className="h-4 w-4" /> Schedule Post
                </button>
                <button
                  className={`${actionButton} !border-[var(--destructive)] text-[var(--destructive)]`}
                  onClick={() => setDeleteTarget({ kind: "post", post })}
                  type="button"
                >
                  <Trash2 className="h-4 w-4" /> Delete
                </button>
              </div>

              {schedulePostId === post.id ? (
                <div className="mt-3 rounded-[var(--radius-control)] border border-border bg-background p-3">
                  <input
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
                    Save schedule
                  </button>
                </div>
              ) : null}
            </div>
          ))}
        </div>
      ) : null}

      {!isLoading && posts.length === 0 ? (
        <div className="rounded-[var(--radius)] border border-dashed border-border bg-sidebar px-6 py-10 text-center text-sm text-foreground/65">
          No saved drafts yet.
        </div>
      ) : null}
      {modalItem ? <MediaModal item={modalItem} onClose={() => setModalItem(null)} /> : null}
      <ConfirmModal
        confirmLabel="Delete"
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
