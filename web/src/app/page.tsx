import type { Metadata } from "next";
import Link from "next/link";
import { ArrowRight, CalendarClock, Captions, Check, ImageIcon, Layers, Scissors, Sparkles, TrendingUp, Video, Wand2 } from "lucide-react";
import { BotCta } from "@/components/bot-cta";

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

const FEATURES = [
  {
    icon: Sparkles,
    title: "AI post ideas that fit the brand",
    body: "Describe a client once. The agent writes on-brand ideas, captions and hashtags for every platform.",
  },
  {
    icon: ImageIcon,
    title: "AI images in seconds",
    body: "Turn a headline into a scroll-stopping visual, then edit, regenerate or keep the versions you like.",
  },
  {
    icon: Video,
    title: "Image to video for Reels and TikTok",
    body: "Animate a generated image into a short vertical clip ready for Reels, Shorts and TikTok.",
  },
  {
    icon: Scissors,
    title: "Long video to captioned shorts",
    body: "Upload a podcast, webinar or stream and get up to five 9:16 shorts with captions burned in and a title on the opening frames — no editing.",
  },
  {
    icon: Captions,
    title: "Subtitles in four languages",
    body: "Every recording is transcribed and translated into English, Spanish, Russian and German, with SRT and WebVTT for each.",
  },
  {
    icon: CalendarClock,
    title: "Schedule a month of posts in one click",
    body: "Generate 10–15 posts with images and auto-schedule them days apart in each client's timezone.",
  },
  {
    icon: TrendingUp,
    title: "Newsjack the trend",
    body: "Paste a trending link or headline and get on-brand posts built around it before the moment passes.",
  },
  {
    icon: Layers,
    title: "Auto-posting to Instagram, TikTok and LinkedIn",
    body: "Publish now or schedule, with platform-specific captions for each network.",
  },
];

const STEPS = [
  { title: "Sign in with Telegram", body: "One tap — no new password. The same account works in the bot and the web app." },
  { title: "Add a brand", body: "Give the agent the client's voice, audience and platforms. Everything else is generated for that brand." },
  { title: "Generate, then publish", body: "Ideas, images and videos become drafts. Publish now or schedule for the best time." },
];

const FAQ = [
  {
    q: "Do I need a Telegram account?",
    a: "The bot runs in Telegram, but the web app also supports Telegram Login. Card checkout works without installing anything.",
  },
  {
    q: "How does pricing work?",
    a: "Credit-based. Top up from $2 by card or with Telegram Stars — $2, $5, $10 or $20 in one tap. Each AI action charges its actual cost, so you pay for what you use, and Video Studio is one cent per minute of source video.",
  },
  {
    q: "Which platforms can it publish to?",
    a: "Instagram, TikTok and LinkedIn. You connect each account once; the app refreshes tokens automatically.",
  },
  {
    q: "Is there an API?",
    a: "Yes. Every web action is available over a documented REST API with personal API tokens, plus an OpenAPI 3.1 spec and LLM-friendly docs.",
  },
  {
    q: "Can I use it for client work?",
    a: "Yes. Each client is a separate brand with its own voice, platforms and content calendar — built for freelancers and small agencies.",
  },
  {
    q: "Can I schedule a whole month of posts at once?",
    a: "Yes. One click generates 10–15 posts with images and schedules them days apart in the client's timezone. You can edit or move any slot before it goes out.",
  },
  {
    q: "Can I turn a long video into shorts?",
    a: "Yes — that is Video Studio. Upload an MP4, MOV, WEBM or MKV and it transcribes the recording, picks the moments that stand on their own, and cuts up to five vertical 9:16 clips with captions burned in and a title on the opening frames. You choose the length and count, or leave it on auto.",
  },
  {
    q: "What languages are the captions in?",
    a: "The spoken language is detected and the transcript is translated into English, Spanish, Russian and German. Every project gives you SRT and WebVTT per language, and any short can be re-rendered with another language burned in.",
  },
  {
    q: "What happens to my card details?",
    a: "Card payments are handled by Stripe Checkout. Card data never touches our servers.",
  },
];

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
      offers: [
        { "@type": "Offer", price: "2", priceCurrency: "USD", name: "Minimum credit top-up" },
        { "@type": "Offer", price: "5", priceCurrency: "USD", name: "Credit top-up" },
        { "@type": "Offer", price: "10", priceCurrency: "USD", name: "Credit top-up" },
        { "@type": "Offer", price: "20", priceCurrency: "USD", name: "Credit top-up" },
      ],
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

export default function LandingPage() {
  return (
    <div className="min-h-dvh bg-background text-foreground">
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd) }} />

      <header className="sticky top-0 z-20 border-b border-border bg-background/85 backdrop-blur">
        <div className="mx-auto flex max-w-6xl items-center justify-between gap-4 px-4 py-3 sm:px-6">
          <Link className="flex items-center gap-2 font-semibold" href="/">
            <Wand2 className="h-5 w-5 text-[var(--accent)]" />
            Agentic SMM
          </Link>
          <nav className="hidden items-center gap-6 text-sm text-foreground/70 md:flex">
            <a className="hover:text-foreground" href="#features">Features</a>
            <a className="hover:text-foreground" href="#how">How it works</a>
            <a className="hover:text-foreground" href="#pricing">Pricing</a>
            <Link className="hover:text-foreground" href="/docs">Docs</Link>
          </nav>
          <div className="flex items-center gap-2">
            <Link className="hidden text-sm text-foreground/70 hover:text-foreground sm:block" href="/login">Sign in</Link>
            <BotCta
              className="inline-flex min-h-9 items-center gap-1 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-1.5 text-sm font-medium text-white hover:bg-[var(--accent-hover)]"
              placement="header"
            >
              Start free <ArrowRight className="h-4 w-4" />
            </BotCta>
          </div>
        </div>
      </header>

      <main>
        <section className="mx-auto max-w-6xl px-4 pb-16 pt-14 sm:px-6 sm:pt-20">
          <div className="max-w-3xl">
            <p className="inline-flex items-center gap-2 rounded-full border border-border bg-sidebar px-3 py-1 text-xs text-foreground/70">
              <Sparkles className="h-3.5 w-3.5 text-[var(--accent)]" />
              AI social media manager · Telegram bot + web app
            </p>
            <h1 className="mt-5 text-4xl font-semibold leading-tight tracking-tight sm:text-5xl">
              Your AI social media manager, from idea to published post.
            </h1>
            <p className="mt-5 max-w-2xl text-base text-foreground/75 sm:text-lg">
              Generate ideas, images and video for every brand, cut a long recording into captioned
              vertical shorts, then publish or schedule to Instagram, TikTok and LinkedIn — from one
              Telegram bot and web app.
            </p>
            <ul className="mt-6 space-y-2 text-sm text-foreground/80">
              {[
                "Ideas, captions, images and short videos in one flow",
                "Long videos in, captioned 9:16 shorts out — no editing",
                "Multi-brand: a separate voice and calendar per client",
                "Publish now or schedule a month of posts in minutes",
              ].map((item) => (
                <li className="flex items-start gap-2" key={item}>
                  <Check className="mt-0.5 h-4 w-4 shrink-0 text-[var(--accent)]" />
                  {item}
                </li>
              ))}
            </ul>
            <div className="mt-8 flex flex-wrap items-center gap-3">
              <BotCta
                className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-5 py-2.5 text-sm font-medium text-white hover:bg-[var(--accent-hover)]"
                placement="hero"
              >
                Start free <ArrowRight className="h-4 w-4" />
              </BotCta>
              <a
                className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-5 py-2.5 text-sm text-foreground hover:bg-sidebar"
                href="/login"
              >
                I already have an account
              </a>
            </div>
            <p className="mt-3 text-xs text-foreground/55">
              $1 of free credit on signup — enough to try a full generation. No card required.
            </p>
          </div>
        </section>

        <section className="border-y border-border bg-sidebar/40" id="features">
          <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6">
            <h2 className="text-2xl font-semibold sm:text-3xl">Everything from idea to published post</h2>
            <p className="mt-2 max-w-2xl text-sm text-foreground/70">
              Eight tools that replace the tabs you keep open all day — an AI social media post
              generator, a video studio and a publishing calendar built in.
            </p>
            <div className="mt-8 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {FEATURES.map((f) => (
                <div className="rounded-[var(--radius)] border border-border bg-background p-5" key={f.title}>
                  <f.icon className="h-5 w-5 text-[var(--accent)]" />
                  <h3 className="mt-3 font-semibold">{f.title}</h3>
                  <p className="mt-1.5 text-sm text-foreground/70">{f.body}</p>
                </div>
              ))}
            </div>
          </div>
        </section>

        <section className="mx-auto max-w-6xl px-4 py-16 sm:px-6" id="how">
          <h2 className="text-2xl font-semibold sm:text-3xl">Three steps to a full calendar</h2>
          <ol className="mt-8 grid gap-4 sm:grid-cols-3">
            {STEPS.map((s, i) => (
              <li className="rounded-[var(--radius)] border border-border bg-sidebar p-5" key={s.title}>
                <span className="inline-flex h-8 w-8 items-center justify-center rounded-full bg-[var(--accent)] text-sm font-semibold text-white">
                  {i + 1}
                </span>
                <h3 className="mt-3 font-semibold">{s.title}</h3>
                <p className="mt-1.5 text-sm text-foreground/70">{s.body}</p>
              </li>
            ))}
          </ol>
        </section>

        <section className="mx-auto max-w-6xl px-4 py-14 sm:px-6">
          <div className="grid gap-4 sm:grid-cols-3">
            <Link
              className="group rounded-[var(--radius)] border border-border bg-sidebar p-6 transition-colors hover:border-[var(--accent)]"
              href="/video-to-shorts"
            >
              <h2 className="text-lg font-semibold">Long video to captioned shorts</h2>
              <p className="mt-2 text-sm text-foreground/70">
                How an hour of footage becomes five vertical clips, how the moments are chosen, and
                why the length you pick decides whether TikTok pays. Read the guide →
              </p>
            </Link>
            <Link
              className="group rounded-[var(--radius)] border border-border bg-sidebar p-6 transition-colors hover:border-[var(--accent)]"
              href="/image-to-video"
            >
              <h2 className="text-lg font-semibold">AI image to video for Reels and TikTok</h2>
              <p className="mt-2 text-sm text-foreground/70">
                How a still becomes a 720p clip, what animates well, and what to write in the motion
                prompt. Read the guide →
              </p>
            </Link>
            <Link
              className="group rounded-[var(--radius)] border border-border bg-sidebar p-6 transition-colors hover:border-[var(--accent)]"
              href="/roast-my-post"
            >
              <h2 className="text-lg font-semibold">Roast my post before the audience does</h2>
              <p className="mt-2 text-sm text-foreground/70">
                An AI second opinion on your draft, from your audience&apos;s point of view. What it
                catches and what it cannot predict. Read the guide →
              </p>
            </Link>
          </div>
        </section>

        <section className="border-y border-border bg-sidebar/40">
          <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6">
            <h2 className="text-2xl font-semibold sm:text-3xl">Built for people who post for a living</h2>
            <p className="mt-2 max-w-2xl text-sm text-foreground/70">
              One AI social media manager for solo creators, freelancers and small agencies.
            </p>
            <div className="mt-8 grid gap-4 sm:grid-cols-3">
              {[
                { title: "Solo creators", body: "Keep a consistent calendar without hiring a writer or a designer." },
                { title: "Freelancers", body: "Deliver more posts per client per month with the same hours." },
                { title: "Small agencies", body: "Separate brand, voice and calendar for every client in one place." },
              ].map((a) => (
                <div className="rounded-[var(--radius)] border border-border bg-background p-5" key={a.title}>
                  <h3 className="font-semibold">{a.title}</h3>
                  <p className="mt-1.5 text-sm text-foreground/70">{a.body}</p>
                </div>
              ))}
            </div>
          </div>
        </section>

        <section className="border-y border-border bg-sidebar/40" id="pricing">
          <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6">
            <h2 className="text-2xl font-semibold sm:text-3xl">Pay for what you generate</h2>
            <p className="mt-2 max-w-2xl text-sm text-foreground/70">
              No subscription. Top up credit by card or with Telegram Stars from $2; each AI action
              charges its actual cost.
            </p>
            <div className="mt-8 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              {[2, 5, 10, 20].map((usd) => (
                <div className="rounded-[var(--radius)] border border-border bg-background p-5" key={usd}>
                  <p className="text-3xl font-semibold">${usd}</p>
                  <p className="mt-1 text-sm text-foreground/70">
                    {usd === 2 ? "smallest top-up" : "generation credit"}
                  </p>
                  <ul className="mt-4 space-y-1.5 text-sm text-foreground/75">
                    <li className="flex gap-2"><Check className="mt-0.5 h-4 w-4 shrink-0 text-[var(--accent)]" />Ideas, captions and images</li>
                    <li className="flex gap-2"><Check className="mt-0.5 h-4 w-4 shrink-0 text-[var(--accent)]" />Publishing to 3 platforms</li>
                    <li className="flex gap-2"><Check className="mt-0.5 h-4 w-4 shrink-0 text-[var(--accent)]" />Unlimited brands</li>
                  </ul>
                  <BotCta
                    className="mt-5 inline-flex min-h-10 w-full items-center justify-center rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white hover:bg-[var(--accent-hover)]"
                    placement={`pricing_${usd}`}
                  >
                    Get ${usd} credit
                  </BotCta>
                </div>
              ))}
            </div>
            <p className="mt-4 text-xs text-foreground/55">
              Card payments are processed by Stripe. Credit never expires. Prices in USD. Video
              Studio is billed at one cent per minute of source video.
            </p>
          </div>
        </section>

        <section className="mx-auto max-w-3xl px-4 py-16 sm:px-6" id="faq">
          <h2 className="text-2xl font-semibold sm:text-3xl">Questions</h2>
          <div className="mt-6 divide-y divide-border rounded-[var(--radius)] border border-border">
            {FAQ.map((item) => (
              <details className="group p-5" key={item.q}>
                <summary className="cursor-pointer list-none font-medium marker:hidden">
                  {item.q}
                  <span className="float-right text-[var(--accent)] transition-transform group-open:rotate-45">+</span>
                </summary>
                <p className="mt-2 text-sm text-foreground/70">{item.a}</p>
              </details>
            ))}
          </div>
        </section>

        <section className="mx-auto max-w-6xl px-4 pb-20 sm:px-6">
          <div className="rounded-[var(--radius)] border border-border bg-sidebar p-8 text-center sm:p-12">
            <h2 className="text-2xl font-semibold sm:text-3xl">Stop staring at a blank page</h2>
            <p className="mx-auto mt-2 max-w-xl text-sm text-foreground/70">
              Open the bot, press Start, and you get $1 of credit to generate your first month of
              content.
            </p>
            <div className="mt-6 flex flex-wrap justify-center gap-3">
              <BotCta
                className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-5 py-2.5 text-sm font-medium text-white hover:bg-[var(--accent-hover)]"
                placement="final"
              >
                Start free <ArrowRight className="h-4 w-4" />
              </BotCta>
              <Link
                className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] border border-border px-5 py-2.5 text-sm text-foreground hover:bg-background"
                href="/docs"
              >
                Read the docs
              </Link>
            </div>
          </div>
        </section>
      </main>

      <footer className="border-t border-border">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 py-6 text-sm text-foreground/60 sm:px-6">
          <p>© {new Date().getFullYear()} Agentic SMM</p>
          <nav className="flex flex-wrap gap-4">
            <Link className="hover:text-foreground" href="/docs">Docs</Link>
            <Link className="hover:text-foreground" href="/terms">Terms</Link>
            <Link className="hover:text-foreground" href="/privacy">Privacy</Link>
            <Link className="hover:text-foreground" href="/login">Sign in</Link>
          </nav>
        </div>
      </footer>
    </div>
  );
}
