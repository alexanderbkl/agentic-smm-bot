import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { ChevronLeft, ChevronRight } from "lucide-react";
import { getMDXComponents } from "@/components/docs/mdx-components";
import { DOCS_SITE_NAME, getNeighbours, source, type DocsPage } from "@/lib/docs-source";
import { getSiteUrl } from "@/lib/site-url";

type Props = { params: Promise<{ slug?: string[] }> };

export function generateStaticParams() {
  return source.generateParams();
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug } = await params;
  const page = source.getPage(slug);
  if (!page) notFound();
  const url = `${getSiteUrl()}${page.url}`;
  const title = page.url === "/docs" ? `Documentation – ${DOCS_SITE_NAME}` : `${page.data.title} – ${DOCS_SITE_NAME}`;
  const description = page.data.description;
  return {
    title,
    description,
    alternates: { canonical: url, types: { "application/json": `${getSiteUrl()}/openapi.json`, "text/markdown": `${getSiteUrl()}/llms-full.txt` } },
    openGraph: { type: "article", url, title, description, siteName: DOCS_SITE_NAME, locale: "en_US" },
    twitter: { card: "summary", title, description },
    robots: { index: true, follow: true },
  };
}

function jsonLd(page: DocsPage) {
  const base = getSiteUrl();
  const url = `${base}${page.url}`;
  const crumbs = [{ name: "Docs", url: `${base}/docs` }, ...(page.url === "/docs" ? [] : [{ name: page.data.title, url }])];
  return {
    "@context": "https://schema.org",
    "@graph": [
      {
        "@type": "WebAPI",
        "@id": `${base}/docs#api`,
        name: "Agentic SMM REST API",
        description:
          "REST API for an AI social media manager: clients, AI post ideas, images, videos, Instagram/TikTok/LinkedIn publishing and scheduling. Authenticate with a Bearer smm_live_ API token.",
        documentation: `${base}/docs`,
        termsOfService: `${base}/terms`,
        endpointUrl: `${base}/api/v1`,
        endpointDescription: `${base}/openapi.json`,
        provider: { "@type": "Organization", name: "Agentic SMM", url: base },
      },
      {
        "@type": "TechArticle",
        "@id": `${url}#article`,
        headline: page.data.title,
        description: page.data.description,
        url,
        mainEntityOfPage: url,
        inLanguage: "en",
        proficiencyLevel: "Beginner",
        about: { "@id": `${base}/docs#api` },
        isPartOf: { "@type": "WebSite", name: DOCS_SITE_NAME, url: `${base}/docs` },
      },
      {
        "@type": "BreadcrumbList",
        itemListElement: crumbs.map((c, i) => ({ "@type": "ListItem", position: i + 1, name: c.name, item: c.url })),
      },
    ],
  };
}

export default async function DocsPageRoute({ params }: Props) {
  const { slug } = await params;
  const page = source.getPage(slug);
  if (!page) notFound();
  const MDX = page.data.body;
  const toc = page.data.toc.filter((t) => t.depth <= 3);
  const { previous, next } = getNeighbours(page.url);

  return (
    <div className="flex gap-10">
      <article className="min-w-0 max-w-3xl flex-1">
        <script
          dangerouslySetInnerHTML={{ __html: JSON.stringify(jsonLd(page)).replace(/</g, "\\u003c") }}
          type="application/ld+json"
        />
        <header className="mb-8 border-b border-border pb-6">
          <h1 className="text-3xl font-semibold tracking-tight">{page.data.title}</h1>
          {page.data.description ? <p className="mt-3 text-base text-foreground/60">{page.data.description}</p> : null}
        </header>
        <div className="docs-prose">
          <MDX components={getMDXComponents()} />
        </div>
        {previous || next ? (
          <nav aria-label="Pagination" className="mt-12 grid gap-3 border-t border-border pt-6 text-sm sm:grid-cols-2">
            {previous && previous.type === "page" ? (
              <Link className="rounded-[var(--radius)] border border-border p-3 hover:border-[var(--accent)]" href={previous.url} rel="prev">
                <span className="flex items-center gap-1 text-xs text-foreground/50"><ChevronLeft className="h-3 w-3" /> Previous</span>
                <span className="font-medium">{previous.name}</span>
              </Link>
            ) : <span />}
            {next && next.type === "page" ? (
              <Link className="rounded-[var(--radius)] border border-border p-3 text-right hover:border-[var(--accent)]" href={next.url} rel="next">
                <span className="flex items-center justify-end gap-1 text-xs text-foreground/50">Next <ChevronRight className="h-3 w-3" /></span>
                <span className="font-medium">{next.name}</span>
              </Link>
            ) : null}
          </nav>
        ) : null}
      </article>
      {toc.length > 0 ? (
        <aside className="sticky top-24 hidden max-h-[calc(100dvh-8rem)] w-52 shrink-0 self-start overflow-y-auto xl:block">
          <nav aria-label="On this page" className="text-sm">
            <p className="mb-2 text-xs font-semibold uppercase tracking-wide text-foreground/50">On this page</p>
            <ul className="space-y-1.5">
              {toc.map((item) => (
                <li className={item.depth >= 3 ? "pl-3" : ""} key={item.url}>
                  <a className="text-foreground/60 hover:text-foreground" href={item.url}>{item.title}</a>
                </li>
              ))}
            </ul>
          </nav>
        </aside>
      ) : null}
    </div>
  );
}
