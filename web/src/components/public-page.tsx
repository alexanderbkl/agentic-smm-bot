import Link from "next/link";
import { BOT_URL, BOT_USERNAME } from "@/lib/public-routes";

const NAV = [
  { href: "/docs", label: "Docs" },
  { href: "/docs/quickstart", label: "API" },
  { href: "/docs/telegram", label: "Telegram bot" },
  { href: "/terms", label: "Terms" },
  { href: "/privacy", label: "Privacy" },
];

export function PublicPage({ title, subtitle, children }: { title: string; subtitle?: string; children: React.ReactNode }) {
  return (
    <div className="min-h-dvh bg-background text-foreground">
      <header className="border-b border-border bg-sidebar">
        <div className="mx-auto flex max-w-3xl flex-wrap items-center justify-between gap-3 px-4 py-4 text-sm sm:px-6">
          <Link className="font-semibold" href="/login">Agentic SMM</Link>
          <nav className="flex flex-wrap gap-4 text-foreground/70">
            {NAV.map((n) => (
              <Link className="hover:text-foreground" href={n.href} key={n.href}>{n.label}</Link>
            ))}
            <a className="text-[var(--accent)]" href={BOT_URL} rel="noopener noreferrer" target="_blank">@{BOT_USERNAME}</a>
          </nav>
        </div>
      </header>
      <main className="mx-auto max-w-3xl px-4 py-8 sm:px-6 sm:py-10">
        <h1 className="text-3xl font-semibold">{title}</h1>
        {subtitle ? <p className="mt-2 text-sm text-foreground/60">{subtitle}</p> : null}
        <div className="mt-8 space-y-4 text-sm leading-7 text-foreground/80 [&_h2]:mt-8 [&_h2]:text-lg [&_h2]:font-semibold [&_h2]:text-foreground [&_ul]:list-disc [&_ul]:space-y-1 [&_ul]:pl-6 [&_a]:text-[var(--accent)] [&_code]:rounded [&_code]:bg-input [&_code]:px-1">
          {children}
        </div>
      </main>
    </div>
  );
}
