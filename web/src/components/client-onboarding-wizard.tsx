"use client";

import { useMemo, useState } from "react";
import { LoaderCircle, X } from "lucide-react";
import { useClient } from "@/contexts/client-context";
import { useT } from "@/contexts/i18n-context";
import { useToast } from "@/contexts/toast-context";
import { ApiError } from "@/lib/api";
import { cn } from "@/lib/utils";
import type { ClientPayload } from "@/types/api";

const steps = [
  { key: "name", label: "wizard.name", placeholder: "wizard.namePlaceholder" },
  { key: "material", label: "wizard.material", placeholder: "wizard.materialPlaceholder" },
  { key: "goals", label: "wizard.goals", placeholder: "wizard.goalsPlaceholder" },
  { key: "platform", label: "wizard.platform", placeholder: "wizard.platformPlaceholder" },
  { key: "language", label: "wizard.language", placeholder: "wizard.languagePlaceholder" },
] as const;

type StepKey = (typeof steps)[number]["key"];

const initialValues: ClientPayload = {
  name: "",
  material: "",
  goals: "",
  platform: "",
  language: "",
};

export function ClientOnboardingWizard({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { createClient, refreshClients } = useClient();
  const { notify } = useToast();
  const t = useT();
  const [stepIndex, setStepIndex] = useState(0);
  const [values, setValues] = useState<ClientPayload>(initialValues);
  const [error, setError] = useState<string | null>(null);
  const [isSubmitting, setIsSubmitting] = useState(false);

  const currentStep = steps[stepIndex];
  const currentValue = values[currentStep.key];
  const isLastStep = stepIndex === steps.length - 1;

  const isValid = useMemo(() => currentValue.trim().length > 0, [currentValue]);

  const closeAndReset = () => {
    setStepIndex(0);
    setValues(initialValues);
    setError(null);
    setIsSubmitting(false);
    onClose();
  };

  const updateValue = (key: StepKey, value: string) => {
    setValues((current) => ({ ...current, [key]: value }));
    setError(null);
  };

  const handleNext = async () => {
    if (!isValid) {
      setError(t("wizard.required", { field: t(currentStep.label) }));
      return;
    }

    if (!isLastStep) {
      setStepIndex((current) => current + 1);
      return;
    }

    try {
      setIsSubmitting(true);
      setError(null);
      await createClient(values);
      await refreshClients();
      notify(t("wizard.created"), "success");
      closeAndReset();
    } catch (caughtError) {
      const message = caughtError instanceof ApiError ? caughtError.message : t("wizard.createFailed");
      setError(message);
    } finally {
      setIsSubmitting(false);
    }
  };

  if (!open) {
    return null;
  }

  return (
    <div className="fixed inset-0 z-[60] flex items-end justify-center bg-black/50 p-0 sm:items-center sm:p-4">
      <div className="max-h-[100dvh] w-full max-w-xl overflow-y-auto overscroll-contain rounded-t-[var(--radius)] border border-border bg-background p-4 pb-[max(1rem,env(safe-area-inset-bottom))] sm:rounded-[var(--radius)] sm:p-6">
        <div className="mb-6 flex items-start justify-between gap-4">
          <div>
            <h2 className="text-xl font-semibold text-foreground">{t("wizard.title")}</h2>
            <p className="mt-1 text-sm text-foreground/70">{t("wizard.step", { n: stepIndex + 1, total: steps.length })}</p>
          </div>
          <button
            aria-label={t("common.close")}
            className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-[var(--radius-control)] border border-border text-foreground/70 transition-colors hover:bg-sidebar hover:text-foreground"
            onClick={closeAndReset}
            type="button"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="mb-6 flex gap-2">
          {steps.map((step, index) => (
            <div
              key={step.key}
              className={cn(
                "h-2 flex-1 rounded-full border border-border",
                index <= stepIndex ? "bg-[var(--accent)]" : "bg-sidebar",
              )}
            />
          ))}
        </div>

        <label className="block text-sm font-medium text-foreground" htmlFor={currentStep.key}>
          {t(currentStep.label)}
        </label>
        <textarea
          className="mt-2 min-h-32 w-full rounded-[var(--radius-control)] border border-border bg-input px-3 py-2 text-base sm:text-sm text-foreground outline-none transition-colors focus:border-[var(--accent)]"
          id={currentStep.key}
          onChange={(event) => updateValue(currentStep.key, event.target.value)}
          placeholder={t(currentStep.placeholder)}
          value={currentValue}
        />

        {error ? <p className="mt-3 text-sm text-[var(--destructive)]">{error}</p> : null}

        <div className="mt-6 flex items-center justify-between gap-3">
          <button
            className="min-h-11 rounded-[var(--radius-control)] border border-border px-4 py-2 text-sm text-foreground transition-colors hover:bg-sidebar disabled:opacity-50"
            disabled={stepIndex === 0 || isSubmitting}
            onClick={() => setStepIndex((current) => current - 1)}
            type="button"
          >
            {t("common.back")}
          </button>
          <button
            className="inline-flex min-h-11 items-center gap-2 rounded-[var(--radius-control)] bg-[var(--accent)] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
            disabled={!isValid || isSubmitting}
            onClick={() => void handleNext()}
            type="button"
          >
            {isSubmitting ? <LoaderCircle className="h-4 w-4 animate-spin" /> : null}
            {isLastStep ? t("wizard.create") : t("common.next")}
          </button>
        </div>
      </div>
    </div>
  );
}
