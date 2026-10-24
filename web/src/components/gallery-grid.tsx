"use client";

import { useEffect, useMemo, useState } from "react";
import { CalendarClock, Eye, Image as ImageIcon, LoaderCircle, Rocket, Trash2, Video } from "lucide-react";
import { EmptyState } from "@/components/empty-state";
import { MediaModal, type MediaModalItem } from "@/components/media-modal";
import { useClient } from "@/contexts/client-context";
import { useToast } from "@/contexts/toast-context";
import { apiFetch, ApiError } from "@/lib/api";
import { formatDateTime } from "@/lib/utils";
import type { GeneratedImage, GeneratedVideo, ImagesResponse, PostDraft, PostsResponse, VideosResponse } from "@/types/api";

export function GalleryGrid() {
  const { activeClient } = useClient();
  const { notify } = useToast();
  const [posts, setPosts] = useState<PostDraft[]>([]);
  const [images, setImages] = useState<GeneratedImage[]>([]);
  const [videos, setVideos] = useState<GeneratedVideo[]>([]);
  const [isLoading, setIsLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [schedulePostId, setSchedulePostId] = useState<number | null>(null);
  const [scheduleValue, setScheduleValue] = useState("");
  const [publishingKey, setPublishingKey] = useState<string | null>(null);
  const [modalItem, setModalItem] = useState<MediaModalItem | null>(null);
  const [deletingPostId, setDeletingPostId] = useState<number | null>(null);

  useEffect(() => {
    if (!activeClient) {
      return;
    }

    const load = async () => {
      setIsLoading(true);
      setError(null);
      try {
        const [postResponse, imageResponse, videoResponse] = await Promise.all([
          apiFetch<PostsResponse>(`/posts?client_id=${activeClient.id}`),
          apiFetch<ImagesResponse>(`/images?client_id=${activeClient.id}`),
          apiFetch<VideosResponse>(`/videos?client_id=${activeClient.id}`),
        ]);
        setPosts(postResponse.posts ?? []);
        setImages(imageResponse.images ?? []);
        setVideos(videoResponse.videos ?? []);
      } catch (caughtError) {
        setError(caughtError instanceof ApiError ? caughtError.message : "Failed to load gallery.");
      } finally {
        setIsLoading(false);
      }
    };

    void load();
  }, [activeClient]);

  const imagesByPost = useMemo(() => {
    const map = new Map<number, GeneratedImage[]>();
    for (const image of images) {
      if (!image.post_draft_id) {
        continue;
      }

      const existing = map.get(image.post_draft_id) ?? [];
      existing.push(image);
      map.set(image.post_draft_id, existing);
    }
    return map;
  }, [images]);

  const videosByPost = useMemo(() => {
    const map = new Map<number, GeneratedVideo[]>();
    for (const video of videos) {
      if (!video.post_draft_id) {
        continue;
      }

      const existing = map.get(video.post_draft_id) ?? [];
      existing.push(video);
      map.set(video.post_draft_id, existing);
    }
    return map;
  }, [videos]);

  const unattachedImages = images.filter((image) => !image.post_draft_id && image.status === "saved");
  const unattachedVideos = videos.filter((video) => !video.post_draft_id && video.status === "saved");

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

  const deletePost = async (postId: number) => {
    if (!window.confirm("Delete this post and its attached media?")) {
      return;
    }

    setDeletingPostId(postId);
    const previousPosts = posts;
    setPosts((current) => current.filter((post) => post.id !== postId));
    try {
      await apiFetch<void>(`/posts/${postId}`, { method: "DELETE" });
      setImages((current) => current.filter((image) => image.post_draft_id !== postId));
      setVideos((current) => current.filter((video) => video.post_draft_id !== postId));
      notify("Post deleted.", "success");
    } catch (caughtError) {
      setPosts(previousPosts);
      notify(caughtError instanceof ApiError ? caughtError.message : "Failed to delete post.", "error");
    } finally {
      setDeletingPostId(null);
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

  if (!activeClient) {
    return <EmptyState />;
  }

  return (
    <div className="mx-auto w-full max-w-6xl">
      <div className="mb-6">
        <h2 className="text-2xl font-semibold text-foreground">Gallery</h2>
        <p className="mt-1 text-sm text-foreground/65">Saved drafts and kept media for {activeClient.name}</p>
      </div>

      {error ? <div className="mb-4 rounded-[var(--radius)] border border-[var(--destructive)] px-4 py-3 text-sm text-[var(--destructive)]">{error}</div> : null}

      {isLoading ? (
        <div className="flex min-h-64 items-center justify-center rounded-[var(--radius)] border border-border bg-sidebar text-foreground/70">
          <LoaderCircle className="mr-2 h-5 w-5 animate-spin" /> Loading gallery…
        </div>
      ) : null}

      {!isLoading ? (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {posts.map((post) => (
            <div key={post.id} className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <p className="text-sm font-semibold text-foreground">Draft #{post.id}</p>
                  <p className="mt-1 text-xs uppercase tracking-[0.12em] text-foreground/50">{post.status}</p>
                </div>
                <span className="text-xs text-foreground/50">{formatDateTime(post.created_at)}</span>
              </div>

              <p className="mt-4 whitespace-pre-wrap text-sm leading-6 text-foreground">{post.caption}</p>
              {post.hashtags?.length ? (
                <div className="mt-3 flex flex-wrap gap-2">
                  {post.hashtags.map((tag) => (
                    <span key={`${post.id}-${tag}`} className="rounded-full border border-border px-2 py-1 text-xs text-foreground/65">
                      {tag.startsWith("#") ? tag : `#${tag}`}
                    </span>
                  ))}
                </div>
              ) : null}

              {(imagesByPost.get(post.id)?.length || videosByPost.get(post.id)?.length) ? (
                <div className="mt-4 space-y-3">
                  {imagesByPost.get(post.id)?.map((image) => (
                    <div key={`image-${image.id}`}>
                    <button
                      className="inline-flex items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-xs text-foreground transition-colors hover:bg-background"
                      onClick={() => setModalItem({ kind: "images", media: image })}
                      type="button"
                    >
                      <Eye className="h-4 w-4" /> 👁️ View image
                    </button>
                    </div>
                  ))}
                  {videosByPost.get(post.id)?.map((video) => (
                    <div key={`video-${video.id}`}>
                    <button
                      className="inline-flex items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-xs text-foreground transition-colors hover:bg-background"
                      onClick={() => setModalItem({ kind: "videos", media: video })}
                      type="button"
                    >
                      <Eye className="h-4 w-4" /> 👁️ View video
                    </button>
                    </div>
                  ))}
                </div>
              ) : null}

              <div className="mt-4 grid gap-2">
                <button
                  className="inline-flex items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                  disabled={publishingKey === `${post.id}-instagram`}
                  onClick={() => void publishPost(post.id, "instagram")}
                  type="button"
                >
                  <Rocket className="h-4 w-4" /> 🚀 Publish to Instagram
                </button>
                <button
                  className="inline-flex items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
                  disabled={publishingKey === `${post.id}-tiktok`}
                  onClick={() => void publishPost(post.id, "tiktok")}
                  type="button"
                >
                  <Rocket className="h-4 w-4" /> 🚀 Publish to TikTok
                </button>
                <button
                  className="inline-flex items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background"
                  onClick={() => setSchedulePostId((current) => (current === post.id ? null : post.id))}
                  type="button"
                >
                  <CalendarClock className="h-4 w-4" /> 🕒 Schedule Post
                </button>
                <button
                  className="inline-flex items-center justify-center gap-2 rounded-[var(--radius-control)] border border-[var(--destructive)] px-3 py-2 text-sm text-[var(--destructive)] transition-colors hover:bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))] disabled:opacity-60"
                  disabled={deletingPostId === post.id}
                  onClick={() => void deletePost(post.id)}
                  type="button"
                >
                  <Trash2 className="h-4 w-4" /> 🗑 Delete
                </button>
              </div>

              {schedulePostId === post.id ? (
                <div className="mt-3 rounded-[var(--radius-control)] border border-border bg-background p-3">
                  <input
                    className="w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-sm text-foreground outline-none transition-colors focus:border-[var(--accent)]"
                    onChange={(event) => setScheduleValue(event.target.value)}
                    type="datetime-local"
                    value={scheduleValue}
                  />
                  <button
                    className="mt-3 w-full rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
                    onClick={() => void schedulePost(post.id)}
                    type="button"
                  >
                    Save schedule
                  </button>
                </div>
              ) : null}
            </div>
          ))}

          {unattachedImages.map((image) => (
            <div key={`media-image-${image.id}`} className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
              <div className="flex items-center gap-2 text-sm font-semibold text-foreground">
                <ImageIcon className="h-4 w-4 text-[var(--accent)]" /> Kept image #{image.id}
              </div>
              <div className="mt-4">
              <button
                      className="inline-flex items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-xs text-foreground transition-colors hover:bg-background"
                      onClick={() => setModalItem({ kind: "images", media: image })}
                      type="button"
                    >
                      <Eye className="h-4 w-4" /> 👁️ View media
                    </button>
              </div>
              <p className="mt-3 text-xs text-foreground/55">Publish and scheduling actions are available from the linked draft card when the API exposes that association.</p>
            </div>
          ))}

          {unattachedVideos.map((video) => (
            <div key={`media-video-${video.id}`} className="rounded-[var(--radius)] border border-border bg-sidebar p-4">
              <div className="flex items-center gap-2 text-sm font-semibold text-foreground">
                <Video className="h-4 w-4 text-[var(--accent)]" /> Kept video #{video.id}
              </div>
              <div className="mt-4">
              <button
                      className="inline-flex items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-xs text-foreground transition-colors hover:bg-background"
                      onClick={() => setModalItem({ kind: "videos", media: video })}
                      type="button"
                    >
                      <Eye className="h-4 w-4" /> 👁️ View media
                    </button>
              </div>
              <p className="mt-3 text-xs text-foreground/55">Publish and scheduling actions are available from the linked draft card when the API exposes that association.</p>
            </div>
          ))}
        </div>
      ) : null}

      {!isLoading && posts.length === 0 && unattachedImages.length === 0 && unattachedVideos.length === 0 ? (
        <div className="rounded-[var(--radius)] border border-dashed border-border bg-sidebar px-6 py-10 text-center text-sm text-foreground/65">
          No saved drafts or kept media yet.
        </div>
      ) : null}
      {modalItem ? <MediaModal item={modalItem} onClose={() => setModalItem(null)} /> : null}
    </div>
  );
}
