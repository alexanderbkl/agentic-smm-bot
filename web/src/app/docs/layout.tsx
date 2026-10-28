import { DocsShell } from "@/components/docs/docs-shell";
import { flattenTree, source } from "@/lib/docs-source";

export default function DocsLayout({ children }: { children: React.ReactNode }) {
  return <DocsShell entries={flattenTree(source.pageTree.children)}>{children}</DocsShell>;
}
