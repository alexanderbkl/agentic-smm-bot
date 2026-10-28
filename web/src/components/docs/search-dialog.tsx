"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { Command } from "cmdk";
import Fuse from "fuse.js";
import { AlertCircle, FileText, Hash, LoaderCircle, Search, TerminalSquare } from "lucide-react";
import { SEARCH_INDEX_URL, type SearchRecord } from "@/lib/docs-search";

const KIND_ICON = { page: FileText, heading: Hash, text: FileText, endpoint: TerminalSquare, error: AlertCircle } as const;
const KIND_LABEL = { page: "Pages", heading: "Sections", text: "Content", endpoint: "Endpoints", error: "Error codes" } as const;
const GROUP_ORDER: SearchRecord["kind"][] = ["endpoint", "page", "heading", "error", "text"];

let indexPromise: Promise<SearchRecord[]> | null = null;
function loadIndex(): Promise<SearchRecord[]> {
  indexPromise ??= fetch(SEARCH_INDEX_URL)
    .then((r) => (r.ok ? (r.json() as Promise<SearchRecord[]>) : Promise.reject(new Error(String(r.status)))))
    .catch((err) => {
      indexPromise = null;
      throw err;
    });
  return indexPromise;
}

function isMac() {
  return typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);
}

export function SearchTrigger({ onOpen }: { onOpen: () => void }) {
  const [mod, setMod] = useState("Ctrl");
  useEffect(() => setMod(isMac() ? "⌘" : "Ctrl"), []);
  return (
    <button
      aria-keyshortcuts="Meta+K Control+K"
      className="flex w-full max-w-sm items-center gap-2 rounded-[var(--radius-control)] border border-border bg-input px-3 py-1.5 text-left text-foreground/50 hover:text-foreground/80"
      onClick={onOpen}
      type="button"
    >
      <Search className="h-4 w-4 shrink-0" />
      <span className="flex-1 truncate">Search docs…</span>
      <kbd className="hidden rounded border border-border px-1.5 font-sans text-xs sm:inline">{mod} K</kbd>
    </button>
  );
}

/** ⌘K / Ctrl+K command palette over the static docs search index (pages, endpoints, error codes). */
export function SearchDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const router = useRouter();
  const [query, setQuery] = useState("");
  const [records, setRecords] = useState<SearchRecord[] | null>(null);
  const [failed, setFailed] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const restoreFocus = useRef<HTMLElement | null>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const typing = target && (target.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName));
      if ((e.key === "k" || e.key === "K") && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        onOpenChange(!open);
      } else if (e.key === "/" && !typing && !open) {
        e.preventDefault();
        onOpenChange(true);
      }
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [open, onOpenChange]);

  useEffect(() => {
    if (!open) return;
    restoreFocus.current = document.activeElement as HTMLElement | null;
    inputRef.current?.focus();
    let cancelled = false;
    loadIndex()
      .then((r) => !cancelled && (setRecords(r), setFailed(false)))
      .catch(() => !cancelled && setFailed(true));
    return () => {
      cancelled = true;
      restoreFocus.current?.focus?.();
    };
  }, [open]);

  const fuse = useMemo(
    () =>
      records
        ? new Fuse(records, {
            keys: [
              { name: "title", weight: 3 },
              { name: "section", weight: 1 },
              { name: "content", weight: 1 },
            ],
            ignoreLocation: true,
            threshold: 0.35,
            minMatchCharLength: 2,
          })
        : null,
    [records],
  );

  const groups = useMemo(() => {
    const q = query.trim();
    let hits: SearchRecord[];
    if (!records) hits = [];
    else if (!q) hits = records.filter((r) => r.kind === "page");
    else hits = (fuse?.search(q, { limit: 40 }) ?? []).map((h) => h.item);
    const byKind = new Map<SearchRecord["kind"], SearchRecord[]>();
    for (const hit of hits) byKind.set(hit.kind, [...(byKind.get(hit.kind) ?? []), hit]);
    return GROUP_ORDER.filter((k) => byKind.has(k)).map((k) => ({ kind: k, items: byKind.get(k)!.slice(0, 8) }));
  }, [fuse, query, records]);

  if (!open) return null;

  const close = () => {
    onOpenChange(false);
    setQuery("");
  };
  const go = (url: string) => {
    close();
    router.push(url);
  };

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center p-4 pt-[10vh]">
      <button aria-label="Close search" className="absolute inset-0 bg-black/50" onClick={close} tabIndex={-1} type="button" />
      <div aria-label="Search documentation" aria-modal="true" className="relative w-full max-w-xl overflow-hidden rounded-[var(--radius)] border border-border bg-background shadow-2xl" role="dialog">
        <Command label="Search documentation" loop onKeyDown={(e) => e.key === "Escape" && (e.preventDefault(), close())} shouldFilter={false}>
          <div className="flex items-center gap-2 border-b border-border px-3">
            <Search className="h-4 w-4 shrink-0 text-foreground/50" />
            <Command.Input
              className="h-12 w-full bg-transparent text-sm outline-none placeholder:text-foreground/40"
              onValueChange={setQuery}
              placeholder="Search endpoints, tokens, error codes…"
              ref={inputRef}
              value={query}
            />
            <kbd className="shrink-0 whitespace-nowrap rounded border border-border px-1.5 text-xs text-foreground/50">Esc</kbd>
          </div>
          <Command.List className="max-h-[60vh] overflow-y-auto p-2 text-sm">
            {!records && !failed ? (
              <Command.Loading>
                <div className="flex items-center gap-2 px-3 py-6 text-foreground/60"><LoaderCircle className="h-4 w-4 animate-spin" /> Loading index…</div>
              </Command.Loading>
            ) : null}
            {failed ? <p className="px-3 py-6 text-center text-foreground/60">Couldn’t load the search index.</p> : null}
            {records ? <Command.Empty className="px-3 py-6 text-center text-foreground/60">No results for “{query}”.</Command.Empty> : null}
            {groups.map((group) => (
              <Command.Group
                className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:pt-2 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-xs [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-foreground/50"
                heading={KIND_LABEL[group.kind]}
                key={group.kind}
              >
                {group.items.map((item) => {
                  const Icon = KIND_ICON[item.kind];
                  return (
                    <Command.Item
                      className="flex cursor-pointer items-start gap-3 rounded-[var(--radius-control)] px-2 py-2 data-[selected=true]:bg-input"
                      key={item.id}
                      onSelect={() => go(item.url)}
                      value={item.id}
                    >
                      <Icon className="mt-0.5 h-4 w-4 shrink-0 text-foreground/50" />
                      <span className="min-w-0">
                        <span className={`block truncate ${item.kind === "endpoint" ? "font-mono text-[13px]" : "font-medium"}`}>{item.title}</span>
                        <span className="block truncate text-xs text-foreground/50">
                          {item.section}
                          {item.kind !== "page" && item.content ? ` · ${item.content}` : ""}
                        </span>
                      </span>
                    </Command.Item>
                  );
                })}
              </Command.Group>
            ))}
          </Command.List>
        </Command>
      </div>
    </div>
  );
}
