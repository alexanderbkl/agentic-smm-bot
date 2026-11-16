// Thin wrapper around gtag so the app can emit conversion events without
// importing GA types everywhere. No-ops when GA is not configured or during
// server rendering.
export type AnalyticsParams = Record<string, string | number | boolean | undefined>;

export function trackEvent(name: string, params?: AnalyticsParams) {
  if (typeof window === "undefined") {
    return;
  }
  const gtag = (window as unknown as { gtag?: (...args: unknown[]) => void }).gtag;
  if (typeof gtag !== "function") {
    return;
  }
  gtag("event", name, params ?? {});
}

const PENDING_CHECKOUT_KEY = "autosmm.pendingCheckoutUsd";

// Remember the amount the buyer is about to pay so the success page can
// report a purchase value.
export function rememberPendingCheckout(usd: number) {
  if (typeof window === "undefined") return;
  try {
    window.sessionStorage.setItem(PENDING_CHECKOUT_KEY, String(usd));
  } catch {
    // sessionStorage can be unavailable in private modes; analytics is optional.
  }
}

export function takePendingCheckout(): number | null {
  if (typeof window === "undefined") return null;
  try {
    const raw = window.sessionStorage.getItem(PENDING_CHECKOUT_KEY);
    window.sessionStorage.removeItem(PENDING_CHECKOUT_KEY);
    if (!raw) return null;
    const value = Number(raw);
    return Number.isFinite(value) ? value : null;
  } catch {
    return null;
  }
}
