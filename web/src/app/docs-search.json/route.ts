import { source } from "@/lib/docs-source";
import type { SearchRecord } from "@/lib/docs-search";
import { ERROR_CODES, loadEndpoints } from "@/lib/openapi-index";

// Built once at build time; the ⌘K palette fetches it lazily.
export const dynamic = "force-static";

export async function GET() {
  const records: SearchRecord[] = [];
  for (const page of source.getPages()) {
    const title = page.data.title;
    records.push({ id: page.url, kind: "page", title, section: "Docs", url: page.url, content: page.data.description ?? "" });
    const { headings, contents } = page.data.structuredData;
    const headingText = new Map(headings.map((h) => [h.id, h.content]));
    for (const h of headings) {
      records.push({ id: `${page.url}#${h.id}`, kind: "heading", title: h.content, section: title, url: `${page.url}#${h.id}`, content: "" });
    }
    contents.forEach((c, i) => {
      if (!c.content.trim()) return;
      const url = c.heading ? `${page.url}#${c.heading}` : page.url;
      records.push({
        id: `${page.url}~${i}`,
        kind: "text",
        title: c.heading ? (headingText.get(c.heading) ?? title) : title,
        section: title,
        url,
        content: c.content.slice(0, 240),
      });
    });
  }
  for (const ep of await loadEndpoints()) {
    records.push({
      id: `op:${ep.method} ${ep.path}`,
      kind: "endpoint",
      title: `${ep.method} ${ep.path}`,
      section: ep.tag,
      url: ep.docsUrl,
      content: [ep.summary, ep.description].filter(Boolean).join(" — ").slice(0, 240),
    });
  }
  for (const e of ERROR_CODES) {
    records.push({ id: `err:${e.status}`, kind: "error", title: `${e.status} ${e.name}`, section: "Errors", url: "/docs/errors", content: e.meaning });
  }
  return Response.json(records);
}
