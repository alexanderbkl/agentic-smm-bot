import type { Metadata } from "next";
import Link from "next/link";
import { Check } from "lucide-react";
import { FinalCta, Faq, MarketingPage, type FaqItem } from "@/components/marketing-page";

const SITE_URL = "https://autosmm.app";
const PAGE_URL = `${SITE_URL}/roast-my-post`;

export const metadata: Metadata = {
  title: "Roast My Social Media Post — AI Critique",
  description:
    "Paste a draft or upload the image and an AI critiques it from your audience's point of view. Honest feedback in seconds, starting with $1 of free credit.",
  alternates: { canonical: PAGE_URL },
  openGraph: {
    type: "article",
    url: PAGE_URL,
    siteName: "Agentic SMM",
    title: "Roast My Social Media Post — AI Draft Critique",
    description: "An AI reads your draft the way your audience would, then tells you what does not land.",
  },
  twitter: {
    card: "summary_large_image",
    title: "Roast My Social Media Post — AI Draft Critique",
    description: "An AI reads your draft the way your audience would, then tells you what does not land.",
  },
};

const FAQ: FaqItem[] = [
  {
    q: "What exactly do I send?",
    a: "The draft text, or the image with the caption in the photo caption, or both. You can also pick which brand's audience should judge it, so the critique is aimed at the right people.",
  },
  {
    q: "What comes back?",
    a: "A written critique: what the audience will scroll past, which line is doing the work, what reads as generic, and what to change before publishing. It is saved with your other content sessions so you can compare drafts.",
  },
  {
    q: "Is this a prediction of likes or reach?",
    a: "No, and be suspicious of anything that claims to be. It is a second opinion written from your audience's perspective. It catches weak hooks and hollow claims; it cannot forecast an algorithm.",
  },
  {
    q: "Will it be brutal?",
    a: "Blunt, not cruel. The point is to find the sentence that makes someone stop scrolling, which usually means naming the parts that do not.",
  },
  {
    q: "Can I roast a video script or a caption for TikTok?",
    a: "Yes. Anything you can paste or screenshot works, including a hook line and the first three seconds of a script.",
  },
  {
    q: "What does it cost?",
    a: "One credit charge per critique, billed at cost. No subscription, and new accounts start with $1 of free credit.",
  },
];

const STEPS = [
  {
    title: "Paste the draft",
    body: "Text, an image, or both — whatever you would have posted. No formatting required.",
  },
  {
    title: "Pick the audience",
    body: "Choose the brand whose audience should judge it. The critique is written from their point of view, not a generic marketer's.",
  },
  {
    title: "Fix it before publishing",
    body: "You get the weak points and the fix, in seconds, and the draft stays in your history for comparison.",
  },
];

const jsonLd = {
  "@context": "https://schema.org",
  "@graph": [
    {
      "@type": "HowTo",
      name: "How to get AI feedback on a social media post",
      step: STEPS.map((s, i) => ({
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
        { "@type": "ListItem", position: 2, name: "Roast my post", item: PAGE_URL },
      ],
    },
  ],
};

export default function RoastMyPostPage() {
  return (
    <MarketingPage>
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd) }} />

      <p className="text-xs uppercase tracking-[0.2em] text-foreground/55">Roast my draft</p>
      <h1 className="mt-3 text-3xl font-semibold leading-tight tracking-tight sm:text-4xl">
        Roast my social media post before your audience does
      </h1>
      <p className="mt-4 text-base text-foreground/75">
        You wrote it, so you cannot read it anymore. Paste the draft and an AI reads it the way your
        audience will — scrolling, half-distracted, deciding in two seconds whether to stop. Then it
        tells you which part made them keep going and which part lost them.
      </p>

      <ul className="mt-6 space-y-2 text-sm text-foreground/80">
        {[
          "Text, image, or both — no special format",
          "Judged from your brand's audience, not a generic checklist",
          "Critique saved next to your other drafts",
          "One credit charge per critique at cost",
        ].map((item) => (
          <li className="flex items-start gap-2" key={item}>
            <Check className="mt-0.5 h-4 w-4 shrink-0 text-[var(--accent)]" />
            {item}
          </li>
        ))}
      </ul>

      <h2 className="mt-12 text-2xl font-semibold">How it works</h2>
      <ol className="mt-6 space-y-4">
        {STEPS.map((step, i) => (
          <li className="rounded-[var(--radius)] border border-border bg-sidebar p-5" key={step.title}>
            <span className="inline-flex h-7 w-7 items-center justify-center rounded-full bg-[var(--accent)] text-sm font-semibold text-white">
              {i + 1}
            </span>
            <h3 className="mt-3 font-semibold">{step.title}</h3>
            <p className="mt-1.5 text-sm text-foreground/70">{step.body}</p>
          </li>
        ))}
      </ol>

      <h2 className="mt-12 text-2xl font-semibold">What it catches</h2>
      <div className="mt-4 space-y-4 text-sm text-foreground/75">
        <p>
          Most weak posts fail in the first line, not in the idea. A hook that describes the post
          (“here are 5 tips for…”) gives the reader nothing to react to. A hook that names an
          actual problem (“your captions are written for you, not for them”) buys the next sentence.
        </p>
        <p>
          The second thing it looks for is the claim you cannot back. “10x your reach” reads as an
          ad and gets discounted immediately. Specific, checkable statements survive a sceptical
          audience — and a sceptical audience is the default.
        </p>
        <p>
          It will also tell you when the post is fine and you should publish. That is the useful
          case: it removes the twenty minutes of second-guessing before every post.
        </p>
      </div>

      <h2 className="mt-12 text-2xl font-semibold">It is part of the same pipeline</h2>
      <p className="mt-3 text-sm text-foreground/75">
        The roast is one button in the agent that also writes the draft, generates the image and
        schedules the post — so the critique and the fix live in the same place. See{" "}
        <Link className="text-[var(--accent)] hover:underline" href="/">
          the full pipeline
        </Link>{" "}
        or the{" "}
        <Link className="text-[var(--accent)] hover:underline" href="/docs/endpoints/content-engine">
          content engine docs
        </Link>
        .
      </p>

      <h2 className="mt-12 text-2xl font-semibold">Questions</h2>
      <Faq items={FAQ} />

      <FinalCta
        title="Get a second opinion in seconds"
        body="Open the bot, press Start, and use your $1 of free credit to roast the draft you are unsure about."
      />
    </MarketingPage>
  );
}
