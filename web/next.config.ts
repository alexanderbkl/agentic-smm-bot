import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  /* config options here */
  // Produces a minimal, self-contained server bundle (.next/standalone)
  // that can be copied to and run on the VPS without reinstalling
  // node_modules there. See .github/workflows/deploy.yml.
  output: "standalone",
};

export default nextConfig;
