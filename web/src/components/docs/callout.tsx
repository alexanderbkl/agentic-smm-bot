import { AlertTriangle, Info, ShieldAlert } from "lucide-react";

const STYLES = {
  info: { icon: Info, className: "border-sky-500/40 bg-sky-500/5", iconClass: "text-sky-600 dark:text-sky-400", label: "Note" },
  warn: { icon: AlertTriangle, className: "border-amber-500/50 bg-amber-500/5", iconClass: "text-amber-600 dark:text-amber-400", label: "Warning" },
  danger: { icon: ShieldAlert, className: "border-red-500/50 bg-red-500/5", iconClass: "text-red-600 dark:text-red-400", label: "Security" },
} as const;

export type CalloutType = keyof typeof STYLES;

/** Highlighted aside for notes and security warnings in MDX docs. */
export function Callout({ type = "info", title, children }: { type?: CalloutType; title?: string; children: React.ReactNode }) {
  const style = STYLES[type] ?? STYLES.info;
  const Icon = style.icon;
  return (
    <aside className={`my-6 flex gap-3 rounded-[var(--radius)] border px-4 py-3 ${style.className}`} role={type === "info" ? "note" : "alert"}>
      <Icon aria-hidden className={`mt-1 h-4 w-4 shrink-0 ${style.iconClass}`} />
      <div className="min-w-0 text-sm leading-6 [&>p]:my-0 [&>p+p]:mt-2">
        <p className="font-semibold text-foreground">{title ?? style.label}</p>
        {children}
      </div>
    </aside>
  );
}
