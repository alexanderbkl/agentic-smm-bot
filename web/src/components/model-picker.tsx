"use client";

import { useState } from "react";
import { AlertTriangle } from "lucide-react";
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
  return (
    <fieldset className="min-w-0" disabled={disabled}>
      <legend className="mb-1.5 text-xs uppercase tracking-wide text-foreground/55">{legend}</legend>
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
              name={legend}
              onChange={() => onChange(option.value)}
              type="radio"
              value={option.value}
            />
            <span>{option.label}</span>
            {option.hint ? <span className="text-xs text-foreground/55">{option.hint}</span> : null}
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
  return { models, provider, setProvider: setSelected, estimate: model?.estimated_cost_usd ?? null };
}

export function TextModelPicker({ models, provider, onChange, disabled }: {
  models: ModelPrice[];
  provider: string;
  onChange: (value: string) => void;
  disabled?: boolean;
}) {
  if (models.length === 0) {
    return null;
  }
  return (
    <RadioGroup
      disabled={disabled}
      legend="Text model"
      onChange={onChange}
      options={models.map((m) => ({ value: m.provider, label: m.label, hint: `~${formatUsd(m.estimated_cost_usd)}` }))}
      value={provider}
    />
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
        legend="Video model"
        onChange={setProvider}
        options={models.map((m) => ({ value: m.provider, label: m.label }))}
        value={provider}
      />
      {durations.length > 1 ? (
        <label className="block text-xs uppercase tracking-wide text-foreground/55">
          Duration
          <select
            className="mt-1.5 block min-h-11 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 text-sm normal-case tracking-normal text-foreground sm:w-40"
            disabled={disabled}
            onChange={(event) => setDuration(Number(event.target.value))}
            value={duration}
          >
            {durations.map((d) => (
              <option key={d} value={d}>{d} seconds</option>
            ))}
          </select>
        </label>
      ) : null}
    </div>
  );
}

export function CostEstimate({ cost, insufficient }: { cost: number | null; insufficient?: boolean }) {
  if (cost === null) {
    return null;
  }
  return (
    <div className="text-sm" role="status">
      <p className="font-medium text-foreground">Estimated cost: {formatUsd(cost)}</p>
      {insufficient ? (
        <p className="mt-1 flex items-center gap-1.5 text-[var(--destructive)]">
          <AlertTriangle className="h-4 w-4 shrink-0" /> Not enough credit
        </p>
      ) : null}
    </div>
  );
}
