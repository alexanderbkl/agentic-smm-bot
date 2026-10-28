import { defineConfig, defineDocs } from "fumadocs-mdx/config";

// Developer docs under content/docs, rendered at /docs (see src/lib/docs-source.ts).
export const docs = defineDocs({
  dir: "content/docs",
  docs: {
    // Exposes page.data.getText("processed") for /llms-full.txt.
    postprocess: { includeProcessedMarkdown: true },
  },
});

export default defineConfig({
  mdxOptions: {
    rehypeCodeOptions: {
      themes: { light: "github-light", dark: "github-dark" },
    },
  },
});
