import type { Metadata } from "next";
import Link from "next/link";
import { PublicPage } from "@/components/public-page";
import { BOT_URL, BOT_USERNAME } from "@/lib/public-routes";

export const metadata: Metadata = { title: "Documentation – Agentic SMM" };

export default function DocsPage() {
  return (
    <PublicPage title="Documentation" subtitle="What Agentic SMM can do">
      <p>
        Agentic SMM helps you create and publish social media content with AI. It has two parts that share the same data:
      </p>
      <ul>
        <li><Link href="/docs/telegram"><strong>Telegram bot</strong></Link> — the main interface: manage clients, generate posts, images and videos, connect Instagram/TikTok, publish and schedule.</li>
        <li><Link href="/docs/web"><strong>Web app</strong></Link> — a browser workspace for the same clients and content, including a gallery and usage overview.</li>
      </ul>
      <h2>Getting started</h2>
      <ul>
        <li>Open <a href={BOT_URL} rel="noopener noreferrer" target="_blank">@{BOT_USERNAME}</a> on Telegram and send <code>/start</code>.</li>
        <li>Create a client, then use <strong>Generate Content</strong>.</li>
        <li>To use the web app, tap <strong>🌐 Web UI Login</strong> in the bot and open the one-time link.</li>
      </ul>
      <p>See also our <Link href="/terms">Terms of Service</Link> and <Link href="/privacy">Privacy Policy</Link>.</p>
    </PublicPage>
  );
}
