import type { Metadata } from "next";
import { PublicPage } from "@/components/public-page";
import { BOT_USERNAME, CONTACT_EMAIL } from "@/lib/public-routes";

export const metadata: Metadata = { title: "Terms of Service – Agentic SMM" };

export default function TermsPage() {
  return (
    <PublicPage title="Terms of Service" subtitle="Last updated: October 2026">
      <p>
        These Terms govern your use of Agentic SMM, a social media management service made up of the Telegram bot @{BOT_USERNAME} and its companion web app (together, the &ldquo;Service&rdquo;). By using the Service you agree to these Terms.
      </p>
      <h2>1. The Service</h2>
      <p>
        The Service helps you plan, generate (text, images and video with AI providers) and publish social media content for your clients or brands. It can publish to third-party platforms such as Instagram and TikTok when you connect an account.
      </p>
      <h2>2. Your account and connected platforms</h2>
      <ul>
        <li>You must be able to form a binding contract and be authorized to manage every social account you connect.</li>
        <li>Connecting a TikTok or Instagram account authorizes the Service to publish content to that account on your instruction, using the permissions you approve (for TikTok: basic profile information and video publishing).</li>
        <li>You can disconnect an account at any time by revoking access in the platform&apos;s settings or by asking us to delete it.</li>
        <li>You are responsible for keeping your Telegram account and login links secure.</li>
      </ul>
      <h2>3. Your content</h2>
      <p>
        You retain ownership of the content you provide and the content generated for you. You grant us a limited licence to process, store and transmit it to publish on your behalf. You are solely responsible for what you publish and must have the rights to it.
      </p>
      <h2>4. Acceptable use</h2>
      <ul>
        <li>No unlawful, infringing, deceptive, hateful, harassing or sexually exploitative content.</li>
        <li>No spam, platform manipulation or attempts to bypass the rules or rate limits of Telegram, TikTok, Instagram or other connected platforms.</li>
        <li>You must comply with the terms of every connected platform, including the TikTok Terms of Service and Community Guidelines and Meta&apos;s Platform Terms.</li>
      </ul>
      <h2>5. AI-generated content</h2>
      <p>
        Generated text, images and videos may be inaccurate or similar to other output. Review everything before publishing. Some features consume credits or incur costs shown in the bot before you confirm.
      </p>
      <h2>6. Availability and changes</h2>
      <p>
        The Service is provided &ldquo;as is&rdquo;, without warranties. Third-party platforms may change or restrict their APIs, which can affect publishing. We may modify or discontinue features and may suspend accounts that violate these Terms.
      </p>
      <h2>7. Limitation of liability</h2>
      <p>
        To the maximum extent permitted by law, we are not liable for indirect or consequential damages, lost profits, or actions taken by third-party platforms (such as removed posts or restricted accounts).
      </p>
      <h2>8. Contact</h2>
      <p>Questions: <a href={`mailto:${CONTACT_EMAIL}`}>{CONTACT_EMAIL}</a>.</p>
    </PublicPage>
  );
}
