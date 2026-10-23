import type { Metadata } from "next";
import { PublicPage } from "@/components/public-page";
import { BOT_URL, BOT_USERNAME, CONTACT_EMAIL, CONTACT_TELEGRAM } from "@/lib/public-routes";

export const metadata: Metadata = { title: "Telegram bot docs – Agentic SMM" };

export default function TelegramDocsPage() {
  return (
    <PublicPage title="Telegram bot" subtitle={`Features of @${BOT_USERNAME}`}>
      <p>
        <a href={BOT_URL} rel="noopener noreferrer" target="_blank">Open the bot</a> and send <code>/start</code>. Everything is driven by menu buttons; send <code>/cancel</code> to stop any step-by-step flow.
      </p>
      <h2>Clients</h2>
      <ul>
        <li>Create, edit, view and delete clients (name, material, goals, main platform, language).</li>
        <li>Each client has its own menu, posts, images and videos, and connected social accounts.</li>
        <li>The client profile shows whether Instagram and TikTok are connected and when TikTok access expires.</li>
      </ul>
      <h2>Content generation</h2>
      <ul>
        <li>Generate post copy with your chosen LLM provider, save drafts and review them.</li>
        <li>Content plans for a client over a period.</li>
        <li>AI images: from a prompt, from your example photos, or by editing a photo.</li>
        <li>AI videos (image-to-video) for Reels/Shorts/TikTok.</li>
        <li>Costs are shown before you confirm.</li>
      </ul>
      <h2>Publishing</h2>
      <ul>
        <li><strong>Instagram</strong> via the Meta Graph API — requires a Business/Creator account; the bot guides you and can put you in touch with the developer to be added to the Meta app.</li>
        <li><strong>TikTok</strong> via Login Kit + Content Posting API — tap <em>Connect TikTok</em>, authorize in the browser, and the bot confirms. Tokens renew automatically and the bot warns you before the connection expires (about once a year).</li>
        <li>Publish now or schedule a post for later.</li>
      </ul>
      <h2>Account</h2>
      <ul>
        <li>Languages: English, Spanish, Russian, German (<code>/language</code>).</li>
        <li>Credits, usage and payments with Telegram Stars; referrals and withdrawals.</li>
        <li><strong>🌐 Web UI Login</strong> (<code>/weblogin</code>) sends a one-time link to the web app.</li>
        <li>Support: contact us from the bot, by email at {CONTACT_EMAIL} or on Telegram @{CONTACT_TELEGRAM}.</li>
      </ul>
    </PublicPage>
  );
}
