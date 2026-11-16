"use client";

import Link from "next/link";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { BarChart3, Bot, ChevronUp, Coins, GraduationCap, LogOut, Monitor, MoonStar, MoreHorizontal, Settings, Shield, SunMedium } from "lucide-react";
import { useT } from "@/contexts/i18n-context";
import { useTheme } from "@/contexts/theme-context";
import type { TranslationKey } from "@/lib/i18n";
import { THEME_PREFERENCES, type ThemePreference } from "@/lib/theme";
import { cn } from "@/lib/utils";

const THEME_OPTIONS: Record<ThemePreference, { label: TranslationKey; icon: typeof SunMedium }> = {
  light: { label: "theme.light", icon: SunMedium },
  dark: { label: "theme.dark", icon: MoonStar },
  system: { label: "theme.system", icon: Monitor },
};

const itemClass =
  "flex min-h-10 w-full items-center gap-3 rounded-[var(--radius-control)] px-3 py-2 text-left text-sm text-foreground/80 outline-none transition-colors hover:bg-sidebar hover:text-foreground focus-visible:bg-sidebar focus-visible:text-foreground";

type SidebarMoreMenuProps = {
  isAdmin: boolean;
  /** Console access is a separate permission from admin. */
  aiConsole: boolean;
  pathname: string | null;
  userLabel: string;
  onLogout: () => void;
};

export function SidebarMoreMenu({ isAdmin, aiConsole, pathname, userLabel, onLogout }: SidebarMoreMenuProps) {
  const t = useT();
  const { preference, setPreference } = useTheme();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const menuId = useId();

  const close = useCallback((restoreFocus = false) => {
    setOpen(false);
    if (restoreFocus) {
      triggerRef.current?.focus();
    }
  }, []);

  useEffect(() => {
    if (!open) {
      return undefined;
    }
    menuRef.current?.querySelector<HTMLElement>("[role^='menuitem']")?.focus();

    const onPointerDown = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) {
        close();
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.stopPropagation();
        close(true);
        return;
      }
      if (event.key !== "ArrowDown" && event.key !== "ArrowUp") {
        return;
      }
      const items = Array.from(menuRef.current?.querySelectorAll<HTMLElement>("[role^='menuitem']") ?? []);
      if (items.length === 0) {
        return;
      }
      event.preventDefault();
      const index = items.indexOf(document.activeElement as HTMLElement);
      const next = event.key === "ArrowDown" ? (index + 1) % items.length : (index - 1 + items.length) % items.length;
      items[next]?.focus();
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [close, open]);

  const isLinkActive = (href: string) => pathname === href || (href === "/tutorial" && pathname?.startsWith("/tutorial/"));

  const links = [
    { href: "/tutorial", label: t("nav.tutorial"), icon: GraduationCap },
    { href: "/credits", label: t("credits.buy"), icon: Coins },
    { href: "/usage", label: t("nav.usage"), icon: BarChart3 },
    { href: "/settings", label: t("nav.settings"), icon: Settings },
    ...(aiConsole ? [{ href: "/console", label: t("nav.console"), icon: Bot }] : []),
    ...(isAdmin ? [{ href: "/admin", label: t("nav.admin"), icon: Shield }] : []),
  ];

  return (
    <div className="relative" ref={rootRef}>
      {open ? (
        <div
          aria-label={t("sidebar.more")}
          className="absolute bottom-full left-0 right-0 z-10 mb-2 max-h-[calc(100dvh-7rem)] overflow-y-auto rounded-[var(--radius)] border border-border bg-background p-1.5 shadow-lg"
          id={menuId}
          ref={menuRef}
          role="menu"
        >
          {links.map(({ href, label, icon: Icon }) => (
            <Link
              key={href}
              aria-current={isLinkActive(href) ? "page" : undefined}
              className={cn(itemClass, isLinkActive(href) && "bg-sidebar font-medium text-foreground")}
              href={href}
              onClick={() => close()}
              role="menuitem"
            >
              <Icon aria-hidden="true" className="h-4 w-4" />
              {label}
            </Link>
          ))}

          <div className="my-1.5 border-t border-border" role="separator" />
          <p className="px-3 pb-1 pt-0.5 text-xs font-medium text-foreground/70" id={`${menuId}-theme`}>{t("theme.label")}</p>
          <div aria-labelledby={`${menuId}-theme`} role="group">
            {THEME_PREFERENCES.map((option) => {
              const { label, icon: Icon } = THEME_OPTIONS[option];
              return (
                <button
                  key={option}
                  aria-checked={preference === option}
                  className={cn(itemClass, preference === option && "font-medium text-foreground")}
                  onClick={() => setPreference(option)}
                  role="menuitemradio"
                  type="button"
                >
                  <Icon aria-hidden="true" className="h-4 w-4" />
                  <span className="flex-1">{t(label)}</span>
                  {preference === option ? <span aria-hidden="true" className="h-2 w-2 rounded-full bg-[var(--accent)]" /> : null}
                </button>
              );
            })}
          </div>

          <div className="my-1.5 border-t border-border" role="separator" />
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-1 text-xs text-foreground/70">
            <Link className="hover:text-foreground hover:underline" href="/docs" onClick={() => close()}>{t("sidebar.docs")}</Link>
            <Link className="hover:text-foreground hover:underline" href="/terms" onClick={() => close()}>{t("sidebar.terms")}</Link>
            <Link className="hover:text-foreground hover:underline" href="/privacy" onClick={() => close()}>{t("sidebar.privacy")}</Link>
          </div>
          <button
            className={cn(itemClass, "text-[var(--destructive)] hover:text-[var(--destructive)] focus-visible:text-[var(--destructive)]")}
            onClick={() => {
              close();
              onLogout();
            }}
            role="menuitem"
            type="button"
          >
            <LogOut aria-hidden="true" className="h-4 w-4" />
            {t("sidebar.logout")}
          </button>
        </div>
      ) : null}

      <button
        aria-controls={open ? menuId : undefined}
        aria-expanded={open}
        aria-haspopup="menu"
        className={cn(
          "flex min-h-11 w-full items-center gap-2 rounded-[var(--radius-control)] border border-border px-3 py-2 text-sm text-foreground transition-colors hover:bg-background",
          "[@media(max-height:560px)]:min-h-9 [@media(max-height:560px)]:py-1",
          open && "bg-background",
        )}
        onClick={() => setOpen((current) => !current)}
        ref={triggerRef}
        type="button"
      >
        <MoreHorizontal aria-hidden="true" className="h-4 w-4 shrink-0" />
        <span className="min-w-0 flex-1 truncate text-left">
          <span className="block truncate">{t("sidebar.more")}</span>
          <span className="block truncate text-xs text-foreground/70">{userLabel}</span>
        </span>
        <ChevronUp aria-hidden="true" className={cn("h-4 w-4 shrink-0 transition-transform", !open && "rotate-180")} />
      </button>
    </div>
  );
}
