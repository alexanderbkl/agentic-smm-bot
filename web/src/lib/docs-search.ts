/** One searchable entry of the build-time docs index served at /docs-search.json. */
export type SearchRecord = {
  id: string;
  kind: "page" | "heading" | "text" | "endpoint" | "error";
  title: string;
  /** Page (or section) the record belongs to, shown as context. */
  section: string;
  url: string;
  content: string;
};

export const SEARCH_INDEX_URL = "/docs-search.json";
