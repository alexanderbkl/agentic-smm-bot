"use client";

import { useEffect, useId, useRef, useState } from "react";
import { AlertTriangle, Check, ChevronDown, Cpu } from "lucide-react";
import { useT } from "@/contexts/i18n-context";
import { formatUsd, usePricing, videoEstimate } from "@/hooks/use-pricing";
import { useMe } from "@/hooks/use-me";
import { cn } from "@/lib/utils";
import type { ModelPrice } from "@/types/api";

function RadioGroup({ legend, options, value, onChange, disabled }: {
  legend: string;
  options: { value: string; label: string; hint?: string }[];
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
}) {
  const name = useId();
  return (
    <fieldset className="min-w-0" disabled={disabled}>
      <legend className="mb-1.5 text-xs uppercase tracking-wide text-foreground/60">{legend}</legend>
      <div className="flex flex-wrap gap-2">
        {options.map((option) => (
          <label
            key={option.value}
            className={cn(
              "flex min-h-11 cursor-pointer items-center gap-2 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors",
              value === option.value ? "border-[var(--accent)] bg-background" : "border-border hover:bg-background",
            )}
          >
            <input
              checked={value === option.value}
              className="accent-[var(--accent)]"
              name={name}
              onChange={() => onChange(option.value)}
              type="radio"
              value={option.value}
            />
            <span>{option.label}</span>
            {option.hint ? <span className="text-xs text-foreground/60">{option.hint}</span> : null}
          </label>
        ))}
      </div>
    </fieldset>
  );
}

export function useTextModel() {
  const pricing = usePricing();
  const [selected, setSelected] = useState("");
  const models: ModelPrice[] = pricing?.text ?? [];
  const provider = models.some((m) => m.provider === selected) ? selected : models[0]?.provider ?? "";
  const model = models.find((m) => m.provider === provider);
  return { models, provider, model, setProvider: setSelected, estimate: model?.estimated_cost_usd ?? null };
}

/** Selected image model (provider key sent as `model`) with its estimated cost. */
export function useImageModel() {
  const pricing = usePricing();
  const { me } = useMe();
  const [selected, setSelected] = useState("");
  const models: ModelPrice[] = pricing?.image ?? [];
  const provider = models.some((m) => m.provider === selected) ? selected : models[0]?.provider ?? "";
  const model = models.find((m) => m.provider === provider);
  const estimate = model?.estimated_cost_usd ?? null;
  const insufficient = me != null && estimate != null && estimate > me.credit_balance_usd;
  return { models, provider, model, setProvider: setSelected, estimate, insufficient };
}

export type ImageModel = ReturnType<typeof useImageModel>;

/** Model selector for images; hidden when only one model is configured. */
export function ImageModelPicker({ options, disabled }: { options: ImageModel; disabled?: boolean }) {
  const t = useT();
  if (options.models.length < 2) {
    return null;
  }
  return (
    <RadioGroup
      disabled={disabled}
      legend={t("model.imageModel")}
      onChange={options.setProvider}
      options={options.models.map((m) => ({ value: m.provider, label: m.label, hint: `~${formatUsd(m.estimated_cost_usd)}` }))}
      value={options.provider}
    />
  );
}

/** Estimated cost of one 5s video clip for the month planner (first video model at its minimum duration). */
export function useMonthVideoEstimate() {
  const pricing = usePricing();
  const model = pricing?.video?.[0];
  return videoEstimate(model, model?.min_duration_seconds ?? 5);
}

export function MediaTypeSelector({ value, onChange, legend, disabled }: {
  value: "text" | "image" | "video";
  onChange: (value: "text" | "image" | "video") => void;
  legend: string;
  disabled?: boolean;
}) {
  const t = useT();
  return (
    <RadioGroup
      disabled={disabled}
      legend={legend}
      onChange={(next) => onChange(next as "text" | "image" | "video")}
      options={[
        { value: "text", label: `📝 ${t("mediaType.text")}` },
        { value: "image", label: `🖼 ${t("mediaType.image")}` },
        { value: "video", label: `🎬 ${t("mediaType.video")}` },
      ]}
      value={value}
    />
  );
}

/** Estimated cost of one image generation (the backend uses its default image provider). */
export function useImageEstimate() {
  const pricing = usePricing();
  const { me } = useMe();
  const model = pricing?.image?.[0];
  const estimate = model?.estimated_cost_usd ?? null;
  const insufficient = me != null && estimate != null && estimate > me.credit_balance_usd;
  return { model, estimate, insufficient };
}

/**
 * Compact text-model selector: a single chip showing the current model and its cost that opens
 * a bottom sheet on phones and a dropdown on larger screens.
 */
export function TextModelPicker({ models, provider, onChange, disabled }: {
  models: ModelPrice[];
  provider: string;
  onChange: (value: string) => void;
  disabled?: boolean;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const panelId = useId();
  const name = useId();
  const buttonRef = useRef<HTMLButtonElement | null>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);
  const current = models.find((m) => m.provider === provider) ?? models[0];

  useEffect(() => {
    if (!open) {
      return undefined;
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setOpen(false);
        buttonRef.current?.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    panelRef.current?.querySelector<HTMLInputElement>("input:checked")?.focus();
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);

  if (models.length === 0 || !current) {
    return null;
  }

  return (
    <div className="relative min-w-0">
      <button
        ref={buttonRef}
        aria-controls={panelId}
        aria-expanded={open}
        aria-haspopup="dialog"
        aria-label={t("model.choose", { model: current.label })}
        className="inline-flex min-h-10 max-w-full items-center gap-2 rounded-full border border-border bg-background px-3 py-1.5 text-xs text-foreground transition-colors hover:border-[var(--accent)] disabled:opacity-60 sm:text-sm"
        disabled={disabled}
        onClick={() => setOpen((value) => !value)}
        type="button"
      >
        <Cpu className="h-3.5 w-3.5 shrink-0 text-[var(--accent)]" />
        <span className="truncate">{current.label}</span>
        <span className="shrink-0 text-foreground/60">~{formatUsd(current.estimated_cost_usd)}</span>
        <ChevronDown className={cn("h-3.5 w-3.5 shrink-0 transition-transform", open && "rotate-180")} />
      </button>
      {open ? (
        <>
          <div aria-hidden="true" className="fixed inset-0 z-[65] bg-black/50 sm:bg-transparent" onClick={() => setOpen(false)} />
          <div
            ref={panelRef}
            aria-label={t("model.textModel")}
            className="fixed inset-x-0 bottom-0 z-[66] max-h-[70dvh] overflow-y-auto overscroll-contain rounded-t-[var(--radius)] border border-border bg-background p-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] shadow-xl sm:absolute sm:inset-x-auto sm:bottom-full sm:left-0 sm:mb-2 sm:max-h-80 sm:w-80 sm:rounded-[var(--radius)] sm:pb-3"
            id={panelId}
            role="dialog"
          >
            <div className="mx-auto mb-2 h-1 w-10 rounded-full bg-border sm:hidden" />
            <fieldset>
              <legend className="mb-2 px-1 text-xs uppercase tracking-wide text-foreground/60">{t("model.textModel")}</legend>
              <div className="space-y-1">
                {models.map((m) => {
                  const checked = m.provider === current.provider;
                  return (
                    <label
                      key={m.provider}
                      className={cn(
                        "flex min-h-11 cursor-pointer items-center gap-3 rounded-[var(--radius-control)] border px-3 py-2 text-sm transition-colors has-[:focus-visible]:outline has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-[var(--accent)]",
                        checked ? "border-[var(--accent)] bg-sidebar" : "border-transparent hover:bg-sidebar",
                      )}
                    >
                      <input
                        checked={checked}
                        className="sr-only"
                        name={name}
                        onChange={() => {
                          onChange(m.provider);
                          setOpen(false);
                          buttonRef.current?.focus();
                        }}
                        onKeyDown={(event) => {
                          if (event.key === "Enter") {
                            event.preventDefault();
                            setOpen(false);
                            buttonRef.current?.focus();
                          }
                        }}
                        type="radio"
                        value={m.provider}
                      />
                      <span className="min-w-0 flex-1 truncate">{m.label}</span>
                      <span className="shrink-0 text-xs text-foreground/60">~{formatUsd(m.estimated_cost_usd)}</span>
                      <Check className={cn("h-4 w-4 shrink-0 text-[var(--accent)]", !checked && "invisible")} />
                    </label>
                  );
                })}
              </div>
            </fieldset>
          </div>
        </>
      ) : null}
    </div>
  );
}

export function useVideoOptions() {
  const pricing = usePricing();
  const { me } = useMe();
  const [selected, setSelected] = useState("");
  const [durationSeconds, setDuration] = useState(5);
  const models = pricing?.video ?? [];
  const provider = models.some((m) => m.provider === selected) ? selected : models[0]?.provider ?? "";
  const model = models.find((m) => m.provider === provider);
  const min = model?.min_duration_seconds ?? 5;
  const max = model?.max_duration_seconds ?? 5;
  const duration = Math.min(Math.max(durationSeconds, min), max);
  const estimate = videoEstimate(model, duration);
  const insufficient = me != null && estimate != null && estimate > me.credit_balance_usd;
  return { models, model, provider, setProvider: setSelected, duration, setDuration, estimate, insufficient };
}

export type VideoOptions = ReturnType<typeof useVideoOptions>;

export function VideoOptionsPicker({ options, disabled }: { options: VideoOptions; disabled?: boolean }) {
  const t = useT();
  const { models, model, provider, setProvider, duration, setDuration } = options;
  if (models.length === 0 || !model) {
    return null;
  }
  const step = Math.max(model.duration_step_seconds, 1);
  const durations: number[] = [];
  for (let d = model.min_duration_seconds; d <= model.max_duration_seconds; d += step) {
    durations.push(d);
  }
  return (
    <div className="space-y-3">
      <RadioGroup
        disabled={disabled}
        legend={t("model.videoModel")}
        onChange={setProvider}
        options={models.map((m) => ({ value: m.provider, label: m.label }))}
        value={provider}
      />
      {durations.length > 1 ? (
        <label className="block text-xs uppercase tracking-wide text-foreground/60">
          {t("model.duration")}
          <select
            className="mt-1.5 block min-h-11 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 text-sm normal-case tracking-normal text-foreground sm:w-40"
            disabled={disabled}
            onChange={(event) => setDuration(Number(event.target.value))}
            value={duration}
          >
            {durations.map((d) => (
              <option key={d} value={d}>{t("model.seconds", { count: d })}</option>
            ))}
          </select>
        </label>
      ) : null}
    </div>
  );
}

export function CostEstimate({ cost, insufficient, compact, label }: { cost: number | null; insufficient?: boolean; compact?: boolean; label?: string }) {
  const t = useT();
  if (cost === null) {
    return null;
  }
  if (compact) {
    return (
      <span
        className={cn(
          "inline-flex items-center gap-1 whitespace-nowrap text-xs",
          insufficient ? "text-[var(--destructive)]" : "text-foreground/60",
        )}
        role="status"
        title={insufficient ? t("cost.notEnoughCredit") : undefined}
      >
        {insufficient ? <AlertTriangle className="h-3.5 w-3.5 shrink-0" /> : null}
        {label ?? t("cost.estimateShort")} {formatUsd(cost)}
        {insufficient ? <span className="sr-only">{t("cost.notEnoughCredit")}</span> : null}
      </span>
    );
  }
  return (
    <div className="text-sm" role="status">
      <p className="font-medium text-foreground">{label ?? t("cost.estimate")}: {formatUsd(cost)}</p>
      {insufficient ? (
        <p className="mt-1 flex items-center gap-1.5 text-[var(--destructive)]">
          <AlertTriangle className="h-4 w-4 shrink-0" /> {t("cost.notEnoughCredit")}
        </p>
      ) : null}
    </div>
  );
}
