/**
 * Single source of truth for the homepage copy.
 *
 * The page's JSON-LD is generated from these arrays, so the structured data can
 * never describe something the visitor does not actually see — Google treats a
 * FAQPage whose questions are absent from the DOM as spammy markup.
 */

export type FeatureIcon = "sparkle" | "image" | "play" | "scissors" | "calendar" | "chart";

export type Feature = {
  title: string;
  body: string;
  icon: FeatureIcon;
};

export const FEATURES: Feature[] = [
  {
    title: "Ideas in your voice",
    body: "Describe a client once. The agent writes on-brand ideas, captions and hashtags for every platform.",
    icon: "sparkle",
  },
  {
    title: "Images in seconds",
    body: "Turn a headline into a scroll-stopping visual, then edit, regenerate or keep the versions you like.",
    icon: "image",
  },
  {
    title: "Image to video",
    body: "Animate a still into a 5–30 second vertical clip, framed for Reels, Shorts and TikTok.",
    icon: "play",
  },
  {
    title: "Long video to shorts",
    body: "Upload a podcast or stream. Get up to five captioned 9:16 clips with a title on the opening frames.",
    icon: "scissors",
  },
  {
    title: "A month in one click",
    body: "Generate 10–15 posts with images and schedule them days apart in the client's timezone.",
    icon: "calendar",
  },
  {
    title: "Publish everywhere",
    body: "Instagram, TikTok and LinkedIn, with platform-specific captions and automatic token refresh.",
    icon: "chart",
  },
];

export type Step = { n: string; title: string; body: string };

export const STEPS: Step[] = [
  {
    n: "01 — UPLOAD",
    title: "Drop the long video",
    body: "A podcast, a webinar, a stream. Resumable chunked upload, up to 1 GB.",
  },
  {
    n: "02 — CHOOSE",
    title: "Pick length and count",
    body: "Under 30 s, 30 s–1 min, 1–2 min or 2–3 min. One to five clips, or let it decide.",
  },
  {
    n: "03 — PUBLISH",
    title: "Get captioned 9:16 clips",
    body: "SRT and WebVTT in English, Spanish, Russian and German. One cent per minute.",
  },
];

export type Price = { usd: number; note: string; items: string[] };

export const PRICES: Price[] = [
  { usd: 2, note: "smallest top-up", items: ["Enough to try a full month"] },
  { usd: 5, note: "generation credit", items: ["Ideas, captions and images"] },
  { usd: 10, note: "generation credit", items: ["Plus video and shorts"] },
  { usd: 20, note: "generation credit", items: ["For agencies, several brands"] },
];

export type FaqItem = { q: string; a: string };

export const FAQ: FaqItem[] = [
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
