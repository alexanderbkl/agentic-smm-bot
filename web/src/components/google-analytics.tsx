import { GoogleAnalytics as ThirdPartyGoogleAnalytics } from "@next/third-parties/google";

const GA_MEASUREMENT_ID = process.env.NEXT_PUBLIC_GA_MEASUREMENT_ID;

/**
 * Loads Google Analytics 4 (gtag.js) for the whole app via the root layout.
 * Renders nothing when NEXT_PUBLIC_GA_MEASUREMENT_ID is unset, so analytics
 * stays opt-in and the script is omitted from the bundle unless configured.
 */
export function GoogleAnalytics() {
  if (!GA_MEASUREMENT_ID) return null;
  return <ThirdPartyGoogleAnalytics gaId={GA_MEASUREMENT_ID} />;
}
