"use client";

import { useEffect, useRef, useState } from "react";
import { LoaderCircle, Sparkles } from "lucide-react";
import { EmptyState } from "@/components/empty-state";
import { CostEstimate, TextModelPicker, useTextModel } from "@/components/model-picker";
import { MessageComposer } from "@/components/message-composer";
import { VariationCard } from "@/components/variation-card";
import { useClient } from "@/contexts/client-context";
import { useToast } from "@/contexts/toast-context";
import { useMe, notifyMeChanged } from "@/hooks/use-me";
import { apiFetch, ApiError } from "@/lib/api";
import { createId } from "@/lib/utils";
import type { PostIdeasResponse, PostVariation } from "@/types/api";

type ConversationTurn = {
  id: string;
  topic: string;
  status: "loading" | "ready" | "error";
  variations: PostVariation[];
  error?: string;
};

export function ContentEngine() {
  const { activeClient } = useClient();
  const { notify } = useToast();
  const [prompt, setPrompt] = useState("");
  const [history, setHistory] = useState<ConversationTurn[]>([]);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const textModel = useTextModel();
  const { me } = useMe();
  const insufficient = me != null && textModel.estimate != null && textModel.estimate > me.credit_balance_usd;

  useEffect(() => {
    const element = scrollRef.current;
    if (!element) {
      return;
    }

    element.scrollTop = element.scrollHeight;
  }, [history]);

  const requestIdeas = async (topic: string) => {
    if (!activeClient) {
      return;
    }

    const turnId = createId("turn");
    setHistory((current) => [...current, { id: turnId, topic, status: "loading", variations: [] }]);
    setIsSubmitting(true);

    try {
      const response = await apiFetch<PostIdeasResponse>("/llm/post-ideas", {
        method: "POST",
        body: JSON.stringify({
          client_id: activeClient.id,
          topic,
          language: activeClient.language,
          model: textModel.provider || undefined,
        }),
      });
      const variations = Array.isArray(response.variations) ? response.variations : [];
      setHistory((current) =>
        current.map((turn) => (turn.id === turnId ? { ...turn, status: "ready", variations } : turn)),
      );
      notifyMeChanged();
      notify("Generated new content ideas.", "success");
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : "Failed to generate content ideas.";
      setHistory((current) =>
        current.map((turn) => (turn.id === turnId ? { ...turn, status: "error", error: message } : turn)),
      );
    } finally {
      setIsSubmitting(false);
    }
  };

  const handleSubmit = async () => {
    const topic = prompt.trim();
    if (!topic || !activeClient || insufficient) {
      return;
    }

    setPrompt("");
    await requestIdeas(topic);
  };

  const regenerateTurn = async (turnId: string) => {
    const turn = history.find((item) => item.id === turnId);
    if (!turn) {
      return;
    }

    setHistory((current) =>
      current.map((item) => (item.id === turnId ? { ...item, status: "loading", error: undefined } : item)),
    );

    try {
      const response = await apiFetch<PostIdeasResponse>("/llm/post-ideas", {
        method: "POST",
        body: JSON.stringify({
          client_id: activeClient?.id,
          topic: turn.topic,
          language: activeClient?.language,
          model: textModel.provider || undefined,
        }),
      });
      const variations = Array.isArray(response.variations) ? response.variations : [];
      setHistory((current) =>
        current.map((item) => (item.id === turnId ? { ...item, status: "ready", variations } : item)),
      );
      notifyMeChanged();
      notify("Variations regenerated.", "success");
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : "Failed to regenerate content ideas.";
      setHistory((current) =>
        current.map((item) => (item.id === turnId ? { ...item, status: "error", error: message } : item)),
      );
    }
  };

  if (!activeClient) {
    return <EmptyState />;
  }

  return (
    <div className="mx-auto flex h-[calc(100dvh-8.5rem)] min-h-[26rem] w-full max-w-3xl flex-col sm:h-[calc(100dvh-9rem)]">
      <div className="mb-3 flex items-center justify-between gap-3 sm:mb-4">
        <div>
          <h2 className="text-xl font-semibold text-foreground sm:text-2xl">Content Engine</h2>
          <p className="mt-1 text-sm text-foreground/65">
            Creating for <span className="font-medium text-foreground">{activeClient.name}</span> in {activeClient.language}
          </p>
        </div>
      </div>

      <div ref={scrollRef} className="flex-1 space-y-6 overflow-y-auto pr-1">
        {history.length === 0 ? (
          <div className="rounded-[var(--radius)] border border-border bg-sidebar p-6 text-sm text-foreground/70">
            <div className="flex items-center gap-3 text-foreground">
              <Sparkles className="h-5 w-5 text-[var(--accent)]" />
              <span className="font-medium">Ready to generate post ideas</span>
            </div>
            <p className="mt-3 leading-6">
              Prompt the assistant with a topic, offer, campaign objective, or audience angle. You will get three variations with save, regenerate, image, and video actions.
            </p>
          </div>
        ) : null}

        {history.map((turn) => (
          <div key={turn.id} className="space-y-4">
            <div className="ml-auto max-w-[92%] break-words sm:max-w-[85%] rounded-[var(--radius)] border border-border bg-background px-4 py-3 text-sm leading-6 text-foreground">
              {turn.topic}
            </div>

            <div className="space-y-3 rounded-[var(--radius)] border border-border bg-sidebar p-4">
              <div className="flex items-center gap-2 text-sm font-medium text-foreground">
                <Sparkles className="h-4 w-4 text-[var(--accent)]" /> AI variations
              </div>

              {turn.status === "loading" ? (
                <div className="space-y-3">
                  {[0, 1, 2].map((item) => (
                    <div key={item} className="animate-pulse rounded-[var(--radius)] border border-border bg-background p-4">
                      <div className="h-4 w-20 rounded bg-sidebar" />
                      <div className="mt-3 h-4 w-full rounded bg-sidebar" />
                      <div className="mt-2 h-4 w-5/6 rounded bg-sidebar" />
                      <div className="mt-4 h-10 w-full rounded bg-sidebar" />
                    </div>
                  ))}
                </div>
              ) : null}

              {turn.status === "error" ? (
                <div className="rounded-[var(--radius-control)] border border-[var(--destructive)] bg-[color-mix(in_srgb,var(--destructive)_10%,var(--bg))] px-4 py-3 text-sm text-[var(--destructive)]">
                  {turn.error}
                </div>
              ) : null}

              {turn.status === "ready"
                ? turn.variations.map((variation, index) => (
                    <VariationCard
                      key={`${turn.id}-${index}`}
                      client={activeClient}
                      model={textModel.provider}
                      onRegenerate={() => void regenerateTurn(turn.id)}
                      topic={turn.topic}
                      variation={variation}
                      variationIndex={index}
                    />
                  ))
                : null}
            </div>
          </div>
        ))}
      </div>

      <div className="mt-3 space-y-3 sm:mt-4">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
          <TextModelPicker
            disabled={isSubmitting}
            models={textModel.models}
            onChange={textModel.setProvider}
            provider={textModel.provider}
          />
          <CostEstimate cost={textModel.estimate} insufficient={insufficient} />
        </div>
        <MessageComposer
          disabled={isSubmitting}
          submitDisabled={insufficient}
          isSubmitting={isSubmitting}
          onChange={setPrompt}
          onSubmit={() => void handleSubmit()}
          value={prompt}
        />
        {isSubmitting ? (
          <div className="flex flex items-center gap-2 text-xs text-foreground/60">
            <LoaderCircle className="h-3.5 w-3.5 animate-spin" /> Generating ideas…
          </div>
        ) : null}
      </div>
    </div>
  );
}
