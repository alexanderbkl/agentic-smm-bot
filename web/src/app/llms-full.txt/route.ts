import { source } from "@/lib/docs-source";
import { ERROR_CODES, loadEndpoints } from "@/lib/openapi-index";
import { getSiteUrl } from "@/lib/site-url";

// Whole documentation as one Markdown file for LLMs (https://llmstxt.org).
export const dynamic = "force-static";

/** Turns fumadocs' processed MDX into plain Markdown: drop heading id suffixes, Callouts → blockquotes. */
function toPlainMarkdown(md: string): string {
  return md
    .replace(/^(#{1,6} .*?) \[#[^\]]+\]$/gm, "$1")
    .replace(/<Callout\b([^>]*)>\s*([\s\S]*?)\s*<\/Callout>/g, (_, attrs: string, body: string) => {
      const title = /title="([^"]*)"/.exec(attrs)?.[1] ?? "Note";
      const lines = body.split("\n").map((l) => l.trim());
      return [`> **${title}:** ${lines[0] ?? ""}`, ...lines.slice(1).map((l) => `> ${l}`)].join("\n");
    });
}

export async function GET() {
  const base = getSiteUrl();
  const parts: string[] = [
    "# Agentic SMM API — full documentation",
    "",
    `> AI social media manager (Telegram bot + web app + REST API). Base URL: ${base}/api/v1. OpenAPI 3.1 spec: ${base}/openapi.json. Auth: \`Authorization: Bearer smm_live_<64 hex>\` (API token) or a web session JWT.`,
  ];
  for (const page of source.getPages()) {
    const body = await page.data.getText("processed");
    parts.push("", "---", "", `# ${page.data.title}`, "", `URL: ${base}${page.url}`, "");
    if (page.data.description) parts.push(`> ${page.data.description}`, "");
    parts.push(toPlainMarkdown(body).trim());
  }
  parts.push("", "---", "", "# Endpoint index", "");
  for (const ep of await loadEndpoints()) parts.push(`- \`${ep.method} ${ep.path}\` — ${ep.summary} (${ep.tag})`);
  parts.push("", "# Error codes", "", "All errors are JSON `{ \"error\": string }`.", "");
  for (const e of ERROR_CODES) parts.push(`- ${e.status} ${e.name}: ${e.meaning}`);
  return new Response(parts.join("\n") + "\n", { headers: { "Content-Type": "text/markdown; charset=utf-8" } });
}
