---
name: frontend-responsive-design-ux
description: "Apply the Content Console's responsive layout, theme and UX conventions: mobile drawer vs docked sidebar at md/768px, light/dark/system theme with CSS variables, accessible controls (aria-label, keyboard, focus-visible, 44px touch targets), and loading/empty/error states. Use when building or reviewing responsive layouts, mobile behaviour, accessibility, dark-mode colours or general UX polish in web/src."
---

# Responsive design & UX

The web UI is a dark-first "Content Console" (`web/src/components/app-shell.tsx` and
`sidebar.tsx`). Match its existing patterns instead of inventing a new design language.

## Responsive contract

- `md` (768 px) is the single breakpoint that switches layouts:
  `useMediaQuery("(min-width: 768px)")` in `app-shell.tsx`.
- **Phone:** the sidebar is an overlay drawer (`drawerOpen`) that closes on route change
  (`usePathname`), on `Escape`, and locks `document.body.style.overflow` while open.
- **Desktop:** the sidebar is docked; `collapsed` persists as `"1"`/`"0"` in
  `localStorage["smm.sidebar.collapsed"]` (`COLLAPSED_KEY`).
- Tables and cards: hide secondary columns with `hidden sm:table-cell` / `md:block` rather than
  shrinking text below `text-sm`.
- Scroll panes need `min-h-0` on the flex parent plus `overflow-y-auto overscroll-contain`.

## Theme

- `ThemeProvider` (`web/src/contexts/theme-context.tsx`) supports `light | dark | system`
  (`web/src/lib/theme.ts`); `THEME_INIT_SCRIPT` in `app/layout.tsx` applies the stored theme
  before first paint to avoid a flash.
- Style with tokens only: `bg-background`, `text-foreground`, `text-foreground/60`,
  `border-border`, `bg-[var(--accent)]`, `hover:bg-[var(--accent-hover)]`,
  `rounded-[var(--radius-control)]`. Never hardcode hex colours.

## Accessibility

- Icon-only buttons need `aria-label` (and `title` where useful); decorative icons get
  `aria-hidden="true"`.
- Landmarks: `nav` with `aria-label={t("sidebar.navigation")}`, sections keyed with
  `aria-labelledby`, headings in order.
- Overlays: `role="dialog"` + `aria-modal="true"`, focus the first control, restore focus on
  close, close on `Escape` (see `confirm-modal.tsx`).
- Touch targets at least 44 px: `h-11 w-11` for icon buttons, `min-h-10` for rows.
- Keep a visible `focus-visible` ring; never remove the outline without a replacement.
- Motion stays at `transition-colors` / `transition-transform`; respect `prefers-reduced-motion`.

## Required states

Every async view renders **loading**, **empty** (`EmptyState`), and **error + retry**.
Mutations confirm with a toast (`useToast().notify(message, "success" | "error")`) — no
`alert()` / `confirm()`, no silent failures.

## Review checklist

- [ ] 375 px, 768 px and 1280 px wide
- [ ] Light and dark themes
- [ ] Keyboard-only: Tab order, Enter/Space, Escape
- [ ] Screen-reader names on every control
- [ ] No horizontal overflow, no clipped text (`truncate` + `min-w-0`)
- [ ] `cd web && npm run lint && npm run build`
