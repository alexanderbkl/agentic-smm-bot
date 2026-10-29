// Curated demo content for the tutorial Stage pane. Intentionally fixed
// English: it represents a demo client whose content language is English.
// The UI chrome around it is fully translated via the tutorial.* i18n keys.

export const DEMO_CLIENT = {
  name: "FitLife Coaching",
  platform: "Instagram",
  language: "English",
  handle: "@fitlife.coach",
  credit: "$12.40",
} as const;

export const DEMO_TOPIC = "5 reasons to start your day with a stretching routine";

export type DemoVariation = {
  instagram: string;
  tiktok: string;
  hashtags: string[];
  imagePrompt: string;
};

export const DEMO_VARIATIONS: DemoVariation[] = [
  {
    instagram:
      "Your body already knows how to win the morning. ☀️ Five minutes of stretching is all it takes to shake off stiffness, wake up your muscles and set the tone for the whole day. Which of these five will you try first — hip openers, cat-cow, forward fold, spinal twists or shoulder rolls? 👇 Save this for tomorrow's alarm.",
    tiktok: "Your alarm goes off. Instead of scrolling — do THIS 5-minute stretch. ☀️🧘",
    hashtags: ["MorningRoutine", "StretchItOut", "MobilityTraining", "WellnessJourney", "HealthyHabits", "DailyStretch", "MoveYourBody", "SelfCare"],
    imagePrompt:
      "A bright sunrise yoga studio, a woman in athletic wear doing a standing forward fold, warm golden light, minimalist, cinematic",
  },
  {
    instagram:
      "Think you need an hour to move? Think again. ⏱️ Five focused minutes of stretching beats 60 minutes you never do. Here are five moves that unlock your hips, shoulders and spine before your coffee is even ready. Save this and thank yourself at 7am. 🙏",
    tiktok: "60 min workout? Ain't nobody got time. Try these 5 moves instead. ⏱️🔥",
    hashtags: ["NoExcuses", "MorningMoves", "FitnessCoach", "HipMobility", "StretchingRoutine", "HealthyHabits"],
    imagePrompt:
      "Split-screen flat lay of a yoga mat, sneakers and a coffee cup, morning light, soft shadows, high-end product photography",
  },
  {
    instagram:
      "I used to roll out of bed straight into my phone. 📱 Then I tried one small change: five minutes of stretching before the first scroll. Three weeks later, my back stopped complaining and my mornings finally felt mine. Start with number one — your spine will thank you. 💛",
    tiktok: "I quit morning scrolling for a 5-minute stretch. Here's what happened. 👀",
    hashtags: ["MorningRoutine", "DigitalDetox", "WellnessJourney", "StretchItOut", "SelfCare", "NewHabits"],
    imagePrompt:
      "First-person view of someone stretching on a yoga mat at sunrise next to a bed, phone face-down on the floor, cozy morning light",
  },
];
