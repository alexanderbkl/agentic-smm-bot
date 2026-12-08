import type { NextConfig } from "next";
import { createMDX } from "fumadocs-mdx/next";

const nextConfig: NextConfig = {
  /* config options here */
  // Produces a minimal, self-contained server bundle (.next/standalone)
  // that can be copied to and run on the VPS without reinstalling
  // node_modules there. See .github/workflows/deploy.yml.
  output: "standalone",
  // Proxy API calls through Next so the browser only talks to the (HTTPS)
  // site origin; the backend may be plain HTTP. Evaluated at build time.
  //
  // This proxy forwards at most experimental.proxyClientMaxBodySize (10 MB)
  // of a request body and silently drops the rest, so the backend then waits
  // for bytes that never arrive. Raising the limit makes Next buffer bodies
  // in memory, so large uploads are chunked instead (src/lib/video-upload.ts).
  async rewrites() {
    const backend = (
      process.env.API_PROXY_TARGET ??
      process.env.NEXT_PUBLIC_API_BASE_URL ??
      "http://localhost:8080"
    ).replace(/\/+$/, "");
    return [{ source: "/api/v1/:path*", destination: `${backend}/api/v1/:path*` }];
  },
  // The pixel hero started life at /impact-design-test. It is the homepage now,
  // so the old URL redirects rather than rendering a duplicate of `/`.
  async redirects() {
    return [{ source: "/impact-design-test", destination: "/", permanent: true }];
  },
};

// fumadocs-mdx compiles content/docs/**/*.mdx and generates .source/.
export default createMDX()(nextConfig);
