"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { LoaderCircle, LogIn } from "lucide-react";
import { useAuth } from "@/contexts/auth-context";
import { useToast } from "@/contexts/toast-context";
import { ApiError, publicApiFetch } from "@/lib/api";
import { BOT_URL, BOT_USERNAME } from "@/lib/public-routes";
import type { AuthExchangeResponse } from "@/types/api";

type TelegramWidgetUser = Record<string, string | number>;

declare global {
  interface Window {
    onTelegramAuth?: (user: TelegramWidgetUser) => void;
  }
}

function TelegramLoginWidget({ onAuth }: { onAuth: (user: TelegramWidgetUser) => void }) {
  const containerRef = useRef<HTMLDivElement>(null);
  const onAuthRef = useRef(onAuth);

  useEffect(() => {
    onAuthRef.current = onAuth;
  }, [onAuth]);

  useEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }

    window.onTelegramAuth = (user) => onAuthRef.current(user);
    const script = document.createElement("script");
    script.async = true;
    script.src = "https://telegram.org/js/telegram-widget.js?22";
    script.setAttribute("data-telegram-login", BOT_USERNAME);
    script.setAttribute("data-size", "large");
    script.setAttribute("data-onauth", "onTelegramAuth(user)");
    script.setAttribute("data-request-access", "write");
    container.appendChild(script);

    return () => {
      delete window.onTelegramAuth;
      container.replaceChildren();
    };
  }, []);

  return <div className="flex min-h-12 justify-center" ref={containerRef} />;
}

export default function LoginPage() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { login, isAuthenticated } = useAuth();
  const { notify } = useToast();
  const [token, setToken] = useState(searchParams.get("token") ?? "");
  const [error, setError] = useState<string | null>(null);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const queryToken = searchParams.get("token");
  const autoExchangeStartedRef = useRef(false);

  const loginWithTelegram = useCallback(async (user: TelegramWidgetUser) => {
    setIsSubmitting(true);
    setError(null);
    try {
      const response = await publicApiFetch<AuthExchangeResponse>("/auth/telegram", {
        method: "POST",
        body: JSON.stringify(user),
      });
      login(response.access_token);
      notify("Login successful.", "success");
      router.replace("/app");
    } catch (caughtError) {
      setError(caughtError instanceof ApiError ? caughtError.message : "Telegram login failed. Please try again.");
    } finally {
      setIsSubmitting(false);
    }
  }, [login, notify, router]);

  const exchangeToken = useCallback(async (value: string) => {
    setIsSubmitting(true);
    setError(null);
    try {
      const response = await publicApiFetch<AuthExchangeResponse>("/auth/exchange", {
        method: "POST",
        body: JSON.stringify({ token: value }),
      });
      login(response.access_token);
      notify("Login successful.", "success");
      router.replace("/app");
    } catch (caughtError) {
      const message =
        caughtError instanceof ApiError
          ? caughtError.message
          : "Token exchange failed. The link may be expired, used, or invalid.";
      setError(message);
    } finally {
      setIsSubmitting(false);
    }
  }, [login, notify, router]);

  useEffect(() => {
    if (!queryToken || isAuthenticated || autoExchangeStartedRef.current) {
      return;
    }

    autoExchangeStartedRef.current = true;
    void exchangeToken(queryToken);
  }, [exchangeToken, isAuthenticated, queryToken]);

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!token.trim()) {
      setError("Paste the one-time token from Telegram to continue.");
      return;
    }

    await exchangeToken(token.trim());
  };

  return (
    <div className="flex min-h-dvh items-center justify-center bg-background px-4 py-8 text-foreground">
      <div className="w-full max-w-lg rounded-[var(--radius)] border border-border bg-sidebar p-5 sm:p-8">
        <p className="text-xs uppercase tracking-[0.2em] text-foreground/60">Agentic SMM</p>
        <h1 className="mt-3 text-2xl font-semibold sm:text-3xl">Web UI login</h1>
        <p className="mt-3 text-sm leading-6 text-foreground/70">
          Use the Telegram bot&apos;s <span className="font-medium text-foreground">🌐 Web UI Login</span> button to receive a secure one-time login link. If the link opens with a token, we will exchange it automatically.
        </p>

        <a
          className="mt-5 flex items-center justify-between gap-3 rounded-[var(--radius-control)] border border-border bg-background px-4 py-3 text-sm transition-colors hover:border-[var(--accent)]"
          href={BOT_URL}
          rel="noopener noreferrer"
          target="_blank"
        >
          <span>
            <span className="block font-medium text-foreground">New here? Meet the Telegram bot</span>
            <span className="block text-foreground/65">
              Agentic SMM is a Telegram bot that writes and publishes your social content. Open @{BOT_USERNAME} to get started.
            </span>
          </span>
          <span className="shrink-0 font-medium text-[var(--accent)]">Open bot →</span>
        </a>

        <div className="mt-6 space-y-3">
          <p className="text-sm font-medium text-foreground">Sign in with Telegram</p>
          <TelegramLoginWidget onAuth={(user) => void loginWithTelegram(user)} />
          <p className="text-center text-xs text-foreground/60">You need to have started the bot at least once.</p>
        </div>

        <div className="my-6 flex items-center gap-3 text-xs uppercase tracking-wider text-foreground/50">
          <span className="h-px flex-1 bg-border" />
          or use a link
          <span className="h-px flex-1 bg-border" />
        </div>

        <form className="space-y-4" onSubmit={(event) => void handleSubmit(event)}>
          <label className="block text-sm font-medium text-foreground" htmlFor="token">
            One-time token
          </label>
          <textarea
            className="min-h-28 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-3 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)]"
            id="token"
            onChange={(event) => setToken(event.target.value)}
            placeholder="Paste the token from Telegram"
            value={token}
          />

          {error ? (
            <div className="rounded-[var(--radius-control)] border border-[var(--destructive)] bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))] px-4 py-3 text-sm text-[var(--destructive)]">
              {error}
            </div>
          ) : null}

          <button
            className="inline-flex w-full items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-3 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
            disabled={isSubmitting}
            type="submit"
          >
            {isSubmitting ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <LogIn className="h-4 w-4" />}
            Exchange token and continue
          </button>
        </form>

        <div className="mt-6 rounded-[var(--radius-control)] border border-border bg-background p-4 text-sm text-foreground/65">
          <p className="font-medium text-foreground">Need a fresh link?</p>
          <p className="mt-2 leading-6">
            Return to the Telegram bot, tap <span className="font-medium text-foreground">🌐 Web UI Login</span>, and open the new link right away. Expired, used, or invalid tokens are rejected for safety.
          </p>
        </div>

        <nav className="mt-6 flex flex-wrap gap-4 text-xs text-foreground/60">
          <Link className="hover:text-foreground" href="/docs">Documentation</Link>
          <Link className="hover:text-foreground" href="/terms">Terms of Service</Link>
          <Link className="hover:text-foreground" href="/privacy">Privacy Policy</Link>
        </nav>
      </div>
    </div>
  );
}
