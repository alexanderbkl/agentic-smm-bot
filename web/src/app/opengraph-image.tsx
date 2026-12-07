import { ImageResponse } from "next/og";

export const alt = "Agentic SMM — your whole social pipeline, run by an AI agent";
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

// Social share card used for og:image / twitter:image when the landing page
// is shared (Telegram, X, LinkedIn).
export default async function OpengraphImage() {
  return new ImageResponse(
    (
      <div
        style={{
          width: "100%",
          height: "100%",
          display: "flex",
          flexDirection: "column",
          justifyContent: "space-between",
          background: "#0b0f0e",
          padding: "72px",
          color: "#f5f7f6",
        }}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 18 }}>
          <div
            style={{
              width: 46,
              height: 46,
              borderRadius: 12,
              background: "#10a37f",
              display: "flex",
              alignItems: "center",
              justifyContent: "center",
              fontSize: 28,
              fontWeight: 700,
            }}
          >
            A
          </div>
          <div style={{ fontSize: 30, fontWeight: 600, letterSpacing: -0.5 }}>Agentic SMM</div>
        </div>

        <div style={{ display: "flex", flexDirection: "column", gap: 22 }}>
          <div style={{ fontSize: 66, fontWeight: 700, lineHeight: 1.08, letterSpacing: -1.5, maxWidth: 980 }}>
            Your whole social pipeline, run by an AI agent.
          </div>
          <div style={{ fontSize: 30, color: "#9fb3ad", maxWidth: 900, lineHeight: 1.35 }}>
            AI post ideas, images and video — plus captioned vertical shorts cut from your long recordings.
          </div>
        </div>

        <div style={{ display: "flex", alignItems: "center", gap: 14, fontSize: 24, color: "#9fb3ad" }}>
          <div style={{ padding: "10px 18px", borderRadius: 999, border: "1px solid #2f3a37" }}>autosmm.app</div>
          <div style={{ padding: "10px 18px", borderRadius: 999, border: "1px solid #2f3a37" }}>{`@AgenticSMMBot`}</div>
        </div>
      </div>
    ),
    { ...size },
  );
}
