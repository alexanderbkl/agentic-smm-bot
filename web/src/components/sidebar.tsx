"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useState } from "react";
import { CalendarDays, ChevronDown, Clapperboard, History, Image as ImageIcon, Layers, Plus, Gift, GalleryVerticalEnd, MessageSquareText, PanelLeftClose, Sparkles, Video, Wallet } from "lucide-react";
import { SidebarMoreMenu } from "@/components/sidebar-more-menu";
import { useAuth } from "@/contexts/auth-context";
import { useClient } from "@/contexts/client-context";
import { useT } from "@/contexts/i18n-context";
import { useMe } from "@/hooks/use-me";
import { cn } from "@/lib/utils";

// Layout: header, primary nav and footer are shrink-0; only the client list
// (flex-1 min-h-0 overflow-y-auto) scrolls. Secondary destinations live in the
// footer's "More" menu. [@media(max-height:560px)] classes compact short viewports.

export function Sidebar({ onOpenWizard, onClose, onPick, visible }: { onOpenWizard: () => void; onClose: () => void; onPick: () => void; visible: boolean }) {
  const pathname = usePathname();
  const router = useRouter();
  const t = useT();
  const { logout, payload } = useAuth();
  const { clients, activeClientId, selectClient, isLoading } = useClient();
  const { me } = useMe();

  const handleLogout = () => {
    logout();
    router.replace("/login");
  };

  const primaryNavItems = [
    { href: "/app", label: t("nav.contentEngine"), icon: MessageSquareText },
    { href: "/create", label: t("nav.create"), icon: Sparkles },
    { href: "/gallery", label: t("nav.posts"), icon: GalleryVerticalEnd },
    { href: "/referral", label: t("nav.referrals"), icon: Gift },
  ];

  // Planning and media destinations sit below the client list and are collapsed
  // by default so the client list keeps most of the sidebar's vertical space.
  const planningMediaItems = [
    { href: "/plan", label: t("nav.plan"), icon: CalendarDays },
    { href: "/images", label: t("nav.images"), icon: ImageIcon },
    { href: "/videos", label: t("nav.videos"), icon: Video },
    { href: "/video-studio", label: t("nav.videoStudio"), icon: Clapperboard },
  ];
  const planningMediaActive = planningMediaItems.some(({ href }) => pathname === href);
  const [planningMediaOpen, setPlanningMediaOpen] = useState(false);

  return (
    <aside
      aria-hidden={!visible}
      className={cn(
        "fixed inset-y-0 left-0 z-50 flex h-dvh w-[min(85vw,300px)] flex-col border-r border-border bg-sidebar px-4 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-[max(1rem,env(safe-area-inset-top))] transition-transform duration-200 md:w-[260px]",
        "[@media(max-height:560px)]:pt-[max(0.5rem,env(safe-area-inset-top))]",
        visible ? "translate-x-0" : "pointer-events-none -translate-x-full",
      )}
      id="app-sidebar"
      inert={!visible}
    >
      <div className="flex shrink-0 items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-xs uppercase tracking-[0.2em] text-foreground/60">Agentic SMM</p>
          <h1 className={cn("mt-2 text-xl font-semibold text-foreground", "[@media(max-height:560px)]:hidden")}>{t("sidebar.title")}</h1>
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

      <nav aria-label={t("sidebar.navigation")} className={cn("mt-4 shrink-0 space-y-1.5", "[@media(max-height:560px)]:mt-2 [@media(max-height:560px)]:space-y-1")}>
        {primaryNavItems.map(({ href, label, icon: Icon }) => (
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

      <section aria-labelledby="sidebar-clients-heading" className={cn("mt-5 flex min-h-0 flex-1 flex-col", "[@media(max-height:560px)]:mt-3")}>
        <div className="flex shrink-0 items-center justify-between">
          <h2 className="text-sm font-medium text-foreground" id="sidebar-clients-heading">{t("sidebar.clients")}</h2>
          <button
            className="inline-flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-[var(--accent-hover)]"
            onClick={onOpenWizard}
            type="button"
          >
            <Plus className="h-3.5 w-3.5" />
            {t("sidebar.newClient")}
          </button>
        </div>

        <div className="-mx-1 mt-3 min-h-0 flex-1 overflow-y-auto overscroll-contain px-1 pb-2 [-webkit-overflow-scrolling:touch]" data-testid="sidebar-client-list">
          {isLoading ? <p className="text-sm text-foreground/60">{t("sidebar.loadingClients")}</p> : null}
          {!isLoading && clients.length === 0 ? <p className="text-sm text-foreground/60">{t("sidebar.noClients")}</p> : null}
          <div className="space-y-2">
            {clients.map((client) => (
              <div key={client.id}>
              <button
                aria-pressed={activeClientId === client.id}
                className={cn(
                  "min-h-11 w-full rounded-[var(--radius)] border px-3 py-3 text-left transition-colors",
                  activeClientId === client.id
                    ? "border-[var(--accent)] bg-background"
                    : "border-border bg-transparent text-foreground/70 hover:bg-background hover:text-foreground",
                )}
                onClick={() => {
                  selectClient(client.id);
                  onPick();
                }}
                type="button"
              >
                <div className="flex items-center justify-between gap-3">
                  <p className="truncate text-sm font-medium text-foreground">{client.name}</p>
                  <span className="shrink-0 rounded-full border border-border px-2 py-0.5 text-[10px] uppercase tracking-wide text-foreground/70">
                    {client.platform}
                  </span>
                </div>
                <p className="mt-1 line-clamp-2 text-xs text-foreground/70">{client.goals}</p>
              </button>
              {activeClientId === client.id ? (
                <Link
                  aria-current={pathname === "/history" ? "page" : undefined}
                  className={cn(
                    "ml-3 mt-1 flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] border px-3 py-2 text-xs transition-colors",
                    pathname === "/history"
                      ? "border-[var(--accent)] bg-background text-foreground"
                      : "border-transparent text-foreground/70 hover:border-border hover:bg-background hover:text-foreground",
                  )}
                  href="/history"
                  onClick={onPick}
                >
                  <History className="h-3.5 w-3.5" />
                  {t("nav.history")}
                </Link>
              ) : null}
              </div>
            ))}
          </div>
        </div>
      </section>

      <div className="mt-2 shrink-0">
        <button
          aria-controls={planningMediaOpen ? "sidebar-planning-media" : undefined}
          aria-expanded={planningMediaOpen}
          className={cn(
            "flex min-h-11 w-full items-center gap-3 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors",
            "[@media(max-height:560px)]:min-h-9 [@media(max-height:560px)]:py-1.5",
            planningMediaActive && !planningMediaOpen
              ? "border-[var(--accent)] bg-background text-foreground"
              : "border-transparent text-foreground/70 hover:border-border hover:bg-background hover:text-foreground",
          )}
          onClick={() => setPlanningMediaOpen((current) => !current)}
          type="button"
        >
          <Layers aria-hidden="true" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1 text-left">{t("sidebar.plansAndMedia")}</span>
          {planningMediaActive && !planningMediaOpen ? (
            <span aria-hidden="true" className="h-2 w-2 shrink-0 rounded-full bg-[var(--accent)]" />
          ) : null}
          <ChevronDown
            aria-hidden="true"
            className={cn("h-4 w-4 shrink-0 transition-transform", planningMediaOpen && "rotate-180")}
          />
        </button>
        {planningMediaOpen ? (
          <div className="mt-1 space-y-1" id="sidebar-planning-media">
            {planningMediaItems.map(({ href, label, icon: Icon }) => (
              <Link
                key={href}
                aria-current={pathname === href ? "page" : undefined}
                className={cn(
                  "ml-3 flex min-h-10 items-center gap-2 rounded-[var(--radius-control)] border px-3 py-2 text-xs transition-colors",
                  "[@media(max-height:560px)]:min-h-9 [@media(max-height:560px)]:py-1.5",
                  pathname === href
                    ? "border-[var(--accent)] bg-background text-foreground"
                    : "border-transparent text-foreground/70 hover:border-border hover:bg-background hover:text-foreground",
                )}
                href={href}
                onClick={onPick}
              >
                <Icon aria-hidden="true" className="h-3.5 w-3.5" />
                {label}
              </Link>
            ))}
          </div>
        ) : null}
      </div>

      <div className={cn("mt-2 shrink-0 space-y-2 border-t border-border pt-3", "[@media(max-height:560px)]:space-y-1 [@media(max-height:560px)]:pt-2")}>
        {me ? (
          <div className="flex items-center justify-between gap-2 text-xs text-foreground/70">
            <span className="inline-flex min-w-0 items-center gap-1.5 truncate">
              <Wallet aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
              {t("sidebar.credit", { amount: `$${me.credit_balance_usd.toFixed(2)}` })}
            </span>
            <Link
              className="shrink-0 rounded-[var(--radius-control)] px-2 py-1 font-medium text-[var(--accent)] underline-offset-2 hover:underline"
              href="/credits"
            >
              {t("credits.topUp")}
            </Link>
          </div>
        ) : null}
        <SidebarMoreMenu
          key={pathname}
          isAdmin={Boolean(me?.is_admin)}
          aiConsole={Boolean(me?.ai_console)}
          onLogout={handleLogout}
          pathname={pathname}
          userLabel={t("sidebar.user", { id: String(payload?.telegram_id ?? payload?.user_id ?? t("sidebar.authenticated")) })}
        />
      </div>
    </aside>
  );
}
