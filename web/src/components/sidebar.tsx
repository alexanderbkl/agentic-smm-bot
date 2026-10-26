"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { BarChart3, Gift, GalleryVerticalEnd, LogOut, MessageSquareText, MoonStar, PanelLeftClose, Plus, Settings, Shield, SunMedium } from "lucide-react";
import { useAuth } from "@/contexts/auth-context";
import { useClient } from "@/contexts/client-context";
import { useT } from "@/contexts/i18n-context";
import { useTheme } from "@/contexts/theme-context";
import { useMe } from "@/hooks/use-me";
import { cn } from "@/lib/utils";

// Classes prefixed with [@media(max-height:560px)] target short viewports (e.g. landscape phones):
// there nav + clients scroll together, otherwise only the clients list scrolls. The footer is always pinned.

export function Sidebar({ onOpenWizard, onClose, onPick, visible }: { onOpenWizard: () => void; onClose: () => void; onPick: () => void; visible: boolean }) {
  const pathname = usePathname();
  const router = useRouter();
  const t = useT();
  const { logout, payload } = useAuth();
  const { clients, activeClientId, selectClient, isLoading } = useClient();
  const { mode, toggleMode } = useTheme();
  const { me } = useMe();

  const handleLogout = () => {
    logout();
    router.replace("/login");
  };

  const navItems = [
    { href: "/", label: t("nav.contentEngine"), icon: MessageSquareText },
    { href: "/gallery", label: t("nav.posts"), icon: GalleryVerticalEnd },
    { href: "/referral", label: t("nav.referrals"), icon: Gift },
    { href: "/usage", label: t("nav.usage"), icon: BarChart3 },
    { href: "/settings", label: t("nav.settings"), icon: Settings },
    ...(me?.is_admin ? [{ href: "/admin", label: t("nav.admin"), icon: Shield }] : []),
  ];

  return (
    <aside
      aria-hidden={!visible}
      className={cn(
        "fixed inset-y-0 left-0 z-50 flex h-dvh w-[min(85vw,300px)] flex-col overflow-hidden border-r border-border bg-sidebar px-4 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-[max(1rem,env(safe-area-inset-top))] transition-transform duration-200 md:w-[260px]",
        "[@media(max-height:560px)]:pt-[max(0.5rem,env(safe-area-inset-top))]",
        visible ? "translate-x-0" : "pointer-events-none -translate-x-full",
      )}
      id="app-sidebar"
      inert={!visible}
    >
      <div className="flex shrink-0 items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-xs uppercase tracking-[0.2em] text-foreground/50">Agentic SMM</p>
          <h1 className={cn("mt-2 text-xl font-semibold text-foreground", "[@media(max-height:560px)]:hidden")}>{t("sidebar.title")}</h1>
          <p className={cn("mt-2 truncate text-xs text-foreground/60", "[@media(max-height:560px)]:mt-1")}>
            {t("sidebar.user", { id: String(payload?.telegram_id ?? payload?.user_id ?? t("sidebar.authenticated")) })}
            {me ? <span className={cn("hidden", "[@media(max-height:560px)]:inline")}> · ${me.credit_balance_usd.toFixed(2)}</span> : null}
          </p>
          {me ? (
            <p className={cn("mt-1 text-xs text-foreground/60", "[@media(max-height:560px)]:hidden")}>
              {t("sidebar.credit", { amount: `$${me.credit_balance_usd.toFixed(2)}` })}
            </p>
          ) : null}
        </div>
        <button
          aria-label={t("shell.hideSidebar")}
          className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-[var(--radius-control)] border border-border text-foreground/70 transition-colors hover:bg-background hover:text-foreground"
          onClick={onClose}
          type="button"
        >
          <PanelLeftClose className="h-4 w-4" />
        </button>
      </div>

      <div
        className={cn(
          "mt-4 flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain [-webkit-overflow-scrolling:touch]",
          "[@media(max-height:560px)]:mt-2",
        )}
      >
        <nav aria-label={t("sidebar.navigation")} className={cn("shrink-0 space-y-1.5", "[@media(max-height:560px)]:space-y-1")}>
          {navItems.map(({ href, label, icon: Icon }) => (
            <Link
              key={href}
              aria-current={pathname === href ? "page" : undefined}
              className={cn(
                "flex min-h-11 items-center gap-3 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors",
                "[@media(max-height:560px)]:min-h-9 [@media(max-height:560px)]:py-1.5",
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

        <section className={cn("mt-5 flex min-h-[9rem] flex-1 flex-col", "[@media(max-height:560px)]:mt-3 [@media(max-height:560px)]:min-h-0 [@media(max-height:560px)]:flex-none")}>
          <div className="flex shrink-0 items-center justify-between">
            <h2 className="text-sm font-medium text-foreground">{t("sidebar.clients")}</h2>
            <button
              className="inline-flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
              onClick={onOpenWizard}
              type="button"
            >
              <Plus className="h-3.5 w-3.5" />
              {t("sidebar.newClient")}
            </button>
          </div>

          <div
            className={cn(
              "mt-3 min-h-0 flex-1 overflow-y-auto overscroll-contain pb-2 [-webkit-overflow-scrolling:touch]",
              "[@media(max-height:560px)]:flex-none [@media(max-height:560px)]:overflow-visible",
            )}
          >
            {isLoading ? <p className="text-sm text-foreground/60">{t("sidebar.loadingClients")}</p> : null}
            {!isLoading && clients.length === 0 ? <p className="text-sm text-foreground/60">{t("sidebar.noClients")}</p> : null}
            <div className="space-y-2">
              {clients.map((client) => (
                <button
                  key={client.id}
                  aria-pressed={activeClientId === client.id}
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
                    <span className="shrink-0 rounded-full border border-border px-2 py-0.5 text-[10px] uppercase tracking-wide text-foreground/60">
                      {client.platform}
                    </span>
                  </div>
                  <p className="mt-1 line-clamp-2 text-xs text-foreground/60">{client.goals}</p>
                </button>
              ))}
            </div>
          </div>
        </section>
      </div>

      <div className={cn("mt-2 shrink-0 space-y-2 border-t border-border pt-3", "[@media(max-height:560px)]:space-y-1 [@media(max-height:560px)]:pt-2")}>
        <div className="flex items-center justify-center gap-4 py-0.5 text-xs text-foreground/60">
          <Link className="hover:text-foreground hover:underline" href="/docs">{t("sidebar.docs")}</Link>
          <Link className="hover:text-foreground hover:underline" href="/terms">{t("sidebar.terms")}</Link>
          <Link className="hover:text-foreground hover:underline" href="/privacy">{t("sidebar.privacy")}</Link>
        </div>
        <div className="flex gap-2">
          <button
            aria-label={mode === "dark" ? t("sidebar.lightMode") : t("sidebar.darkMode")}
            className={cn(
              "flex min-h-11 min-w-11 shrink-0 items-center justify-center rounded-[var(--radius-control)] border border-border text-foreground transition-colors hover:bg-background",
              "[@media(max-height:560px)]:min-h-9 [@media(max-height:560px)]:min-w-9",
            )}
            onClick={toggleMode}
            title={mode === "dark" ? t("sidebar.lightMode") : t("sidebar.darkMode")}
            type="button"
          >
            {mode === "dark" ? <SunMedium className="h-4 w-4" /> : <MoonStar className="h-4 w-4" />}
          </button>
          <button
            className={cn(
              "flex min-h-11 min-w-0 flex-1 items-center justify-between gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background",
              "[@media(max-height:560px)]:min-h-9 [@media(max-height:560px)]:py-1",
            )}
            onClick={handleLogout}
            type="button"
          >
            <span className="truncate">{t("sidebar.logout")}</span>
            <LogOut className="h-4 w-4 shrink-0" />
          </button>
        </div>
      </div>
    </aside>
  );
}
