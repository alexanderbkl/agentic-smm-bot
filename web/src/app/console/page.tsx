"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Bot, Check, LoaderCircle, RotateCcw, Send, X } from "lucide-react";
import { useMe } from "@/hooks/use-me";
import { useToast } from "@/contexts/toast-context";
import { apiFetch, ApiError } from "@/lib/api";
import type { AIConsoleState, AIReply } from "@/types/api";

/**
 * Chat with the server agent.
 *
 * Read-only questions are answered immediately. Anything that changes the
 * server comes back as a pending action with the exact command, and runs only
 * after Approve. That gate is the reason this page is safe to expose at all:
 * the agent reads logs and database rows, and a model that could act silently
 * on text it read would be a remote-code-execution vector.
 */
export default function ConsolePage() {
  const { me, isLoading: meLoading } = useMe();
  const { notify } = useToast();
  const [state, setState] = useState<AIConsoleState | null>(null);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const bottomRef = useRef<HTMLDivElement>(null);

  const load = useCallback(async () => {
    try {
      setState(await apiFetch<AIConsoleState>("/ai/console"));
      setError(null);
    } catch (caught) {
      setError(caught instanceof ApiError ? caught.message : "Failed to load the console.");
    }
  }, []);

  useEffect(() => {
    if (me?.ai_console) {
      void load();
    }
  }, [load, me?.ai_console]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [state?.messages.length, state?.pending]);

  const ask = async () => {
    const text = draft.trim();
    if (!text || busy) return;
    setBusy(true);
    setDraft("");
    try {
      const reply = await apiFetch<AIReply>("/ai/console/messages", {
        method: "POST",
        body: JSON.stringify({ text }),
      });
      setState((prev) =>
        prev
          ? {
              ...prev,
              messages: [
                ...prev.messages,
                { id: -Date.now(), role: "user", content: text },
                ...(reply.text ? [{ id: -Date.now() + 1, role: "assistant" as const, content: reply.text }] : []),
              ],
              pending: reply.pending,
            }
          : prev,
      );
    } catch (caught) {
      notify(caught instanceof ApiError ? caught.message : "The agent could not answer.", "error");
      setDraft(text);
    } finally {
      setBusy(false);
    }
  };

  const decide = async (approve: boolean) => {
    if (!state?.pending || busy) return;
    setBusy(true);
    try {
      const reply = await apiFetch<AIReply>(`/ai/console/actions/${state.pending.id}`, {
        method: "POST",
        body: JSON.stringify({ approve }),
      });
      setState((prev) =>
        prev
          ? {
              ...prev,
              messages: [
                ...prev.messages,
                ...(reply.text ? [{ id: -Date.now(), role: "assistant" as const, content: reply.text }] : []),
              ],
              pending: reply.pending,
            }
          : prev,
      );
    } catch (caught) {
      notify(caught instanceof ApiError ? caught.message : "Could not apply the decision.", "error");
    } finally {
      setBusy(false);
    }
  };

  const reset = async () => {
    try {
      await apiFetch<void>("/ai/console", { method: "DELETE" });
      await load();
      notify("Started a new conversation.", "success");
    } catch (caught) {
      notify(caught instanceof ApiError ? caught.message : "Could not reset.", "error");
    }
  };

  if (meLoading) {
    return <p className="text-sm text-foreground/60">Loading…</p>;
  }
  if (!me?.ai_console) {
    return <p className="text-sm text-foreground/60">This page is not available for your account.</p>;
  }

  return (
    <div className="mx-auto flex h-[calc(100dvh-8rem)] max-w-3xl flex-col">
      <div className="flex items-center justify-between gap-3 pb-3">
        <div>
          <h1 className="flex items-center gap-2 text-lg font-semibold">
            <Bot className="h-5 w-5 text-[var(--accent)]" /> Server agent
          </h1>
          <p className="text-xs text-foreground/60">
            {state?.model ? `Model: ${state.model}` : "Reading logs, the database and the repo is free. Changes need approval."}
          </p>
        </div>
        <button
          className="inline-flex items-center gap-1 rounded-[var(--radius-control)] border border-border px-3 py-1.5 text-sm hover:bg-sidebar"
          onClick={() => void reset()}
          type="button"
        >
          <RotateCcw className="h-4 w-4" /> New conversation
        </button>
      </div>

      {error ? (
        <p className="mb-3 rounded-[var(--radius-control)] border border-border bg-sidebar px-3 py-2 text-sm text-foreground/70">
          {error}
        </p>
      ) : null}

      <div className="flex-1 space-y-3 overflow-y-auto rounded-[var(--radius)] border border-border bg-sidebar/40 p-3">
        {state?.messages.length === 0 ? (
          <p className="text-sm text-foreground/60">
            Ask something like “why is the web API slow?” or “show me today’s errors”.
          </p>
        ) : null}
        {state?.messages.map((message) => (
          <div
            className={
              message.role === "user"
                ? "ml-auto max-w-[85%] rounded-[var(--radius)] bg-[var(--accent)] px-3 py-2 text-sm text-white"
                : "mr-auto max-w-[90%] whitespace-pre-wrap rounded-[var(--radius)] border border-border bg-background px-3 py-2 text-sm"
            }
            key={message.id}
          >
            {message.content}
          </div>
        ))}

        {state?.pending ? (
          <div className="mr-auto max-w-[90%] rounded-[var(--radius)] border border-[var(--accent)] bg-background p-3">
            <p className="text-xs font-medium uppercase tracking-wide text-[var(--accent)]">Needs approval</p>
            <pre className="mt-2 whitespace-pre-wrap break-words text-sm">{state.pending.prompt}</pre>
            <div className="mt-3 flex gap-2">
              <button
                className="inline-flex items-center gap-1 rounded-[var(--radius-control)] bg-[var(--accent)] px-3 py-1.5 text-sm text-white disabled:opacity-50"
                disabled={busy}
                onClick={() => void decide(true)}
                type="button"
              >
                <Check className="h-4 w-4" /> Approve
              </button>
              <button
                className="inline-flex items-center gap-1 rounded-[var(--radius-control)] border border-border px-3 py-1.5 text-sm disabled:opacity-50"
                disabled={busy}
                onClick={() => void decide(false)}
                type="button"
              >
                <X className="h-4 w-4" /> Reject
              </button>
            </div>
          </div>
        ) : null}

        {busy ? (
          <p className="flex items-center gap-2 text-sm text-foreground/60">
            <LoaderCircle className="h-4 w-4 animate-spin" /> Working…
          </p>
        ) : null}
        <div ref={bottomRef} />
      </div>

      <form
        className="mt-3 flex items-end gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          void ask();
        }}
      >
        <textarea
          className="min-h-11 flex-1 resize-none rounded-[var(--radius-control)] border border-border bg-background px-3 py-2 text-sm"
          disabled={busy}
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter" && !event.shiftKey) {
              event.preventDefault();
              void ask();
            }
          }}
          placeholder="Ask the agent…"
          rows={1}
          value={draft}
        />
        <button
          className="inline-flex min-h-11 items-center gap-1 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white disabled:opacity-50"
          disabled={busy || draft.trim() === ""}
          type="submit"
        >
          <Send className="h-4 w-4" /> Send
        </button>
      </form>
    </div>
  );
}
