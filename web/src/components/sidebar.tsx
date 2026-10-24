"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { BarChart3, GalleryVerticalEnd, LogOut, MessageSquareText, MoonStar, Plus, Shield, SunMedium } from "lucide-react";
import { useAuth } from "@/contexts/auth-context";
import { useClient } from "@/contexts/client-context";
import { useTheme } from "@/contexts/theme-context";
import { useMe } from "@/hooks/use-me";
import { cn } from "@/lib/utils";

export function Sidebar({ onOpenWizard }: { onOpenWizard: () => void }) {
  const pathname = usePathname();
  const router = useRouter();
  const { logout, payload } = useAuth();
  const { clients, activeClientId, selectClient, isLoading } = useClient();
  const { mode, toggleMode } = useTheme();
  const { me } = useMe();

  const handleLogout = () => {
    logout();
    router.replace("/login");
  };

  return (
    <aside className="fixed inset-y-0 left-0 flex w-[260px] flex-col border-r border-border bg-sidebar px-4 py-5">
      <div>
        <p className="text-xs uppercase tracking-[0.2em] text-foreground/50">Agentic SMM</p>
        <h1 className="mt-2 text-xl font-semibold text-foreground">Content Console</h1>
        <p className="mt-2 text-xs text-foreground/60">
          User {payload?.telegram_id ?? payload?.user_id ?? "authenticated"}
        </p>
        {me ? <p className="mt-1 text-xs text-foreground/60">Credit: ${me.credit_balance_usd.toFixed(2)}</p> : null}
      </div>

      <nav className="mt-6 space-y-2">
        <Link
          className={cn(
            "flex items-center gap-3 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors",
            pathname === "/"
              ? "border-[var(--accent)] bg-background text-foreground"
              : "border-transparent text-foreground/70 hover:border-border hover:bg-background hover:text-foreground",
          )}
          href="/"
        >
          <MessageSquareText className="h-4 w-4" />
          Content Engine
        </Link>
        <Link
          className={cn(
            "flex items-center gap-3 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors",
            pathname === "/gallery"
              ? "border-[var(--accent)] bg-background text-foreground"
              : "border-transparent text-foreground/70 hover:border-border hover:bg-background hover:text-foreground",
          )}
          href="/gallery"
        >
          <GalleryVerticalEnd className="h-4 w-4" />
          Gallery
        </Link>
        <Link
          className={cn(
            "flex items-center gap-3 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors",
            pathname === "/usage"
              ? "border-[var(--accent)] bg-background text-foreground"
              : "border-transparent text-foreground/70 hover:border-border hover:bg-background hover:text-foreground",
          )}
          href="/usage"
        >
          <BarChart3 className="h-4 w-4" />
          Usage
        </Link>
        {me?.is_admin ? (
        <Link
          className={cn(
            "flex items-center gap-3 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors",
            pathname === "/admin"
              ? "border-[var(--accent)] bg-background text-foreground"
              : "border-transparent text-foreground/70 hover:border-border hover:bg-background hover:text-foreground",
          )}
          href="/admin"
        >
          <Shield className="h-4 w-4" />
          Admin
        </Link>
        ) : null}
      </nav>

      <div className="mt-8 flex items-center justify-between">
        <h2 className="text-sm font-medium text-foreground">Clients</h2>
        <button
          className="inline-flex items-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
          onClick={onOpenWizard}
          type="button"
        >
          <Plus className="h-3.5 w-3.5" />
          New Client
        </button>
      </div>

      <div className="mt-3 flex-1 overflow-y-auto">
        {isLoading ? <p className="text-sm text-foreground/60">Loading clients…</p> : null}
        <div className="space-y-2">
          {clients.map((client) => (
            <button
              key={client.id}
              className={cn(
                "w-full rounded-[var(--radius)] border px-3 py-3 text-left transition-colors",
                activeClientId === client.id
                  ? "border-[var(--accent)] bg-background"
                  : "border-border bg-transparent opacity-60 hover:bg-background hover:opacity-100",
              )}
              onClick={() => selectClient(client.id)}
              type="button"
            >
              <div className="flex items-center justify-between gap-3">
                <p className="truncate text-sm font-medium text-foreground">{client.name}</p>
                <span className="rounded-full border border-border px-2 py-0.5 text-[10px] uppercase tracking-wide text-foreground/60">
                  {client.platform}
                </span>
              </div>
              <p className="mt-1 line-clamp-2 text-xs text-foreground/60">{client.goals}</p>
            </button>
          ))}
        </div>
      </div>

      <div className="mt-4 space-y-2 border-t border-border pt-4">
        <div className="flex items-center justify-center gap-3 text-xs text-foreground/60">
          <Link className="hover:text-foreground hover:underline" href="/docs">Docs</Link>
          <Link className="hover:text-foreground hover:underline" href="/terms">Terms</Link>
          <Link className="hover:text-foreground hover:underline" href="/privacy">Privacy</Link>
        </div>
        <button
          className="flex w-full items-center justify-between rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background"
          onClick={toggleMode}
          type="button"
        >
          <span>{mode === "dark" ? "Light mode" : "Dark mode"}</span>
          {mode === "dark" ? <SunMedium className="h-4 w-4" /> : <MoonStar className="h-4 w-4" />}
        </button>
        <button
          className="flex w-full items-center justify-between rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background"
          onClick={handleLogout}
          type="button"
        >
          <span>Logout</span>
          <LogOut className="h-4 w-4" />
        </button>
      </div>
    </aside>
  );
}
