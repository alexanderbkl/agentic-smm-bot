"use client";

import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { useBotDeepLink } from "@/components/bot-cta";
import { trackEvent } from "@/lib/analytics";

type Props = {
  children: React.ReactNode;
  className?: string;
  /** Distinguishes header / hero / final in analytics. */
  placement: string;
};

/**
 * "Start free" with a choice instead of a forced jump.
 *
 * The bot is the fastest path — it creates the account and grants the $1 credit
 * on first contact — but a visitor who wants to look around the web app first
 * should not be thrown into Telegram to find that out. This opens a small
 * chooser: the bot, or the web app's own sign-in (`/login`, which runs the
 * Telegram Login widget). Both routes reach the same account.
 *
 * Native <dialog> so Escape, focus trapping and the backdrop come from the
 * platform rather than hand-written key handling.
 */
export function StartChooser({ children, className, placement }: Props) {
  const dialogRef = useRef<HTMLDialogElement | null>(null);
  const [open, setOpen] = useState(false);
  // Same deep link as BotCta: forwards ?utm_source= as the Telegram /start
  // payload, the only attribution that survives the Telegram boundary.
  const { href: botHref, source } = useBotDeepLink();

  // showModal() runs after the dialog mounts, which only happens once `open`
  // is true. Keeping it unmounted the rest of the time means the header and the
  // hero chooser never both hold a panel (duplicate ids, wasted DOM).
  useEffect(() => {
    const dialog = dialogRef.current;
    if (open && dialog && !dialog.open) dialog.showModal();
  }, [open]);

  return (
    <>
      <button
        className={className}
        type="button"
        aria-haspopup="dialog"
        onClick={() => {
          setOpen(true);
          trackEvent("cta_click", { channel: source, placement, destination: "chooser" });
        }}
      >
        {children}
      </button>

      {open ? (
      <dialog
        className="chooser"
        ref={dialogRef}
        aria-labelledby="chooser-title"
        // Fires for Escape and for dialog.close() alike.
        onClose={() => setOpen(false)}
        // Clicking the backdrop lands on the dialog element itself.
        onClick={(event) => {
          if (event.target === dialogRef.current) setOpen(false);
        }}
      >
        <div className="chooser__panel">
          <div className="chooser__head">
            <h2 className="chooser__title" id="chooser-title">
              Start with Agentic SMM
            </h2>
            <button
              className="chooser__close"
              type="button"
              aria-label="Close"
              onClick={() => setOpen(false)}
            >
              <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
                <path
                  fill="currentColor"
                  d="M2.1 1 6 4.9 9.9 1 11 2.1 7.1 6l3.9 3.9-1.1 1.1L6 7.1 2.1 11 1 9.9 4.9 6 1 2.1z"
                />
              </svg>
            </button>
          </div>

          <p className="chooser__lead">
            Same account either way. New accounts get $1 of credit, no card required.
          </p>

          <a
            className="chooser__option chooser__option--primary"
            href={botHref}
            target="_blank"
            rel="noopener noreferrer"
            onClick={() => {
              trackEvent("cta_click", { channel: source, placement, destination: "telegram_bot" });
              setOpen(false);
            }}
          >
            <span className="chooser__badge" aria-hidden="true">
              <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
                <path
                  fill="currentColor"
                  d="M8 1.4 1.9 8.6h3.3l.2 5.9L12 7.1H8.7z"
                />
              </svg>
            </span>
            <span className="chooser__text">
              <span className="chooser__label">
                Open the Telegram bot
                <span className="chooser__tag">Fastest</span>
              </span>
              <span className="chooser__desc">Chat, generate and publish from one thread.</span>
            </span>
          </a>

          <Link
            className="chooser__option"
            href="/login"
            onClick={() => {
              trackEvent("cta_click", { channel: source, placement, destination: "web_app" });
              setOpen(false);
            }}
          >
            <span className="chooser__badge" aria-hidden="true">
              <svg width="16" height="16" viewBox="0 0 16 16" shapeRendering="crispEdges">
                <path fill="currentColor" d="M0 1h16v1H0zM0 1h1v10H0zM15 1h1v10h-1zM0 10h16v1H0z" />
                <rect x="2" y="3" width="12" height="1" fill="currentColor" opacity=".5" />
                <rect x="2" y="5" width="6" height="1" fill="currentColor" opacity=".5" />
              </svg>
            </span>
            <span className="chooser__text">
              <span className="chooser__label">Continue in the web app</span>
              <span className="chooser__desc">See the dashboard first, then sign in with Telegram.</span>
            </span>
          </Link>
        </div>
      </dialog>
      ) : null}
    </>
  );
}
