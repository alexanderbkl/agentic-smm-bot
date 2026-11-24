import { apiFetch, apiUpload, ApiError } from "@/lib/api";
import type { VideoProject, VideoProjectCreateResponse, VideoShortsOptions, VideoUpload } from "@/types/api";

// The server reports chunk_size_bytes; this only covers an older backend.
const FALLBACK_CHUNK_BYTES = 8 * 1024 * 1024;
const MAX_ATTEMPTS = 10;
const REQUEST_TIMEOUT_MS = 60_000;

function isRetryable(error: unknown) {
  if (!(error instanceof ApiError)) {
    // fetch() network failures and timeouts.
    return true;
  }
  // 0: network error or stalled upload. 408: the server saw the body stall.
  // 409: offset mismatch or a previous attempt still writing; resync first.
  return error.status === 0 || error.status === 408 || error.status === 409 || error.status >= 500;
}

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));
const backoffMs = (attempt: number) => Math.min(15_000, 1000 * 2 ** (attempt - 1));

export type ChunkedUploadOptions = {
  clientId?: number | null;
  /** Shorts length range and count; omitted means automatic. */
  shorts?: VideoShortsOptions;
  onProgress?: (sent: number, total: number) => void;
};

/**
 * Uploads a video as a resumable series of small requests.
 *
 * A single multipart POST does not survive the trip: the Next.js /api/v1
 * rewrite forwards at most 10 MB of a request body, so large uploads failed
 * and later ones hung. Each chunk here stays under that limit and is retried
 * on its own, resuming from the bytes the server already has.
 *
 * Returns the new project, or null when the upload completed but the
 * response to /complete was lost (the caller should reload the list).
 */
export async function uploadVideoInChunks(file: File, { clientId, shorts, onProgress }: ChunkedUploadOptions = {}): Promise<VideoProject | null> {
  const upload = await apiFetch<VideoUpload>("/video-uploads", {
    method: "POST",
    body: JSON.stringify({
      filename: file.name,
      size_bytes: file.size,
      client_id: clientId ?? null,
      shorts_length: shorts?.length ?? "auto",
      shorts_count: shorts?.count ?? 0,
    }),
    signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
  });
  const chunkSize = upload.chunk_size_bytes > 0 ? upload.chunk_size_bytes : FALLBACK_CHUNK_BYTES;
  const base = `/video-uploads/${encodeURIComponent(upload.id)}`;

  try {
    let offset = upload.received_bytes;
    let failures = 0;

    while (offset < file.size) {
      const start = offset;
      try {
        const state = await apiUpload<VideoUpload>(`${base}?offset=${start}`, file.slice(start, Math.min(start + chunkSize, file.size)), {
          method: "PATCH",
          contentType: "application/octet-stream",
          onProgress: (loaded) => onProgress?.(start + loaded, file.size),
        });
        if (state.received_bytes <= start) {
          throw new ApiError(500, "Upload did not advance.");
        }
        offset = state.received_bytes;
        failures = 0;
        onProgress?.(offset, file.size);
      } catch (error) {
        failures += 1;
        if (!isRetryable(error) || failures >= MAX_ATTEMPTS) {
          throw error;
        }
        await sleep(backoffMs(failures));
        try {
          const state = await apiFetch<VideoUpload>(base, { signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS) });
          offset = state.received_bytes;
        } catch (resyncError) {
          if (!isRetryable(resyncError)) {
            throw resyncError;
          }
          // Keep the current offset: re-sending from an earlier offset is
          // always accepted.
        }
      }
    }

    for (let attempt = 1; ; attempt += 1) {
      try {
        const response = await apiFetch<VideoProjectCreateResponse>(`${base}/complete`, {
          method: "POST",
          signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
        });
        return response.project;
      } catch (error) {
        // A retry after a lost response finds the upload already turned
        // into a project.
        if (attempt > 1 && error instanceof ApiError && error.status === 404) {
          return null;
        }
        if (!isRetryable(error) || attempt >= MAX_ATTEMPTS) {
          throw error;
        }
        await sleep(backoffMs(attempt));
      }
    }
  } catch (error) {
    // Free the partial file now instead of leaving it for the 24 h reaper.
    void apiFetch<void>(base, { method: "DELETE" }).catch(() => undefined);
    throw error;
  }
}
