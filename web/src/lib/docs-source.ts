import { docs } from "@source/server";
import { loader } from "fumadocs-core/source";
import type * as PageTree from "fumadocs-core/page-tree";

/** Fumadocs content source for content/docs/**, served under /docs. */
export const source = loader({
  baseUrl: "/docs",
  source: docs.toFumadocsSource(),
});

export type DocsPage = ReturnType<typeof source.getPages>[number];

export const DOCS_SITE_NAME = "Agentic SMM API Docs";

/** Flattened, serializable sidebar entry passed to client components. */
export type NavEntry =
  | { type: "separator"; name: string }
  | { type: "page"; name: string; url: string; depth: number };

function nodeName(name: unknown): string {
  return typeof name === "string" ? name : String(name ?? "");
}

export function flattenTree(nodes: PageTree.Node[], depth = 0): NavEntry[] {
  const out: NavEntry[] = [];
  for (const node of nodes) {
    if (node.type === "separator") {
      out.push({ type: "separator", name: nodeName(node.name) });
    } else if (node.type === "page") {
      out.push({ type: "page", name: nodeName(node.name), url: node.url, depth });
    } else {
      if (node.index) out.push({ type: "page", name: nodeName(node.name), url: node.index.url, depth });
      out.push(...flattenTree(node.children, depth + 1));
    }
  }
  return out;
}

/** Previous/next pages in sidebar order. */
export function getNeighbours(url: string): { previous?: NavEntry; next?: NavEntry } {
  const pages = flattenTree(source.pageTree.children).filter((e) => e.type === "page");
  const i = pages.findIndex((e) => e.type === "page" && e.url === url);
  if (i === -1) return {};
  return { previous: pages[i - 1], next: pages[i + 1] };
}
