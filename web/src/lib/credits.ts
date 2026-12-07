// Mirrors the Telegram Stars top-up rules in internal/application/stars.go.
export const STARS_PER_USD = 85;
export const TOP_UP_PRESETS_USD = [2, 5, 10, 20] as const;
export const MIN_TOP_UP_USD = 2;
export const MAX_TOP_UP_USD = 100;
export const FRAGMENT_STARS_URL = "https://fragment.com/stars";
export const BUY_CREDITS_START_PAYLOAD = "buy_credits";

export function starsForUsd(usd: number) {
  return Math.ceil(usd * STARS_PER_USD - 1e-9);
}
