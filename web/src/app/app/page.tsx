import type { Metadata } from "next";
import { ContentEngine } from "@/components/content-engine";

// The app itself. Kept out of search results; the marketing page lives at /.
export const metadata: Metadata = {
  title: "Content Engine — Agentic SMM",
  robots: { index: false, follow: false },
};

export default function AppHomePage() {
  return <ContentEngine />;
}
