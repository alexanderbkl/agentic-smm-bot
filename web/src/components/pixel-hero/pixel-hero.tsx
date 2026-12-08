"use client";

import Link from "next/link";
import { useEffect, useRef, type ReactNode } from "react";
import { BotCta, useBotDeepLink } from "@/components/bot-cta";
import { StartChooser } from "./start-chooser";
import { FAQ, FEATURES, PRICES, STEPS, type FeatureIcon } from "./content";
import { initPixelHero } from "./engine";

const ICONS: Record<FeatureIcon, ReactNode> = {
  sparkle: <path fill="currentColor" d="M4 0h1v3h3v1H5v3H4V4H1V3h3z" />,
  image: (
    <>
      <path fill="currentColor" d="M0 1h9v7H0zM1 2h7v4H1z" opacity=".9" />
      <rect x="2" y="4" width="1" height="1" fill="var(--accent-soft)" />
      <rect x="4" y="3" width="1" height="2" fill="var(--accent-soft)" />
    </>
  ),
  play: <path fill="currentColor" d="M2 1h1v1h1v1h1v1h1v1h1v1H6v1H5v1H4V7H3V6H2z" />,
  scissors: <path fill="currentColor" d="M0 4h9v1H0zM3 1h1v2H3zM5 6h1v2H5z" />,
  calendar: (
    <>
      <path fill="currentColor" d="M0 0h9v1H0zM0 0h1v9H0zM8 0h1v9H8zM0 8h9v1H0z" />
      <rect x="3" y="3" width="1" height="1" fill="currentColor" />
      <rect x="5" y="3" width="1" height="1" fill="currentColor" />
      <rect x="3" y="5" width="1" height="1" fill="currentColor" />
    </>
  ),
  chart: <path fill="currentColor" d="M0 1h2v7H0zM3 3h2v5H3zM6 0h2v8H6z" />,
};

export function PixelHero() {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const stillLightRef = useRef<HTMLImageElement | null>(null);
  const stillDarkRef = useRef<HTMLImageElement | null>(null);
  const toggleRef = useRef<HTMLButtonElement | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);
  // Same deep link every BotCta uses: it forwards ?utm_source= as the Telegram
  // /start payload, which is the only way a signup is attributable to a channel.
  const { href: botHref } = useBotDeepLink();

  useEffect(() => {
    const host = hostRef.current;
    const canvas = canvasRef.current;
    const light = stillLightRef.current;
    const dark = stillDarkRef.current;
    if (!host || !canvas || !light || !dark) return;

    // The engine owns the canvas, the theme attribute and every listener, and
    // returns a teardown so navigating away leaves nothing running.
    return initPixelHero({
      host,
      canvas,
      stills: { light, dark },
      themeToggle: toggleRef.current,
      promptInput: inputRef.current,
    });
  }, []);

  return (
    <div className="px-hero" data-theme="light" ref={hostRef}>
      <header className="site-header">
        <div className="shell site-header__inner">
          <a className="brand" href="#top" aria-label="Agentic SMM">
            <svg width="18" height="18" viewBox="0 0 9 9" shapeRendering="crispEdges" aria-hidden="true">
              <rect width="9" height="9" fill="none" />
              <rect x="4" y="0" width="1" height="9" fill="currentColor" />
              <rect x="0" y="4" width="9" height="1" fill="currentColor" />
              <rect x="2" y="2" width="1" height="1" fill="currentColor" opacity=".55" />
              <rect x="6" y="2" width="1" height="1" fill="currentColor" opacity=".55" />
              <rect x="2" y="6" width="1" height="1" fill="currentColor" opacity=".55" />
              <rect x="6" y="6" width="1" height="1" fill="currentColor" opacity=".55" />
            </svg>
            Agentic SMM
          </a>

          <nav className="nav" aria-label="Sections">
            <a href="#features">Features</a>
            <a href="#studio">Video Studio</a>
            <a href="#pricing">Pricing</a>
            <a href="#faq">FAQ</a>
          </nav>

          <div className="header-actions">
            <Link className="signin" href="/login">
              Sign in
            </Link>
            <button
              className="icon-btn"
              id="theme-toggle"
              type="button"
              aria-label="Switch theme"
              aria-pressed="false"
              ref={toggleRef}
            >
              <svg className="moon" width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
                <defs>
                  <mask id="px-crescent">
                    <rect width="16" height="16" fill="#fff" />
                    <circle cx="11.6" cy="4.8" r="5.4" fill="#000" />
                  </mask>
                </defs>
                <circle cx="8" cy="8" r="6" fill="currentColor" mask="url(#px-crescent)" />
              </svg>
              <svg
                className="sun"
                width="16"
                height="16"
                viewBox="0 0 16 16"
                shapeRendering="crispEdges"
                aria-hidden="true"
              >
                <path
                  fill="currentColor"
                  d="M7 0h2v2H7zM7 14h2v2H7zM0 7h2v2H0zM14 7h2v2h-2zM2 2h2v2H2zM12 2h2v2h-2zM2 12h2v2H2zM12 12h2v2h-2z"
                />
                <rect x="5" y="5" width="6" height="6" fill="currentColor" />
              </svg>
            </button>
            <StartChooser className="btn btn--primary" placement="header">
              Start free
            </StartChooser>
          </div>
        </div>
      </header>

      <main id="top">
        <section className="hero">
          <div className="field-wrap" aria-hidden="true">
            <div className="field-glow" />
            <canvas className="field-canvas" id="field" ref={canvasRef} />
            {/* Phones get a pre-rendered frame instead of the canvas: no
                per-frame work, no CSS mask, no blend modes. src is only
                assigned on mobile so desktop never downloads these. */}
            <img className="field-still" id="field-still-light" alt="" decoding="async" ref={stillLightRef} />
            <img className="field-still" id="field-still-dark" alt="" decoding="async" ref={stillDarkRef} />
            <div className="field-grain" />
          </div>

          <div className="shell hero__inner">
            <p className="pill">
              <span className="pill__dot" />
              <strong>New</strong> — long videos in, captioned vertical shorts out
            </p>

            <h1>
              Your social media,
              <br />
              on <em>autopilot</em>.
            </h1>

            <p className="hero__sub">
              Describe your brand once. Get ideas, images and video — including captioned shorts cut
              from your long recordings — then publish to Instagram, TikTok and LinkedIn.
            </p>

            <form
              className="prompt"
              id="prompt"
              onSubmit={(event) => {
                event.preventDefault();
                window.open(botHref, "_blank", "noopener");
              }}
            >
              <input
                className="prompt__input"
                id="prompt-input"
                type="text"
                placeholder="Describe your brand — “a bike shop in Girona”"
                aria-label="Describe your brand"
                autoComplete="off"
                ref={inputRef}
              />
              <button className="prompt__send" type="submit" aria-label="Start">
                <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
                  <rect x="2" y="7" width="8" height="2" fill="currentColor" />
                  <path d="M9 4.2 13.8 8 9 11.8z" fill="currentColor" />
                </svg>
              </button>
            </form>

            <p className="hero__meta">
              <span>3 platforms</span>
              <span>4 languages</span>
              <span>1¢ / video minute</span>
              <span>No subscription</span>
            </p>

            <div className="hero__cta-row">
              <StartChooser className="btn btn--primary btn--lg" placement="hero">
                Start free — $1 credit
              </StartChooser>
              <a className="btn btn--ghost btn--lg" href="#studio">
                See Video Studio
              </a>
            </div>
          </div>
        </section>

        <section className="sec" id="features">
          <div className="shell">
            <p className="eyebrow">Everything in one place</p>
            <h2>From a blank page to a published post</h2>
            <p className="sec__lead">
              Six tools that replace the tabs you keep open all day — plus a video studio most social
              tools do not have.
            </p>

            <div className="grid">
              {FEATURES.map((f) => (
                <article className="card" key={f.title}>
                  <div className="card__icon">
                    <svg width="14" height="14" viewBox="0 0 9 9" shapeRendering="crispEdges" aria-hidden="true">
                      {ICONS[f.icon]}
                    </svg>
                  </div>
                  <h3>{f.title}</h3>
                  <p>{f.body}</p>
                </article>
              ))}
            </div>
          </div>
        </section>

        <section className="sec" id="studio">
          <div className="shell">
            <p className="eyebrow">Video Studio</p>
            <h2>You already have the footage. It is worth nothing at 60 minutes.</h2>
            <p className="sec__lead">
              Video Studio transcribes the recording, finds the moments that stand on their own, and
              cuts them into vertical clips with captions burned in and a title on the opening frames.
            </p>

            <div className="steps">
              {STEPS.map((s) => (
                <div className="step" key={s.n}>
                  <div className="step__n">{s.n}</div>
                  <h3>{s.title}</h3>
                  <p>{s.body}</p>
                </div>
              ))}
            </div>
          </div>
        </section>

        <section className="sec" id="pricing">
          <div className="shell">
            <p className="eyebrow">Pricing</p>
            <h2>Pay for what you generate</h2>
            <p className="sec__lead">
              No subscription. Top up from $2 by card or with Telegram Stars; every action charges its
              actual cost.
            </p>

            <div className="prices">
              {PRICES.map((p) => (
                <div className="price" key={p.usd}>
                  <div className="price__amt">${p.usd}</div>
                  <div className="price__note">{p.note}</div>
                  <ul>
                    {p.items.map((item) => (
                      <li key={item}>{item}</li>
                    ))}
                  </ul>
                  <BotCta className="btn btn--primary price__cta" placement={`pricing_${p.usd}`}>
                    Get ${p.usd} credit
                  </BotCta>
                </div>
              ))}
            </div>

            <p className="note">Card payments by Stripe. Credit never expires. Prices in USD.</p>
          </div>
        </section>

        <section className="sec" id="faq">
          <div className="shell">
            <p className="eyebrow">Questions</p>
            <h2>Before you start</h2>

            <div className="faq">
              {FAQ.map((item) => (
                <details className="faq__item" key={item.q}>
                  <summary className="faq__q">
                    {item.q}
                    <span className="faq__marker" aria-hidden="true">
                      +
                    </span>
                  </summary>
                  <p className="faq__a">{item.a}</p>
                </details>
              ))}
            </div>
          </div>
        </section>

        <section className="sec sec--last">
          <div className="shell shell--center">
            <h2 className="center-heading">Open the bot, press start</h2>
            <p className="sec__lead sec__lead--center">
              You get $1 of credit to generate your first month of content. No card required.
            </p>
            <div className="hero__cta-row">
              <BotCta className="btn btn--primary btn--lg" placement="final">
                Open @AgenticSMMBot
              </BotCta>
              <Link className="btn btn--ghost btn--lg" href="/docs">
                Read the docs
              </Link>
            </div>
          </div>
        </section>
      </main>

      <footer className="site-footer">
        <div className="shell site-footer__inner">
          <p className="footer-copy">© {new Date().getFullYear()} Agentic SMM</p>
          <nav aria-label="Footer">
            <Link href="/docs">Docs</Link>
            <Link href="/video-to-shorts">Video Studio</Link>
            <Link href="/terms">Terms</Link>
            <Link href="/privacy">Privacy</Link>
          </nav>
        </div>
      </footer>
    </div>
  );
}
