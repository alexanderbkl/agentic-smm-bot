"use client";

import { useEffect, useRef } from "react";
import { X } from "lucide-react";
import { useT } from "@/contexts/i18n-context";
import { buildAuthenticatedMediaUrl } from "@/lib/media";
import type { GeneratedImage, GeneratedVideo } from "@/types/api";

export type MediaModalItem =
  | { kind: "images"; media: GeneratedImage; alt?: string }
  | { kind: "videos"; media: GeneratedVideo }
  | { kind: "src"; src: string; alt: string };

// The media is only fetched once the modal opens, to save bandwidth.
export function MediaModal({ item, onClose }: { item: MediaModalItem; onClose: () => void }) {
  const t = useT();
  const closeRef = useRef<HTMLButtonElement | null>(null);
  const onCloseRef = useRef(onClose);
  const kind = item.kind;

  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    const previousFocus = document.activeElement as HTMLElement | null;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    closeRef.current?.focus();
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        onCloseRef.current();
      }
      // Only one focusable control besides native video controls: keep focus inside.
      if (event.key === "Tab" && kind !== "videos") {
        event.preventDefault();
        closeRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      document.body.style.overflow = previousOverflow;
      previousFocus?.focus?.();
    };
  }, [kind]);

  const src = item.kind === "src" ? item.src : buildAuthenticatedMediaUrl(item.media, item.kind) ?? "";
  const label = item.kind === "videos" ? t("media.videoPreview") : t("media.imagePreview");

  return (
    <div
      aria-label={label}
      aria-modal="true"
      className="fixed inset-0 z-[70] flex items-center justify-center bg-black/80 p-2 sm:p-4"
      onClick={onClose}
      role="dialog"
    >
      <div
        className="relative max-h-full w-full max-w-5xl overflow-auto overscroll-contain rounded-[var(--radius)] border border-border bg-background p-2 pt-14 sm:p-4 sm:pt-14"
        onClick={(event) => event.stopPropagation()}
      >
        <button
          ref={closeRef}
          aria-label={t("common.close")}
          className="absolute right-2 top-2 inline-flex h-11 w-11 items-center justify-center rounded-full border border-border bg-sidebar text-foreground"
          onClick={onClose}
          type="button"
        >
          <X className="h-4 w-4" />
        </button>
        {item.kind === "videos" ? (
          <video className="mx-auto max-h-[80dvh] max-w-full rounded-[var(--radius-control)]" controls src={src}>
            <track default kind="captions" label={t("media.generatedVideo")} srcLang="en" />
          </video>
        ) : (
          <img
            alt={item.kind === "src" ? item.alt : item.alt ?? t("media.generatedImage", { id: item.media.id })}
            className="mx-auto max-h-[80dvh] max-w-full rounded-[var(--radius-control)] object-contain"
            src={src}
          />
        )}
      </div>
    </div>
  );
}
