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
  async rewrites() {
    const backend = (
      process.env.API_PROXY_TARGET ??
      process.env.NEXT_PUBLIC_API_BASE_URL ??
      "http://localhost:8080"
    ).replace(/\/+$/, "");
    return [{ source: "/api/v1/:path*", destination: `${backend}/api/v1/:path*` }];
  },
};

// fumadocs-mdx compiles content/docs/**/*.mdx and generates .source/.
export default createMDX()(nextConfig);
