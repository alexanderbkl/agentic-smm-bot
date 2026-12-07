import type { Metadata } from "next";
import Link from "next/link";
import { Check } from "lucide-react";
import { FinalCta, Faq, MarketingPage, type FaqItem } from "@/components/marketing-page";

const SITE_URL = "https://autosmm.app";
const PAGE_URL = `${SITE_URL}/video-to-shorts`;

export const metadata: Metadata = {
  title: "Long Video to Vertical Shorts with Captions",
  description:
    "Upload a podcast, webinar or stream and get up to five vertical shorts with burned-in captions and an opening title, translated into English, Spanish, Russian and German.",
  alternates: { canonical: PAGE_URL },
  openGraph: {
    type: "article",
    url: PAGE_URL,
    siteName: "Agentic SMM",
    title: "Long Video to Vertical Shorts with Captions",
    description:
      "One long upload becomes up to five 9:16 shorts with captions and titles, ready to re-publish on TikTok, Reels and Shorts.",
  },
  twitter: {
    card: "summary_large_image",
    title: "Long Video to Vertical Shorts with Captions",
    description: "Upload once, get captioned 9:16 shorts with opening titles, in four languages.",
  },
};

const FAQ: FaqItem[] = [
  {
    q: "What file types and sizes can I upload?",
    a: "MP4, MOV, WEBM and MKV, up to 1 GB by default. Large files upload in resumable chunks, so a dropped connection continues where it stopped instead of starting over.",
  },
  {
    q: "How many shorts do I get, and how long are they?",
    a: "One to five. Pick the length yourself — under 30 seconds, 30 s to 1 min, 1–2 min or 2–3 min — or leave it on auto, which picks 18–60 second moments. Choosing 1–2 minutes is what you want for TikTok Creator Rewards, which only pays on videos over a minute.",
  },
  {
    q: "How does it decide which moments to cut?",
    a: "Two signals. The transcript finds self-contained stories with a clear payoff, and an audio, motion and scene-cut curve finds the intense stretches. That second signal is why a fight, a sports clip or a music video with almost no narration still produces usable shorts.",
  },
  {
    q: "Are the captions burned in?",
    a: "Yes, in the language spoken in the source video, and each short opens with its title on screen for about three and a half seconds in the same caption style. You can render any short again with English, Spanish, Russian or German burned in instead.",
  },
  {
    q: "Do I get subtitle files too?",
    a: "Yes. Every project exposes SRT and WebVTT for each of the four languages, and the full-length video carries all four as selectable subtitle tracks — useful if you also want to publish the long version.",
  },
  {
    q: "What does it cost?",
    a: "One cent per minute of source video, charged when the project is created. A one-hour recording is 60 cents. If processing fails permanently, the charge is refunded automatically.",
  },
  {
    q: "Can I publish the shorts from here?",
    a: "The shorts land in the same client workspace as your other content, so you can attach them to a draft and schedule them to TikTok, Instagram or LinkedIn instead of downloading and re-uploading by hand.",
  },
];

const HOW = [
  {
    title: "Upload the long video",
    body: "A podcast, a webinar, a stream, an interview — anything with a minute of usable material. The upload is resumable, so size is not a problem.",
  },
  {
    title: "Pick length and count",
    body: "Choose the shorts length and how many you want, or leave both on auto and let the analysis decide.",
  },
  {
    title: "Get captioned 9:16 shorts",
    body: "Each clip arrives cropped to vertical, captioned, and titled at the top. Then re-publish it where it belongs.",
  },
];

const jsonLd = {
  "@context": "https://schema.org",
  "@graph": [
    {
      "@type": "HowTo",
      name: "How to turn a long video into vertical shorts with captions",
      description:
        "Upload a long recording, choose the shorts length and count, and get vertical clips with burned-in captions and opening titles.",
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
        { "@type": "ListItem", position: 2, name: "Long video to shorts", item: PAGE_URL },
      ],
    },
  ],
};

export default function VideoToShortsPage() {
  return (
    <MarketingPage>
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd) }} />

      <p className="text-xs uppercase tracking-[0.2em] text-foreground/55">Video Studio</p>
      <h1 className="mt-3 text-3xl font-semibold leading-tight tracking-tight sm:text-4xl">
        One long video in. Captioned vertical shorts out.
      </h1>
      <p className="mt-4 text-base text-foreground/75">
        You already have the hard part: an hour of footage someone bothered to record. The problem
        is that an hour is worth nothing on TikTok and Reels, which want 30 seconds. Video Studio
        transcribes the recording, finds the moments that stand on their own, and cuts them into
        vertical clips with captions burned in and a title on the opening frames — ready to
        re-publish, not ready to edit.
      </p>

      <ul className="mt-6 space-y-2 text-sm text-foreground/80">
        {[
          "Up to five 9:16 shorts per upload, length and count of your choosing",
          "Captions burned in, plus SRT and WebVTT in English, Spanish, Russian and German",
          "Moments chosen from speech and from audio, motion and scene-cut activity",
          "One cent per minute of source video — a one-hour recording is 60 cents",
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

      <h2 className="mt-12 text-2xl font-semibold">Why most long-video repurposing fails</h2>
      <div className="mt-4 space-y-4 text-sm text-foreground/75">
        <p>
          The usual workflow is to scrub the timeline, find a good bit, cut it, reframe it to 9:16,
          add captions, add a title, and export. That is twenty minutes of editing for one clip,
          which is why most recorded material never gets published at all.
        </p>
        <p>
          The second failure is picking moments by keyword. Transcripts alone are a poor guide: a
          sports clip or a fight has almost no narration, and a podcast&apos;s best thirty seconds
          may be the pause before the punchline. That is why the selection also reads the audio and
          motion curve — laughter, shouting, a cut to a new scene — and then a vision model looks at
          a grid of frames from each candidate to confirm there is something to watch, not just
          something to hear.
        </p>
        <p>
          The third is captions in the wrong language. If you post in Spanish and English, you need
          both, and rendering the same clip twice by hand is where people give up. Every short can be
          re-rendered with another language burned in, and the renders are cached, so asking twice
          costs nothing.
        </p>
      </div>

      <h2 className="mt-12 text-2xl font-semibold">Choosing the length matters more than you think</h2>
      <p className="mt-3 text-sm text-foreground/75">
        Under 30 seconds is the safe default for reach. But TikTok&apos;s Creator Rewards only pays
        on videos longer than one minute, so if monetisation is the goal, choose 1–2 minutes and
        accept fewer clips from the same source. Two to three minutes suits talking-head content
        where the argument needs room. Auto is the right answer when you do not know the material
        yet — it lands between 18 and 60 seconds per moment.
      </p>

      <h2 className="mt-12 text-2xl font-semibold">Where the shorts go next</h2>
      <p className="mt-3 text-sm text-foreground/75">
        The clips belong to the same client as the rest of your content, so they can be attached to a
        draft and scheduled to TikTok, Instagram or LinkedIn in the same place you plan everything
        else. See{" "}
        <Link className="text-[var(--accent)] hover:underline" href="/">
          the full pipeline
        </Link>{" "}
        or read the{" "}
        <Link className="text-[var(--accent)] hover:underline" href="/docs/endpoints/video-studio">
          Video Studio API docs
        </Link>
        .
      </p>

      <h2 className="mt-12 text-2xl font-semibold">Questions</h2>
      <Faq items={FAQ} />

      <FinalCta
        title="Cut the video you already recorded"
        body="Open the bot, press Start, and you get $1 of credit — enough to process a hundred minutes of footage before you pay anything."
      />
    </MarketingPage>
  );
}
