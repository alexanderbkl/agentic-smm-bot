import type { Metadata } from "next";
import { PixelHero } from "@/components/pixel-hero/pixel-hero";
import "@/components/pixel-hero/pixel-hero.css";

// A design exploration, not a product page: reachable by URL, never indexed.
export const metadata: Metadata = {
  title: "Design test — pixel hero",
  description: "Visual exploration of a pixel-field hero for autosmm.app.",
  robots: { index: false, follow: false, nocache: true },
};

export default function ImpactDesignTestPage() {
  return <PixelHero />;
}
