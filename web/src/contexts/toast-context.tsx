"use client";

import { createContext, useCallback, useContext, useMemo, useState } from "react";
import { X } from "lucide-react";
import { useT } from "@/contexts/i18n-context";
import { createId, cn } from "@/lib/utils";

type ToastTone = "success" | "error" | "info";

export type ToastAction = {
  label: string;
  onClick: () => void;
};

export type ToastOptions = {
  actions?: ToastAction[];
  durationMs?: number;
};

type ToastItem = {
  id: string;
  message: string;
  tone: ToastTone;
  actions: ToastAction[];
};

type ToastContextValue = {
  notify: (message: string, tone?: ToastTone, options?: ToastOptions) => void;
};

const ToastContext = createContext<ToastContextValue | undefined>(undefined);

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const t = useT();
  const [toasts, setToasts] = useState<ToastItem[]>([]);

  const dismiss = useCallback((id: string) => {
    setToasts((current) => current.filter((toast) => toast.id !== id));
  }, []);

  const notify = useCallback((message: string, tone: ToastTone = "info", options?: ToastOptions) => {
    const id = createId("toast");
    const actions = options?.actions ?? [];
    setToasts((current) => [...current, { id, message, tone, actions }]);
    window.setTimeout(() => dismiss(id), options?.durationMs ?? (actions.length > 0 ? 8000 : 4000));
  }, [dismiss]);

  const value = useMemo(() => ({ notify }), [notify]);

  return (
    <ToastContext.Provider value={value}>
      {children}
      <div
        aria-live="polite"
        className="pointer-events-none fixed left-4 right-4 top-[max(1rem,env(safe-area-inset-top))] z-[80] flex flex-col gap-3 sm:left-auto sm:w-full sm:max-w-sm"
      >
        {toasts.map((toast) => (
          <div
            key={toast.id}
            className={cn(
              "pointer-events-auto rounded-[var(--radius)] border px-4 py-3 text-sm shadow-lg",
              toast.tone === "error" && "border-[var(--destructive)] bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))]",
              toast.tone === "success" && "border-[var(--accent)] bg-[color-mix(in_srgb,var(--accent)_12%,var(--bg))]",
              toast.tone === "info" && "border-border bg-sidebar",
            )}
            role={toast.tone === "error" ? "alert" : "status"}
          >
            <div className="flex items-start justify-between gap-3">
              <p className="text-foreground">{toast.message}</p>
              <button
                aria-label={t("toast.dismiss")}
                className="text-foreground/70 transition-colors hover:text-foreground"
                onClick={() => dismiss(toast.id)}
                type="button"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            {toast.actions.length > 0 ? (
              <div className="mt-2 flex flex-wrap gap-2">
                {toast.actions.map((action) => (
                  <button
                    key={action.label}
                    className="min-h-9 rounded-[var(--radius-control)] border border-border bg-background px-3 py-1.5 text-xs font-medium text-foreground transition-colors hover:border-[var(--accent)]"
                    onClick={() => {
                      action.onClick();
                      dismiss(toast.id);
                    }}
                    type="button"
                  >
                    {action.label}
                  </button>
                ))}
              </div>
            ) : null}
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast() {
  const context = useContext(ToastContext);
  if (!context) {
    throw new Error("useToast must be used within ToastProvider");
  }

  return context;
}
