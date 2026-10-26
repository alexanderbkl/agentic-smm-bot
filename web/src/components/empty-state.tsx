import { FolderOpenDot } from "lucide-react";

export function EmptyState() {
  return (
    <div className="flex min-h-[50dvh] flex-col items-center justify-center rounded-[var(--radius)] border border-dashed border-border bg-sidebar px-4 py-8 text-center sm:px-8">
      <FolderOpenDot className="h-10 w-10 text-foreground/40" />
      <h2 className="mt-4 text-xl font-semibold text-foreground">Select a client to start creating</h2>
      <p className="mt-2 max-w-md text-sm text-foreground/65">
        Choose a client from the sidebar or create a new one to generate post ideas, drafts, images, and videos.
      </p>
    </div>
  );
}
