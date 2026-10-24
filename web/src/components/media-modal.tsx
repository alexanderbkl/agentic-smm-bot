"use client";

import { useEffect } from "react";
import { X } from "lucide-react";
import { buildAuthenticatedMediaUrl } from "@/lib/media";
import type { GeneratedImage, GeneratedVideo } from "@/types/api";

export type MediaModalItem =
  | { kind: "images"; media: GeneratedImage }
  | { kind: "videos"; media: GeneratedVideo };

// The media is only fetched once the modal opens, to save bandwidth.
export function MediaModal({ item, onClose }: { item: MediaModalItem; onClose: () => void }) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        onClose();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [onClose]);

  const src = buildAuthenticatedMediaUrl(item.media, item.kind) ?? "";

  return (
    <div
      aria-modal="true"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4"
      onClick={onClose}
      role="dialog"
    >
      <div
        className="relative max-h-full w-full max-w-3xl overflow-auto rounded-[var(--radius)] border border-border bg-background p-4"
        onClick={(event) => event.stopPropagation()}
      >
        <button
          aria-label="Close"
          className="absolute right-3 top-3 rounded-full border border-border bg-sidebar p-1 text-foreground"
          onClick={onClose}
          type="button"
        >
          <X className="h-4 w-4" />
        </button>
        {item.kind === "images" ? (
          <img alt={`Generated image ${item.media.id}`} className="mx-auto max-h-[80vh] rounded-[var(--radius-control)]" src={src} />
        ) : (
          <video className="mx-auto max-h-[80vh] rounded-[var(--radius-control)]" controls src={src}>
            <track default kind="captions" label="Generated video" srcLang="en" />
          </video>
        )}
      </div>
    </div>
  );
}
