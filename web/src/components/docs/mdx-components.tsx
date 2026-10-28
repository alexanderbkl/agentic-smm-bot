import Link from "next/link";
import type { MDXComponents } from "mdx/types";
import { Callout } from "@/components/docs/callout";
import { CodeBlock } from "@/components/docs/code-block";

function MdxLink({ href = "", children, ...props }: React.ComponentProps<"a">) {
  if (href.startsWith("/") && !/\.(json|txt)$/.test(href.split("#")[0])) {
    return <Link href={href} {...props}>{children}</Link>;
  }
  const external = /^https?:\/\//.test(href);
  return (
    <a href={href} {...props} {...(external ? { rel: "noopener noreferrer", target: "_blank" } : {})}>
      {children}
    </a>
  );
}

/** Components available to (and overriding elements in) docs MDX. */
export function getMDXComponents(overrides?: MDXComponents): MDXComponents {
  return {
    a: MdxLink,
    pre: (props) => <CodeBlock {...props} />,
    table: (props) => (
      <div className="my-5 overflow-x-auto rounded-[var(--radius)] border border-border">
        <table {...props} />
      </div>
    ),
    Callout,
    ...overrides,
  };
}
