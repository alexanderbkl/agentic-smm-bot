import type { Metadata } from "next";
import { PublicPage } from "@/components/public-page";

export const metadata: Metadata = { title: "Web app docs – Agentic SMM" };

export default function WebDocsPage() {
  return (
    <PublicPage title="Web app" subtitle="Features of the browser workspace">
      <p>
        The web app is a companion to the Telegram bot and uses the same account, clients and credits. Log in from the bot with <strong>🌐 Web UI Login</strong>; the one-time link signs you in without a password.
      </p>
      <h2>Workspace</h2>
      <ul>
        <li>Client switcher and onboarding wizard to create and edit clients.</li>
        <li>Content engine: write a prompt, generate several post variations, then save or publish the ones you like.</li>
        <li>Publishing and scheduling to connected Instagram and TikTok accounts.</li>
      </ul>
      <h2>Gallery</h2>
      <ul>
        <li>Browse and manage generated images and videos per client.</li>
        <li>Generate new media and attach it to posts.</li>
      </ul>
      <h2>Usage</h2>
      <ul>
        <li>See your credit balance and a ledger of generation costs.</li>
      </ul>
      <h2>Admin</h2>
      <ul>
        <li>Admins can list users and adjust credit.</li>
      </ul>
      <p>Connecting Instagram or TikTok is done in the Telegram bot (<em>client → Connect</em>).</p>
    </PublicPage>
  );
}
