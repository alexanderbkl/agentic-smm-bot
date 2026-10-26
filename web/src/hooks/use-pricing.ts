"use client";

import { useEffect, useState } from "react";
import { apiFetch } from "@/lib/api";
import type { PricingMatrix, VideoModelPrice } from "@/types/api";

let cached: PricingMatrix | null = null;
let inflight: Promise<PricingMatrix> | null = null;

function loadPricing(): Promise<PricingMatrix> {
  if (cached) {
    return Promise.resolve(cached);
  }
  inflight ??= apiFetch<PricingMatrix>("/pricing-matrix")
    .then((matrix) => {
      cached = { text: matrix.text ?? [], image: matrix.image ?? [], video: matrix.video ?? [] };
      return cached;
    })
    .finally(() => {
      inflight = null;
    });
  return inflight;
}

export function usePricing() {
  const [pricing, setPricing] = useState<PricingMatrix | null>(cached);

  useEffect(() => {
    let active = true;
    loadPricing()
      .then((matrix) => active && setPricing(matrix))
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, []);

  return pricing;
}

export function videoEstimate(model: VideoModelPrice | undefined, durationSeconds: number): number | null {
  if (!model) {
    return null;
  }
  const base = model.price_per_second_usd * durationSeconds + model.per_input_image_usd;
  return base * (1 + model.markup_percent / 100);
}

export function formatUsd(value: number | null | undefined): string {
  if (value === null || value === undefined) {
    return "—";
  }
  return `$${value < 0.1 ? value.toFixed(3) : value.toFixed(2)}`;
}
