"use client";

import { Fragment } from "react";
import Link from "next/link";
import { ArrowLeft, ArrowRight, Eye, GraduationCap } from "lucide-react";
import { useT } from "@/contexts/i18n-context";
import type { TranslationKey } from "@/lib/i18n";
import { cn } from "@/lib/utils";

export type TutorialScene = { title: TranslationKey; body: TranslationKey[] };

/** Renders guide text at >= 18px with **bold** key terms. */
function GuideParagraph({ text }: { text: string }) {
  return (
    <p className="text-lg leading-8 text-foreground">
      {text.split(/(\*\*[^*]+\*\*)/g).map((part, index) =>
        part.startsWith("**") && part.endsWith("**") && part.length > 4 ? (
          <strong key={index} className="font-semibold text-foreground">
            {part.slice(2, -2)}
          </strong>
        ) : (
          <Fragment key={index}>{part}</Fragment>
        ),
      )}
    </p>
  );
}

type TutorialGuideProps = {
  scenes: TutorialScene[];
  step: number;
  onNext: () => void;
  onPrevious: () => void;
};

export function TutorialGuide({ scenes, step, onNext, onPrevious }: TutorialGuideProps) {
  const t = useT();
  const total = scenes.length;
  const scene = scenes[step - 1];
  const isLast = step === total;

  return (
    <aside
      aria-label={t("tutorial.moduleBadge")}
      className="flex flex-col gap-4 rounded-[var(--radius)] border border-border bg-sidebar p-5 lg:sticky lg:top-4 lg:h-[calc(100dvh-8.5rem)] lg:w-[30%] lg:p-6"
    >
      <div className="flex shrink-0 items-center justify-between gap-3">
        <Link
          className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] px-2 py-2 text-sm text-foreground/70 transition-colors hover:bg-background hover:text-foreground"
          href="/tutorial"
        >
          <ArrowLeft className="h-4 w-4" />
          {t("tutorial.backToModules")}
        </Link>
        <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--accent)] px-2.5 py-1 text-[11px] font-semibold uppercase tracking-wide text-[var(--accent)]">
          <GraduationCap className="h-3.5 w-3.5" />
          {t("tutorial.moduleBadge")}
        </span>
      </div>

      <div className="shrink-0 space-y-2.5">
        <div aria-hidden="true" className="flex gap-1.5">
          {Array.from({ length: total }, (_, index) => (
            <span key={index} className={cn("h-1.5 flex-1 rounded-full", index < step ? "bg-[var(--accent)]" : "bg-border")} />
          ))}
        </div>
        <p className="text-xs font-semibold uppercase tracking-[0.16em] text-foreground/60">
          {t("tutorial.stepOf", { current: step, total })}
        </p>
        <h2 className="text-2xl font-semibold leading-snug text-foreground">{t(scene.title)}</h2>
      </div>

      <div className="tutorial-no-scrollbar space-y-4 lg:min-h-0 lg:flex-1 lg:overflow-y-auto lg:overscroll-contain">
        {scene.body.map((key) => (
          <GuideParagraph key={key} text={t(key)} />
        ))}
      </div>

      <div className="shrink-0 space-y-3">
        <p className="flex items-center gap-2 text-sm font-medium text-[var(--accent)]">
          <Eye aria-hidden="true" className="h-4 w-4 shrink-0" />
          {t("tutorial.watchHint")}
        </p>
        <div className="flex items-center gap-3">
          <button
            className="inline-flex min-h-11 flex-1 items-center justify-center gap-2 rounded-[var(--radius-control)] border border-border px-4 py-2.5 text-sm font-semibold text-foreground transition-colors hover:bg-background disabled:opacity-50"
            disabled={step === 1}
            onClick={onPrevious}
            type="button"
          >
            <ArrowLeft className="h-4 w-4" />
            {t("tutorial.previous")}
          </button>
          {isLast ? (
            <Link
              className="inline-flex min-h-11 flex-1 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-[var(--accent-hover)]"
              href="/tutorial"
            >
              {t("tutorial.backToModules")}
              <ArrowRight className="h-4 w-4" />
            </Link>
          ) : (
            <button
              className="inline-flex min-h-11 flex-1 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-[var(--accent-hover)]"
              onClick={onNext}
              type="button"
            >
              {t("tutorial.next")}
              <ArrowRight className="h-4 w-4" />
            </button>
          )}
        </div>
      </div>
    </aside>
  );
}
