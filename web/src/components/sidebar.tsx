"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { BarChart3, Gift, GalleryVerticalEnd, LogOut, MessageSquareText, MoonStar, PanelLeftClose, Plus, Shield, SunMedium } from "lucide-react";
import { useAuth } from "@/contexts/auth-context";
import { useClient } from "@/contexts/client-context";
import { useTheme } from "@/contexts/theme-context";
import { useMe } from "@/hooks/use-me";
import { cn } from "@/lib/utils";

export function Sidebar({ onOpenWizard, onClose, onPick, visible }: { onOpenWizard: () => void; onClose: () => void; onPick: () => void; visible: boolean }) {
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

  const navItems = [
    { href: "/", label: "Content Engine", icon: MessageSquareText },
    { href: "/gallery", label: "Posts", icon: GalleryVerticalEnd },
    { href: "/referral", label: "Referrals", icon: Gift },
    { href: "/usage", label: "Usage", icon: BarChart3 },
    ...(me?.is_admin ? [{ href: "/admin", label: "Admin", icon: Shield }] : []),
  ];

  return (
    <aside
      aria-hidden={!visible}
      className={cn(
        "fixed inset-y-0 left-0 z-50 flex h-dvh w-[min(85vw,300px)] flex-col overflow-y-auto overscroll-contain border-r border-border bg-sidebar px-4 pb-[max(1.25rem,env(safe-area-inset-bottom))] pt-[max(1.25rem,env(safe-area-inset-top))] transition-transform duration-200 [-webkit-overflow-scrolling:touch] md:w-[260px]",
        visible ? "translate-x-0" : "pointer-events-none -translate-x-full",
      )}
      id="app-sidebar"
      inert={!visible}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-xs uppercase tracking-[0.2em] text-foreground/50">Agentic SMM</p>
          <h1 className="mt-2 text-xl font-semibold text-foreground">Content Console</h1>
          <p className="mt-2 text-xs text-foreground/60">
            User {payload?.telegram_id ?? payload?.user_id ?? "authenticated"}
          </p>
          {me ? <p className="mt-1 text-xs text-foreground/60">Credit: ${me.credit_balance_usd.toFixed(2)}</p> : null}
        </div>
        <button
          aria-label="Hide sidebar"
          className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-[var(--radius-control)] border border-border text-foreground/70 transition-colors hover:bg-background hover:text-foreground"
          onClick={onClose}
          type="button"
        >
          <PanelLeftClose className="h-4 w-4" />
        </button>
      </div>

      <nav className="mt-6 space-y-2">
        {navItems.map(({ href, label, icon: Icon }) => (
          <Link
            key={href}
            className={cn(
              "flex min-h-11 items-center gap-3 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors",
              pathname === href
                ? "border-[var(--accent)] bg-background text-foreground"
                : "border-transparent text-foreground/70 hover:border-border hover:bg-background hover:text-foreground",
            )}
            href={href}
          >
            <Icon className="h-4 w-4" />
            {label}
          </Link>
        ))}
      </nav>

      <div className="mt-8 flex items-center justify-between">
        <h2 className="text-sm font-medium text-foreground">Clients</h2>
        <button
          className="inline-flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
          onClick={onOpenWizard}
          type="button"
        >
          <Plus className="h-3.5 w-3.5" />
          New Client
        </button>
      </div>

      <div className="mt-3 min-h-24 flex-1">
        {isLoading ? <p className="text-sm text-foreground/60">Loading clients…</p> : null}
        <div className="space-y-2">
          {clients.map((client) => (
            <button
              key={client.id}
              className={cn(
                "min-h-11 w-full rounded-[var(--radius)] border px-3 py-3 text-left transition-colors",
                activeClientId === client.id
                  ? "border-[var(--accent)] bg-background"
                  : "border-border bg-transparent opacity-60 hover:bg-background hover:opacity-100",
              )}
              onClick={() => {
                selectClient(client.id);
                onPick();
              }}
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

      <div className="mt-4 shrink-0 space-y-2 border-t border-border pt-4">
        <div className="flex items-center justify-center gap-4 py-1 text-xs text-foreground/60">
          <Link className="hover:text-foreground hover:underline" href="/docs">Docs</Link>
          <Link className="hover:text-foreground hover:underline" href="/terms">Terms</Link>
          <Link className="hover:text-foreground hover:underline" href="/privacy">Privacy</Link>
        </div>
        <button
          className="flex min-h-11 w-full items-center justify-between rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background"
          onClick={toggleMode}
          type="button"
        >
          <span>{mode === "dark" ? "Light mode" : "Dark mode"}</span>
          {mode === "dark" ? <SunMedium className="h-4 w-4" /> : <MoonStar className="h-4 w-4" />}
        </button>
        <button
          className="flex min-h-11 w-full items-center justify-between rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background"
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
