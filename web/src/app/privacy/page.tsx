import type { Metadata } from "next";
import { PublicPage } from "@/components/public-page";
import { BOT_USERNAME, CONTACT_EMAIL } from "@/lib/public-routes";

export const metadata: Metadata = { title: "Privacy Policy – Agentic SMM" };

export default function PrivacyPage() {
  return (
    <PublicPage title="Privacy Policy" subtitle="Last updated: October 2026">
      <p>
        This policy explains what data Agentic SMM (the Telegram bot @{BOT_USERNAME} and its web app) collects, why, and the choices you have.
      </p>
      <h2>Data we collect</h2>
      <ul>
        <li><strong>Telegram data:</strong> your Telegram user ID, username, first name, language, and the messages you send to the bot.</li>
        <li><strong>Client and content data:</strong> client profiles, goals, drafts, and the images and videos you upload or generate.</li>
        <li><strong>Connected platform data:</strong> for TikTok, your TikTok <code>open_id</code> and OAuth access and refresh tokens; for Instagram, your account ID and access token. We do not receive your TikTok or Instagram passwords.</li>
        <li><strong>Usage data:</strong> generation costs, credit balance and payment records (Telegram Stars) needed to run the Service.</li>
        <li><strong>Web analytics:</strong> aggregate, non-identifying usage data (for example which pages are visited) collected via Google Analytics to help us understand and improve the web app.</li>
      </ul>
      <h2>How we use it</h2>
      <ul>
        <li>To provide the Service: generating content and publishing it to the accounts you connect, at your request.</li>
        <li>To keep connections working (for example refreshing TikTok tokens and warning you before they expire).</li>
        <li>To prevent abuse and provide support.</li>
      </ul>
      <p>We do not sell your data and do not use TikTok or Instagram data for advertising.</p>
      <h2>Sharing</h2>
      <p>
        Data is shared only with processors needed to operate the Service: AI providers (to generate text, images and video from your prompts), cloud storage that hosts media so platforms can fetch it, and the social platforms you choose to publish to. Content you publish becomes public according to the platform&apos;s settings.
      </p>
      <h2>Retention and deletion</h2>
      <p>
        We keep your data while your account is active. You can delete clients, posts and media in the bot, revoke our access in TikTok (Settings → Security &amp; permissions) or Instagram/Meta settings at any time, and request full deletion of your data by emailing us. Tokens are removed when you disconnect or delete the client.
      </p>
      <h2>Security</h2>
      <p>Access tokens are stored in our database and used only to call the platform APIs on your behalf. Web logins use short-lived, one-time links issued by the bot.</p>
      <h2>Your rights</h2>
      <p>Depending on where you live you may have the right to access, correct, export or delete your data. Contact us to exercise them.</p>
      <h2>Contact</h2>
      <p><a href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a></p>
    </PublicPage>
  );
}
