"use client";

import Link from "next/link";
import { ArrowRight, BookOpen, GraduationCap } from "lucide-react";
import { useT } from "@/contexts/i18n-context";

export default function TutorialPage() {
  const t = useT();

  return (
    <div className="mx-auto w-full max-w-4xl">
      <h1 className="text-2xl font-semibold text-foreground">{t("tutorial.title")}</h1>
      <p className="mt-2 text-sm text-foreground/60">{t("tutorial.subtitle")}</p>

      <div className="mt-6 grid gap-4 sm:grid-cols-2">
        <article className="flex flex-col rounded-[var(--radius)] border border-border bg-sidebar p-5">
          <div className="inline-flex h-12 w-12 items-center justify-center rounded-[var(--radius)] bg-[color-mix(in_srgb,var(--accent)_15%,transparent)] text-[var(--accent)]">
            <GraduationCap aria-hidden="true" className="h-6 w-6" />
          </div>
          <h2 className="mt-4 text-lg font-semibold text-foreground">{t("tutorial.module1.title")}</h2>
          <p className="mt-2 flex-1 text-sm leading-6 text-foreground/65">{t("tutorial.module1.description")}</p>
          <p className="mt-3 text-xs font-medium uppercase tracking-wide text-foreground/50">{t("tutorial.module1.meta", { minutes: 3 })}</p>
          <Link
            className="mt-4 inline-flex min-h-11 items-center justify-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-5 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-[var(--accent-hover)]"
            href="/tutorial/module-1"
          >
            {t("tutorial.startModule")}
            <ArrowRight className="h-4 w-4" />
          </Link>
        </article>

        <article className="flex flex-col rounded-[var(--radius)] border border-dashed border-border p-5 opacity-75">
          <div className="inline-flex h-12 w-12 items-center justify-center rounded-[var(--radius)] border border-border text-foreground/40">
            <BookOpen aria-hidden="true" className="h-6 w-6" />
          </div>
          <h2 className="mt-4 text-lg font-semibold text-foreground/80">{t("tutorial.comingSoonTitle")}</h2>
          <p className="mt-2 text-sm leading-6 text-foreground/55">{t("tutorial.comingSoonBody")}</p>
        </article>
      </div>
    </div>
  );
}
