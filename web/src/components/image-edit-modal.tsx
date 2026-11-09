"use client";

import { useEffect, useRef, useState } from "react";
import { ImagePlus, LoaderCircle, X } from "lucide-react";
import { CostEstimate, ImageModelPicker, useImageModel } from "@/components/model-picker";
import { useT } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { notifyMeChanged } from "@/hooks/use-me";
import { usePolling } from "@/hooks/use-polling";
import { apiFetch, ApiError } from "@/lib/api";
import { buildAuthenticatedMediaUrl } from "@/lib/media";
import type { Client, GeneratedImage } from "@/types/api";

const MAX_PHOTOS = 5;
const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

type Props = {
  client: Client;
  onClose: () => void;
  /** Called with the finished image so the caller can keep/attach it. */
  onUse?: (image: GeneratedImage) => void;
  useLabel?: string;
};

/** Generate from photos / edit: POST /images/edit with 1–5 images, then poll until cached. */
export function ImageEditModal({ client, onClose, onUse, useLabel }: Props) {
  const t = useT();
  const { notify } = useToast();
  const imageModel = useImageModel();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const closeRef = useRef<HTMLButtonElement | null>(null);
  const [items, setItems] = useState<{ file: File; url: string }[]>([]);
  const files = items.map((item) => item.file);
  const urlsRef = useRef<string[]>([]);
  const [prompt, setPrompt] = useState("");
  const [busy, setBusy] = useState(false);
  const [image, setImage] = useState<GeneratedImage | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    closeRef.current?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
      urlsRef.current.forEach((url) => URL.revokeObjectURL(url));
    };
  }, [onClose]);

  usePolling({
    enabled: image?.status === "generating",
    intervalMs: 3000,
    callback: async () => {
      if (image) {
        setImage(await apiFetch<GeneratedImage>(`/images/${image.id}`));
      }
    },
  });

  const addFiles = (list: FileList | null) => {
    if (!list) {
      return;
    }
    const accepted = Array.from(list).filter((file) => file.type.startsWith("image/"));
    if (accepted.some((file) => file.size > MAX_IMAGE_BYTES)) {
      setError(t("upload.tooBig"));
      return;
    }
    if (files.length + accepted.length > MAX_PHOTOS) {
      setError(t("edit.tooMany"));
    } else {
      setError(null);
    }
    const added = accepted.slice(0, Math.max(MAX_PHOTOS - items.length, 0)).map((file) => {
      const url = URL.createObjectURL(file);
      urlsRef.current.push(url);
      return { file, url };
    });
    setItems((current) => [...current, ...added]);
  };

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      const form = new FormData();
      form.append("client_id", String(client.id));
      form.append("prompt", prompt.trim());
      form.append("language", client.language);
      if (imageModel.provider) {
        form.append("model", imageModel.provider);
      }
      files.forEach((file) => form.append("image", file));
      setImage(await apiFetch<GeneratedImage>("/images/edit", { method: "POST", body: form }));
      notifyMeChanged();
      notify(t("edit.started"), "success");
    } catch (caughtError) {
      setError(caughtError instanceof ApiError ? caughtError.message : t("edit.failed"));
    } finally {
      setBusy(false);
    }
  };

  const ready = image?.status === "cached" || image?.status === "saved";
  const canSubmit = files.length > 0 && prompt.trim().length > 0 && !busy && image?.status !== "generating" && !imageModel.insufficient;

  return (
    <div className="fixed inset-0 z-[70] flex items-center justify-center bg-black/70 p-2 sm:p-4" onClick={onClose}>
      <div
        aria-label={t("edit.title")}
        aria-modal="true"
        className="relative max-h-full w-full max-w-lg overflow-y-auto overscroll-contain rounded-[var(--radius)] border border-border bg-background p-4"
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
        <h3 className="pr-10 text-lg font-semibold text-foreground">{t("edit.title")}</h3>
        <p className="mt-1 text-sm text-foreground/65">{t("edit.hint")}</p>

        <div className="mt-4">
          <p className="mb-1.5 text-xs uppercase tracking-wide text-foreground/60">{t("edit.photos", { count: files.length })}</p>
          <div className="flex flex-wrap gap-2">
            {items.map(({ file, url }, index) => (
              <div key={`${file.name}-${index}`} className="relative h-20 w-20 overflow-hidden rounded-[var(--radius-control)] border border-border">
                <img alt={file.name} className="h-full w-full object-cover" src={url} />
                <button
                  aria-label={t("common.delete")}
                  className="absolute right-0.5 top-0.5 inline-flex h-6 w-6 items-center justify-center rounded-full bg-black/70 text-white"
                  disabled={busy}
                  onClick={() => setItems((current) => current.filter((_, i) => i !== index))}
                  type="button"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            ))}
            {files.length < MAX_PHOTOS ? (
              <button
                className="inline-flex h-20 w-20 flex-col items-center justify-center gap-1 rounded-[var(--radius-control)] border border-dashed border-border text-xs text-foreground/70 hover:bg-sidebar"
                disabled={busy}
                onClick={() => inputRef.current?.click()}
                type="button"
              >
                <ImagePlus className="h-5 w-5" /> {t("edit.pick")}
              </button>
            ) : null}
          </div>
          <input
            ref={inputRef}
            accept="image/png,image/jpeg,image/webp"
            aria-label={t("edit.pick")}
            className="sr-only"
            multiple
            onChange={(event) => {
              addFiles(event.target.files);
              event.target.value = "";
            }}
            tabIndex={-1}
            type="file"
          />
        </div>

        <textarea
          aria-label={t("edit.prompt")}
          className="mt-4 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] sm:text-sm"
          onChange={(event) => setPrompt(event.target.value)}
          placeholder={t("edit.prompt")}
          rows={3}
          value={prompt}
        />

        <div className="mt-3 space-y-3">
          <ImageModelPicker disabled={busy} options={imageModel} />
          <CostEstimate cost={imageModel.estimate} insufficient={imageModel.insufficient} />
        </div>

        {error ? <p className="mt-3 text-sm text-[var(--destructive)]">{error}</p> : null}

        {image?.status === "generating" ? (
          <div className="mt-4 flex items-center gap-2 text-sm text-foreground/70">
            <LoaderCircle className="h-4 w-4 animate-spin" /> {t("edit.generating")}
          </div>
        ) : null}
        {image?.status === "failed" ? <p className="mt-4 text-sm text-[var(--destructive)]">{t("variation.imageGenerationFailed")}</p> : null}
        {ready && image ? (
          <div className="mt-4">
            <img alt={t("edit.result")} className="w-full rounded-[var(--radius-control)] border border-border" src={buildAuthenticatedMediaUrl(image, "images") ?? ""} />
            {onUse ? (
              <button
                className="mt-3 min-h-11 w-full rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground hover:bg-sidebar"
                onClick={() => {
                  onUse(image);
                  onClose();
                }}
                type="button"
              >
                {useLabel ?? t("variation.keep")}
              </button>
            ) : null}
          </div>
        ) : null}

        <button
          className="mt-4 inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
          disabled={!canSubmit}
          onClick={() => void submit()}
          type="button"
        >
          {busy ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <ImagePlus className="h-4 w-4" />} {t("edit.submit")}
        </button>
      </div>
    </div>
  );
}
