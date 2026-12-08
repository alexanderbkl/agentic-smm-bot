import type { Metadata } from "next";
import { PixelHero } from "@/components/pixel-hero/pixel-hero";
import { FAQ, FEATURES, PRICES } from "@/components/pixel-hero/content";
import "@/components/pixel-hero/pixel-hero.css";

const SITE_URL = "https://autosmm.app";

export const metadata: Metadata = {
  title: "Agentic SMM — AI Social Media Manager & Auto-Poster",
  description:
    "AI social media manager in Telegram and on the web. Generate ideas, images and video, cut long videos into captioned vertical shorts, then schedule to Instagram, TikTok and LinkedIn. From $2.",
  alternates: { canonical: SITE_URL },
  openGraph: {
    type: "website",
    url: SITE_URL,
    siteName: "Agentic SMM",
    title: "Agentic SMM — AI Social Media Manager & Auto-Poster",
    description:
      "Generate ideas, images and video, cut long recordings into captioned shorts, then schedule to Instagram, TikTok and LinkedIn. From $2.",
  },
  twitter: {
    card: "summary_large_image",
    title: "Agentic SMM — AI Social Media Manager",
    description:
      "AI post ideas, images, video and captioned shorts, published to Instagram, TikTok and LinkedIn.",
  },
  robots: { index: true, follow: true },
};

// Both graphs are generated from the same arrays the page renders, so the
// structured data cannot describe something the visitor does not see — Google
// treats a FAQPage whose questions are missing from the DOM as bad markup.
const jsonLd = {
  "@context": "https://schema.org",
  "@graph": [
    {
      "@type": "SoftwareApplication",
      name: "Agentic SMM",
      applicationCategory: "BusinessApplication",
      operatingSystem: "Web, Telegram",
      url: SITE_URL,
      description:
        "AI social media manager that generates post ideas, images and videos, turns long recordings into captioned vertical shorts, and publishes or schedules everything to Instagram, TikTok and LinkedIn.",
      featureList: FEATURES.map((f) => f.title),
      offers: PRICES.map((p) => ({
        "@type": "Offer",
        price: String(p.usd),
        priceCurrency: "USD",
        name: p.usd === PRICES[0].usd ? "Minimum credit top-up" : "Credit top-up",
      })),
    },
    {
      "@type": "FAQPage",
      mainEntity: FAQ.map((item) => ({
        "@type": "Question",
        name: item.q,
        acceptedAnswer: { "@type": "Answer", text: item.a },
      })),
    },
  ],
};

export default function HomePage() {
  return (
    <>
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd) }} />
      <PixelHero />
    </>
  );
}
