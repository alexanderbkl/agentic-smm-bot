"use client";

import { useEffect, useRef } from "react";
import { ArrowUp } from "lucide-react";
import { useT } from "@/contexts/i18n-context";

type MessageComposerProps = {
  disabled?: boolean;
  submitDisabled?: boolean;
  /** Allows submitting with an empty text (e.g. when an image is attached). */
  allowEmpty?: boolean;
  isSubmitting?: boolean;
  onChange: (value: string) => void;
  onSubmit: () => void;
  value: string;
  placeholder?: string;
  submitLabel?: string;
  /** Extra controls rendered before the textarea (e.g. an attachment button). */
  leading?: React.ReactNode;
  /** Content rendered above the input row (e.g. an attachment preview). */
  header?: React.ReactNode;
};

export function MessageComposer({ disabled, submitDisabled, allowEmpty, isSubmitting, onChange, onSubmit, value, placeholder, submitLabel, leading, header }: MessageComposerProps) {
  const t = useT();
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);

  useEffect(() => {
    const element = textareaRef.current;
    if (!element) {
      return;
    }

    element.style.height = "0px";
    element.style.height = `${Math.min(element.scrollHeight, 160)}px`;
  }, [value]);

  const label = submitLabel ?? t("composer.submit");

  return (
    <div className="sticky bottom-0 rounded-[var(--radius)] border border-border bg-background p-2 sm:p-3">
      {header}
      <div className="flex items-end gap-2 sm:gap-3">
        {leading}
        <textarea
          ref={textareaRef}
          aria-label={placeholder ?? t("composer.placeholder")}
          className="max-h-40 min-h-[48px] min-w-0 flex-1 resize-none overflow-y-auto rounded-[var(--radius-control)] border border-border bg-input px-3 py-2.5 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] disabled:opacity-60 sm:min-h-[52px] sm:py-3 sm:text-sm"
          disabled={disabled}
          onChange={(event) => onChange(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter" && !event.shiftKey) {
              event.preventDefault();
              onSubmit();
            }
          }}
          placeholder={placeholder ?? t("composer.placeholder")}
          rows={1}
          value={value}
        />
        <button
          aria-label={label}
          className="inline-flex h-12 w-12 shrink-0 items-center justify-center rounded-[var(--radius-control)] bg-[var(--accent)] text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60 sm:h-[52px] sm:w-[52px]"
          disabled={disabled || submitDisabled || (!allowEmpty && value.trim().length === 0)}
          onClick={onSubmit}
          title={label}
          type="button"
        >
          <ArrowUp className={isSubmitting ? "h-4 w-4 animate-pulse" : "h-4 w-4"} />
        </button>
      </div>
    </div>
  );
}
