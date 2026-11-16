import type { Metadata } from "next";
import Link from "next/link";
import { Check } from "lucide-react";
import { FinalCta, Faq, MarketingPage, type FaqItem } from "@/components/marketing-page";

const SITE_URL = "https://autosmm.app";
const PAGE_URL = `${SITE_URL}/image-to-video`;

export const metadata: Metadata = {
  title: "AI Image to Video for Reels & TikTok",
  description:
    "Turn a still image into a 720p video clip for Reels and TikTok with AI. Describe the motion, get a 5–30 second clip in Telegram or the web app.",
  alternates: { canonical: PAGE_URL },
  openGraph: {
    type: "article",
    url: PAGE_URL,
    siteName: "Agentic SMM",
    title: "AI Image to Video for Reels & TikTok",
    description: "Animate a still image into a 720p clip in Telegram or the web app. 5–30 seconds, pay per generation.",
  },
  twitter: {
    card: "summary_large_image",
    title: "AI Image to Video for Reels & TikTok",
    description: "Animate a still image into a 720p clip. 5–30 seconds, pay per generation.",
  },
};

const FAQ: FaqItem[] = [
  {
    q: "How long can the generated clips be?",
    a: "Between 5 and 30 seconds, in 5-second steps. Longer requests are generated in chunks and stitched together.",
  },
  {
    q: "What resolution do I get?",
    a: "720p by default. The framing follows the source image, so start from a crop that already looks right in the feed.",
  },
  {
    q: "Do I have to write a prompt?",
    a: "Yes, but short is fine. A line like “slow push-in, steam rising, shallow depth of field” is enough — it describes the camera move and the motion you want.",
  },
  {
    q: "Can I use my own image, not an AI one?",
    a: "Yes. Upload a photo you already have, or generate an image first and animate that. Both paths work in the bot and in the web app.",
  },
  {
    q: "Where can I use the clip?",
    a: "It is a standard video file, so it works anywhere. The common use is Reels, TikTok and YouTube Shorts, plus paid social placements.",
  },
  {
    q: "How is it billed?",
    a: "Per generation, at cost, from your credit balance. There is no subscription, and new accounts start with $1 of free credit.",
  },
];

const HOW = [
  {
    title: "Start from a still",
    body: "Upload a photo, or generate one in the same flow. A clean subject and a simple background animate best.",
  },
  {
    title: "Describe the motion",
    body: "One line about the camera move and what should move — push-in, pan, steam, hair, fabric, water.",
  },
  {
    title: "Get a 720p clip",
    body: "The job runs in the background. When it finishes you get a downloadable video file, sized for vertical feeds.",
  },
];

const jsonLd = {
  "@context": "https://schema.org",
  "@graph": [
    {
      "@type": "HowTo",
      name: "How to turn an image into a video clip with AI",
      description: "Animate a still image into a short vertical video clip for Reels and TikTok.",
      step: HOW.map((s, i) => ({
        "@type": "HowToStep",
        position: i + 1,
        name: s.title,
        text: s.body,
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
    {
      "@type": "BreadcrumbList",
      itemListElement: [
        { "@type": "ListItem", position: 1, name: "Agentic SMM", item: SITE_URL },
        { "@type": "ListItem", position: 2, name: "AI image to video", item: PAGE_URL },
      ],
    },
  ],
};

export default function ImageToVideoPage() {
  return (
    <MarketingPage>
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd) }} />

      <p className="text-xs uppercase tracking-[0.2em] text-foreground/55">Image to video</p>
      <h1 className="mt-3 text-3xl font-semibold leading-tight tracking-tight sm:text-4xl">
        AI image to video for Reels, Shorts and TikTok
      </h1>
      <p className="mt-4 text-base text-foreground/75">
        A still image is a scroll-past. A two-second moving clip is not. Give Agentic SMM one image
        and one sentence of motion, and it returns a 720p video you can post today — from Telegram
        or from the web Video Studio.
      </p>

      <ul className="mt-6 space-y-2 text-sm text-foreground/80">
        {[
          "5 to 30 second clips, in 5-second steps",
          "720p output, framed from your source image",
          "Works from the Telegram bot or the web app",
          "Billed per generation from credit — no subscription",
        ].map((item) => (
          <li className="flex items-start gap-2" key={item}>
            <Check className="mt-0.5 h-4 w-4 shrink-0 text-[var(--accent)]" />
            {item}
          </li>
        ))}
      </ul>

      <h2 className="mt-12 text-2xl font-semibold">How it works</h2>
      <ol className="mt-6 space-y-4">
        {HOW.map((step, i) => (
          <li className="rounded-[var(--radius)] border border-border bg-sidebar p-5" key={step.title}>
            <span className="inline-flex h-7 w-7 items-center justify-center rounded-full bg-[var(--accent)] text-sm font-semibold text-white">
              {i + 1}
            </span>
            <h3 className="mt-3 font-semibold">{step.title}</h3>
            <p className="mt-1.5 text-sm text-foreground/70">{step.body}</p>
          </li>
        ))}
      </ol>

      <h2 className="mt-12 text-2xl font-semibold">What makes a clip worth posting</h2>
      <div className="mt-4 space-y-4 text-sm text-foreground/75">
        <p>
          The model animates what it can see, so the source frame decides most of the result. A
          product on a plain surface, a face with clear light, or a landscape with depth all move
          well. Busy collages and text-heavy graphics usually turn to mush.
        </p>
        <p>
          Keep the prompt about motion, not about style. The style is already in the image; asking
          for “cinematic” again tends to oversharpen it. “Slow push-in” beats “make it amazing”.
        </p>
        <p>
          If the first take drifts, shorten the duration. A clean 5-second loop is more useful than
          a 20-second clip that warps halfway through.
        </p>
      </div>

      <h2 className="mt-12 text-2xl font-semibold">Where the clip goes next</h2>
      <p className="mt-3 text-sm text-foreground/75">
        Finished clips drop into the same calendar as your images and text posts, so you can
        schedule them to Instagram, TikTok and LinkedIn rather than downloading and re-uploading by
        hand. See{" "}
        <Link className="text-[var(--accent)] hover:underline" href="/">
          the full pipeline
        </Link>{" "}
        or read the{" "}
        <Link className="text-[var(--accent)] hover:underline" href="/docs/endpoints/videos">
          media API docs
        </Link>
        .
      </p>

      <h2 className="mt-12 text-2xl font-semibold">Questions</h2>
      <Faq items={FAQ} />

      <FinalCta
        title="Animate the image you already have"
        body="Open the bot, press Start, and you get $1 of credit — enough to try a generation before you pay anything."
      />
    </MarketingPage>
  );
}
