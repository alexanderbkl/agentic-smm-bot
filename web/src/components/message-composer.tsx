"use client";

import { useEffect, useRef } from "react";
import { ArrowUp } from "lucide-react";

type MessageComposerProps = {
  disabled?: boolean;
  submitDisabled?: boolean;
  isSubmitting?: boolean;
  onChange: (value: string) => void;
  onSubmit: () => void;
  value: string;
};

export function MessageComposer({ disabled, submitDisabled, isSubmitting, onChange, onSubmit, value }: MessageComposerProps) {
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);

  useEffect(() => {
    const element = textareaRef.current;
    if (!element) {
      return;
    }

    element.style.height = "0px";
    element.style.height = `${Math.min(element.scrollHeight, 160)}px`;
  }, [value]);

  return (
    <div className="sticky bottom-0 rounded-[var(--radius)] border border-border bg-background p-2 sm:p-3">
      <div className="flex items-end gap-2 sm:gap-3">
        <textarea
          ref={textareaRef}
          className="max-h-40 min-h-[52px] flex-1 resize-none overflow-y-auto rounded-[var(--radius-control)] border border-border bg-input px-3 py-3 text-base text-foreground outline-none transition-colors focus:border-[var(--accent)] disabled:opacity-60 sm:text-sm"
          disabled={disabled}
          onChange={(event) => onChange(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter" && !event.shiftKey) {
              event.preventDefault();
              onSubmit();
            }
          }}
          placeholder="Describe what to post about…"
          rows={1}
          value={value}
        />
        <button
          aria-label="Generate ideas"
          className="inline-flex h-[52px] w-[52px] shrink-0 items-center justify-center rounded-[var(--radius-control)] bg-[var(--accent)] text-white transition-colors hover:bg-[var(--accent-hover)] disabled:opacity-60"
          disabled={disabled || submitDisabled || value.trim().length === 0}
          onClick={onSubmit}
          type="button"
        >
          <ArrowUp className={isSubmitting ? "h-4 w-4 animate-pulse" : "h-4 w-4"} />
        </button>
      </div>
    </div>
  );
}
