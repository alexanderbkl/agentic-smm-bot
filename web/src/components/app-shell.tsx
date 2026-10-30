"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import { AppWindow, Menu, Settings2, Trash2 } from "lucide-react";
import { ClientOnboardingWizard } from "@/components/client-onboarding-wizard";
import { ClientProfileModal } from "@/components/client-profile-modal";
import { ConfirmModal } from "@/components/confirm-modal";
import { Sidebar } from "@/components/sidebar";
import { useAuth } from "@/contexts/auth-context";
import { useClient } from "@/contexts/client-context";
import { useT } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { useMediaQuery } from "@/hooks/use-media-query";
import { ApiError } from "@/lib/api";
import { isPublicRoute } from "@/lib/public-routes";
import { cn } from "@/lib/utils";

const COLLAPSED_KEY = "smm.sidebar.collapsed";

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const { isAuthenticated, isHydrated } = useAuth();
  const { activeClient, deleteClient, refreshClient, selectClient } = useClient();
  const { notify } = useToast();
  const t = useT();
  const [wizardOpen, setWizardOpen] = useState(false);
  // Drawer state for narrow screens (closed by default); `collapsed` is the persisted docked state for md+.
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(false);
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);
  const [profileOpen, setProfileOpen] = useState(false);
  const handledOAuthReturn = useRef(false);
  const isDocked = useMediaQuery("(min-width: 768px)");

  useEffect(() => {
     
    setCollapsed(window.localStorage.getItem(COLLAPSED_KEY) === "1");
  }, []);

  useEffect(() => {
     
    setDrawerOpen(false);
  }, [pathname]);

  const sidebarVisible = isDocked ? !collapsed : drawerOpen;

  // The TikTok/LinkedIn OAuth callbacks redirect web-initiated flows back here with ?tiktok=connected|failed (or ?linkedin=...)&client_id=N.
  useEffect(() => {
    if (handledOAuthReturn.current || !isHydrated || !isAuthenticated) {
      return;
    }
    const params = new URLSearchParams(window.location.search);
    const provider = params.get("linkedin") ? "linkedin" : "tiktok";
    const status = params.get(provider);
    if (status !== "connected" && status !== "failed") {
      return;
    }
    handledOAuthReturn.current = true;
    const clientId = Number(params.get("client_id")) || null;
    params.delete(provider);
    params.delete("client_id");
    const query = params.toString();
    router.replace(query ? `${pathname}?${query}` : pathname, { scroll: false });

    if (status === "failed" || clientId === null) {
      notify(t(`${provider}.returnFailed`), "error");
      return;
    }
    selectClient(clientId);
    void refreshClient(clientId)
      .then((client) => {
        notify(t(`${provider}.returnConnected`, { name: client.name }), "success");
        setProfileOpen(true);
      })
      .catch(() => notify(t(`${provider}.returnFailed`), "error"));
  }, [isAuthenticated, isHydrated, notify, pathname, refreshClient, router, selectClient, t]);

  useEffect(() => {
    if (isDocked || !drawerOpen) {
      return undefined;
    }
    const previous = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setDrawerOpen(false);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      document.body.style.overflow = previous;
      window.removeEventListener("keydown", onKey);
    };
  }, [drawerOpen, isDocked]);

  const toggleSidebar = useCallback(() => {
    if (isDocked) {
      setCollapsed((current) => {
        window.localStorage.setItem(COLLAPSED_KEY, current ? "0" : "1");
        return !current;
      });
    } else {
      setDrawerOpen((current) => !current);
    }
  }, [isDocked]);

  const closeSidebar = useCallback(() => {
    if (isDocked) {
      setCollapsed(true);
      window.localStorage.setItem(COLLAPSED_KEY, "1");
    } else {
      setDrawerOpen(false);
    }
  }, [isDocked]);

  const handleDelete = async () => {
    if (!activeClient) {
      return;
    }
    setIsDeleting(true);
    try {
      await deleteClient(activeClient.id);
      notify(t("shell.clientDeleted"), "success");
      setConfirmOpen(false);
    } catch (error) {
      notify(error instanceof ApiError ? error.message : t("shell.clientDeleteFailed"), "error");
    } finally {
      setIsDeleting(false);
    }
  };

  if (isPublicRoute(pathname)) {
    return <>{children}</>;
  }

  return (
    <div className="min-h-dvh bg-background text-foreground">
      <Sidebar
        onClose={closeSidebar}
        onPick={() => setDrawerOpen(false)}
        onOpenWizard={() => {
          setWizardOpen(true);
          setDrawerOpen(false);
        }}
        visible={sidebarVisible}
      />
      {drawerOpen ? (
        <div
          aria-hidden="true"
          className="fixed inset-0 z-40 bg-black/50 md:hidden"
          onClick={() => setDrawerOpen(false)}
        />
      ) : null}
      <ClientOnboardingWizard onClose={() => setWizardOpen(false)} open={wizardOpen} />
      <ConfirmModal
        confirmLabel={t("shell.deleteClientConfirm")}
        description={t("shell.deleteClientDescription", { name: activeClient ? `"${activeClient.name}"` : t("shell.thisClient") })}
        isBusy={isDeleting}
        onCancel={() => setConfirmOpen(false)}
        onConfirm={() => void handleDelete()}
        open={confirmOpen}
        cancelLabel={t("common.cancel")}
        title={t("shell.deleteClientTitle")}
      />
      {profileOpen && activeClient ? (
        <ClientProfileModal client={activeClient} key={activeClient.id} onClose={() => setProfileOpen(false)} />
      ) : null}
      <div className={cn("transition-[padding] duration-200", collapsed ? "md:pl-0" : "md:pl-[260px]")}>
        <div className="mx-auto flex min-h-dvh w-full max-w-[1280px] flex-col px-3 pb-[max(1rem,env(safe-area-inset-bottom))] pt-3 sm:px-6 sm:pt-6">
          <div className="sticky top-0 z-30 -mx-3 mb-4 flex items-center gap-2 border-b border-border bg-background/95 px-3 pb-3 pt-[max(0.25rem,env(safe-area-inset-top))] backdrop-blur sm:static sm:mx-0 sm:mb-6 sm:gap-3 sm:rounded-[var(--radius)] sm:border sm:bg-sidebar sm:px-4 sm:py-3">
            <button
              aria-controls="app-sidebar"
              aria-expanded={sidebarVisible}
              aria-label={sidebarVisible ? t("shell.hideSidebar") : t("shell.showSidebar")}
              className={cn(
                "inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-[var(--radius-control)] border border-border text-foreground transition-colors hover:bg-sidebar",
                isDocked && !collapsed && "md:hidden",
              )}
              onClick={toggleSidebar}
              type="button"
            >
              <Menu className="h-5 w-5" />
            </button>
            <AppWindow className="hidden h-5 w-5 shrink-0 text-[var(--accent)] sm:block" />
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium">
                {activeClient ? activeClient.name : t("shell.workspace")}
              </p>
              <p className="hidden truncate text-xs text-foreground/60 sm:block">
                {activeClient
                  ? `${activeClient.platform} · ${activeClient.language}`
                  : t("shell.tagline")}
              </p>
            </div>
            {activeClient ? (
              <button
                className="inline-flex min-h-11 shrink-0 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 text-sm text-foreground transition-colors hover:bg-background"
                onClick={() => setProfileOpen(true)}
                type="button"
              >
                <Settings2 className="h-4 w-4" />
                <span className="hidden sm:inline">{t("shell.editClient")}</span>
                <span className="sr-only sm:hidden">{t("shell.editClient")}</span>
              </button>
            ) : null}
            {activeClient ? (
              <button
                className="inline-flex min-h-11 shrink-0 items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 text-sm text-[var(--destructive)] transition-colors hover:bg-background"
                onClick={() => setConfirmOpen(true)}
                type="button"
              >
                <Trash2 className="h-4 w-4" />
                <span className="hidden sm:inline">{t("shell.deleteClient")}</span>
                <span className="sr-only sm:hidden">{t("shell.deleteClient")}</span>
              </button>
            ) : null}
          </div>
          <div className="min-w-0 flex-1">{children}</div>
        </div>
      </div>
    </div>
  );
}
