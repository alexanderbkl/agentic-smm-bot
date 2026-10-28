"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { FileJson, Menu, X } from "lucide-react";
import type { NavEntry } from "@/lib/docs-source";
import { BOT_URL, BOT_USERNAME } from "@/lib/public-routes";
import { SearchDialog, SearchTrigger } from "@/components/docs/search-dialog";

function SidebarNav({ entries, pathname, onNavigate }: { entries: NavEntry[]; pathname: string; onNavigate?: () => void }) {
  return (
    <nav aria-label="Documentation" className="space-y-0.5 text-sm">
      {entries.map((entry, i) =>
        entry.type === "separator" ? (
          <p className="px-2 pt-5 pb-1 text-xs font-semibold uppercase tracking-wide text-foreground/50 first:pt-0" key={`sep-${i}`}>
            {entry.name}
          </p>
        ) : (
          <Link
            aria-current={pathname === entry.url ? "page" : undefined}
            className={`block rounded-[var(--radius-control)] px-2 py-1.5 ${entry.depth > 0 && entry.url !== "/docs/endpoints" ? "pl-4" : ""} ${
              pathname === entry.url
                ? "bg-[color-mix(in_srgb,var(--accent)_12%,transparent)] font-medium text-[var(--accent)]"
                : "text-foreground/70 hover:bg-input hover:text-foreground"
            }`}
            href={entry.url}
            key={entry.url}
            onClick={onNavigate}
          >
            {entry.name}
          </Link>
        ),
      )}
    </nav>
  );
}

/** Docs chrome: header with ⌘K search, responsive sidebar (drawer on mobile) and main content slot. */
export function DocsShell({ entries, children }: { entries: NavEntry[]; children: React.ReactNode }) {
  const pathname = usePathname() ?? "/docs";
  const [menuOpen, setMenuOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);

  useEffect(() => {
    if (!menuOpen) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setMenuOpen(false);
    document.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = "";
    };
  }, [menuOpen]);

  return (
    <div className="min-h-dvh bg-background text-foreground">
      <a className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-2 focus:z-50 focus:rounded focus:bg-background focus:px-3 focus:py-2" href="#docs-content">
        Skip to content
      </a>
      <header className="sticky top-0 z-30 border-b border-border bg-sidebar/95 backdrop-blur">
        <div className="mx-auto flex h-14 max-w-7xl items-center gap-3 px-4 sm:px-6">
          <button
            aria-controls="docs-mobile-nav"
            aria-expanded={menuOpen}
            aria-label={menuOpen ? "Close navigation" : "Open navigation"}
            className="-ml-1 rounded-[var(--radius-control)] p-1.5 text-foreground/70 hover:bg-input lg:hidden"
            onClick={() => setMenuOpen((v) => !v)}
            type="button"
          >
            {menuOpen ? <X className="h-5 w-5" /> : <Menu className="h-5 w-5" />}
          </button>
          <Link className="shrink-0 font-semibold" href="/docs">
            Agentic SMM <span className="font-normal text-foreground/50">Docs</span>
          </Link>
          <div className="ml-auto flex items-center gap-3 text-sm sm:ml-6 sm:flex-1">
            <SearchTrigger onOpen={() => setSearchOpen(true)} />
          </div>
          <nav aria-label="External" className="hidden items-center gap-4 text-sm text-foreground/70 md:flex">
            <a className="inline-flex items-center gap-1 hover:text-foreground" href="/openapi.json">
              <FileJson className="h-4 w-4" /> OpenAPI
            </a>
            <Link className="hover:text-foreground" href="/login">Web app</Link>
            <a className="text-[var(--accent)]" href={BOT_URL} rel="noopener noreferrer" target="_blank">@{BOT_USERNAME}</a>
          </nav>
        </div>
      </header>

      {menuOpen ? (
        <div className="fixed inset-0 top-14 z-20 lg:hidden">
          <button aria-label="Close navigation" className="absolute inset-0 bg-black/40" onClick={() => setMenuOpen(false)} tabIndex={-1} type="button" />
          <div className="absolute inset-y-0 left-0 w-72 max-w-[85vw] overflow-y-auto border-r border-border bg-sidebar p-4" id="docs-mobile-nav">
            <SidebarNav entries={entries} onNavigate={() => setMenuOpen(false)} pathname={pathname} />
            <div className="mt-6 space-y-1 border-t border-border pt-4 text-sm text-foreground/70">
              <a className="block px-2 py-1" href="/openapi.json">OpenAPI spec</a>
              <a className="block px-2 py-1" href="/llms.txt">llms.txt</a>
            </div>
          </div>
        </div>
      ) : null}

      <div className="mx-auto flex max-w-7xl gap-8 px-4 sm:px-6">
        <aside className="sticky top-14 hidden h-[calc(100dvh-3.5rem)] w-60 shrink-0 overflow-y-auto py-8 lg:block">
          <SidebarNav entries={entries} pathname={pathname} />
        </aside>
        <main className="min-w-0 flex-1 py-8 sm:py-10" id="docs-content">
          {children}
        </main>
      </div>

      <SearchDialog onOpenChange={setSearchOpen} open={searchOpen} />
    </div>
  );
}
