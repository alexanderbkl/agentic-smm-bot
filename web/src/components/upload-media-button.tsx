"use client";

import { useRef, useState } from "react";
import { LoaderCircle, Upload } from "lucide-react";
import { useT } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { apiFetch, ApiError } from "@/lib/api";
import type { GeneratedImage, GeneratedVideo } from "@/types/api";

export type UploadedMedia = { kind: "image"; image: GeneratedImage } | { kind: "video"; video: GeneratedVideo };

const MAX_IMAGE_BYTES = 10 * 1024 * 1024;
const MAX_VIDEO_BYTES = 50 * 1024 * 1024;

/** Attaches the user's own image/video to a post draft via POST /posts/{id}/media. */
export function UploadMediaButton({ getPostId, onUploaded, disabled, className }: {
  getPostId: () => Promise<number>;
  onUploaded: (media: UploadedMedia) => void;
  disabled?: boolean;
  className?: string;
}) {
  const t = useT();
  const { notify } = useToast();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [busy, setBusy] = useState(false);

  const handleFile = async (file: File) => {
    const limit = file.type.startsWith("video/") ? MAX_VIDEO_BYTES : MAX_IMAGE_BYTES;
    if (file.size > limit) {
      notify(t("upload.tooBig"), "error");
      return;
    }
    setBusy(true);
    try {
      const postId = await getPostId();
      const form = new FormData();
      form.append("file", file);
      const result = await apiFetch<{ kind: "image" | "video"; image?: GeneratedImage; video?: GeneratedVideo }>(
        `/posts/${postId}/media`,
        { method: "POST", body: form },
      );
      if (result.kind === "video" && result.video) {
        onUploaded({ kind: "video", video: result.video });
      } else if (result.image) {
        onUploaded({ kind: "image", image: result.image });
      }
      notify(t("upload.done"), "success");
    } catch (caughtError) {
      notify(caughtError instanceof ApiError ? caughtError.message : t("upload.failed"), "error");
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <input
        ref={inputRef}
        accept="image/png,image/jpeg,image/webp,video/mp4"
        aria-label={t("upload.button")}
        className="sr-only"
        onChange={(event) => {
          const file = event.target.files?.[0];
          event.target.value = "";
          if (file) {
            void handleFile(file);
          }
        }}
        tabIndex={-1}
        type="file"
      />
      <button
        className={
          className ??
          "inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background disabled:opacity-60"
        }
        disabled={disabled || busy}
        onClick={() => inputRef.current?.click()}
        type="button"
      >
        {busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Upload className="h-4 w-4" />}
        {busy ? t("upload.uploading") : t("upload.button")}
      </button>
    </>
  );
}
