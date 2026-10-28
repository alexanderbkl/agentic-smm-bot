import { readFile } from "node:fs/promises";
import path from "node:path";

type Operation = { summary?: string; description?: string; operationId?: string; tags?: string[] };
type Spec = { paths: Record<string, Record<string, Operation>> };

export type EndpointSummary = { method: string; path: string; summary: string; description: string; tag: string; docsUrl: string };

const TAG_DOCS: Record<string, string> = {
  Authentication: "/docs/authentication",
  "API tokens": "/docs/tokens",
  Clients: "/docs/endpoints/clients",
  "Content engine": "/docs/endpoints/content-engine",
  "Post drafts": "/docs/endpoints/posts",
  Images: "/docs/endpoints/images",
  Videos: "/docs/endpoints/videos",
  "Media streaming": "/docs/authentication",
  Account: "/docs/endpoints/account",
  Admin: "/docs/endpoints/admin",
  System: "/docs/endpoints",
};

const METHODS = ["get", "post", "put", "patch", "delete"];

/** Reads public/openapi.json (build time) and lists its operations with a matching docs page. */
export async function loadEndpoints(): Promise<EndpointSummary[]> {
  const raw = await readFile(path.join(process.cwd(), "public", "openapi.json"), "utf8");
  const spec = JSON.parse(raw) as Spec;
  const out: EndpointSummary[] = [];
  for (const [p, item] of Object.entries(spec.paths)) {
    for (const method of METHODS) {
      const op = item[method];
      if (!op) continue;
      const tag = op.tags?.[0] ?? "System";
      out.push({
        method: method.toUpperCase(),
        path: p,
        summary: op.summary ?? "",
        description: (op.description ?? "").replace(/\s+/g, " ").trim(),
        tag,
        docsUrl: TAG_DOCS[tag] ?? "/docs/endpoints",
      });
    }
  }
  return out;
}

export const ERROR_CODES: { status: number; name: string; meaning: string }[] = [
  { status: 400, name: "Bad Request", meaning: "Invalid input, unknown model, scheduled_at in the past, token limit reached" },
  { status: 401, name: "Unauthorized", meaning: "Missing/invalid/expired/revoked JWT or API token; API token sent in ?access_token=" },
  { status: 402, name: "Payment Required", meaning: "Insufficient credit for the estimated generation cost" },
  { status: 403, name: "Forbidden", meaning: "Resource owned by another user; API token on /settings/tokens; non-admin on /admin" },
  { status: 404, name: "Not Found", meaning: "Unknown id or expired bulk-plan job" },
  { status: 409, name: "Conflict", meaning: "Post already published" },
  { status: 413, name: "Payload Too Large", meaning: "Image > 10 MB or upload > 50 MB" },
  { status: 422, name: "Unprocessable Entity", meaning: "Publish/schedule without platform credentials or saved media, or feature disabled" },
  { status: 501, name: "Not Implemented", meaning: "Feature not configured on this server" },
  { status: 500, name: "Internal Server Error", meaning: "Unexpected failure; retry with backoff" },
];
