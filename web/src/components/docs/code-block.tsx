"use client";

import { useRef, useState } from "react";
import { Check, Copy } from "lucide-react";

type PreProps = React.ComponentProps<"pre"> & { title?: string; "data-language"?: string };

/** Shiki-highlighted <pre> (from rehype-code) with an optional title and a copy-to-clipboard button. */
export function CodeBlock({ title, children, className, ...props }: PreProps) {
  const ref = useRef<HTMLPreElement>(null);
  const [copied, setCopied] = useState(false);
  const language = props["data-language"];

  const copy = async () => {
    const text = ref.current?.innerText ?? "";
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard API unavailable (e.g. insecure context); nothing to do.
    }
  };

  return (
    <figure className="relative my-5 overflow-hidden rounded-[var(--radius)] border border-border bg-sidebar">
      {title ? (
        <figcaption className="flex items-center justify-between border-b border-border px-4 py-2 text-xs text-foreground/60">
          <span>{title}</span>
          {language ? <span className="font-mono uppercase">{language}</span> : null}
        </figcaption>
      ) : null}
      <button
        aria-label={copied ? "Copied" : "Copy code"}
        className={`absolute right-2 ${title ? "top-11" : "top-2"} rounded-[var(--radius-control)] border border-border bg-background/90 p-1.5 text-foreground/60 hover:text-foreground`}
        onClick={copy}
        type="button"
      >
        {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
      </button>
      <pre {...props} className={`overflow-x-auto py-3 pr-12 pl-4 text-[13px] leading-6 ${className ?? ""}`} ref={ref}>
        {children}
      </pre>
    </figure>
  );
}
