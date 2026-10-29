import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

/** Adds the pulsing highlight ring that directs the viewer's eye in the Stage. */
export function TutorialFocus({ children, active = true, className }: { children: ReactNode; active?: boolean; className?: string }) {
  return <div className={cn("rounded-[var(--radius-control)]", active && "tutorial-focus", className)}>{children}</div>;
}
