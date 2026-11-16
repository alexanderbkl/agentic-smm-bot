import Link from "next/link";
import { Wand2, ArrowRight } from "lucide-react";
import { BotCta } from "@/components/bot-cta";

/**
 * Shared chrome for the secondary marketing pages (feature landing pages).
 * Kept separate from the homepage so a change here cannot regress `/`.
 */
export function MarketingPage({ children }: { children: React.ReactNode }) {
  return (
    <div className="min-h-dvh bg-background text-foreground">
      <header className="sticky top-0 z-20 border-b border-border bg-background/85 backdrop-blur">
        <div className="mx-auto flex max-w-6xl items-center justify-between gap-4 px-4 py-3 sm:px-6">
          <Link className="flex items-center gap-2 font-semibold" href="/">
            <Wand2 className="h-5 w-5 text-[var(--accent)]" />
            Agentic SMM
          </Link>
          <nav className="hidden items-center gap-6 text-sm text-foreground/70 md:flex">
            <Link className="hover:text-foreground" href="/#features">Features</Link>
            <Link className="hover:text-foreground" href="/#pricing">Pricing</Link>
            <Link className="hover:text-foreground" href="/docs">Docs</Link>
          </nav>
          <div className="flex items-center gap-2">
            <Link className="hidden text-sm text-foreground/70 hover:text-foreground sm:block" href="/login">Sign in</Link>
            <BotCta
              className="inline-flex min-h-9 items-center gap-1 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-1.5 text-sm font-medium text-white hover:bg-[var(--accent-hover)]"
              placement="feature_header"
            >
              Start free <ArrowRight className="h-4 w-4" />
            </BotCta>
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-3xl px-4 py-12 sm:px-6 sm:py-16">{children}</main>

      <footer className="border-t border-border">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 py-6 text-sm text-foreground/60 sm:px-6">
          <p>© {new Date().getFullYear()} Agentic SMM</p>
          <nav className="flex flex-wrap gap-4">
            <Link className="hover:text-foreground" href="/">Home</Link>
            <Link className="hover:text-foreground" href="/docs">Docs</Link>
            <Link className="hover:text-foreground" href="/terms">Terms</Link>
            <Link className="hover:text-foreground" href="/privacy">Privacy</Link>
            <Link className="hover:text-foreground" href="/login">Sign in</Link>
          </nav>
        </div>
      </footer>
    </div>
  );
}

export type FaqItem = { q: string; a: string };

export function Faq({ items }: { items: FaqItem[] }) {
  return (
    <div className="mt-6 divide-y divide-border rounded-[var(--radius)] border border-border">
      {items.map((item) => (
        <details className="group p-5" key={item.q}>
          <summary className="cursor-pointer list-none font-medium marker:hidden">
            {item.q}
            <span className="float-right text-[var(--accent)] transition-transform group-open:rotate-45">+</span>
          </summary>
          <p className="mt-2 text-sm text-foreground/70">{item.a}</p>
        </details>
      ))}
    </div>
  );
}

export function FinalCta({ title, body }: { title: string; body: string }) {
  return (
    <div className="mt-14 rounded-[var(--radius)] border border-border bg-sidebar p-8 text-center">
      <h2 className="text-xl font-semibold sm:text-2xl">{title}</h2>
      <p className="mx-auto mt-2 max-w-lg text-sm text-foreground/70">{body}</p>
      <BotCta
        className="mt-5 inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-5 py-2.5 text-sm font-medium text-white hover:bg-[var(--accent-hover)]"
        placement="feature_final"
      >
        Start with $1 free credit <ArrowRight className="h-4 w-4" />
      </BotCta>
    </div>
  );
}
