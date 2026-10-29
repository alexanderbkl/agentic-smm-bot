"use client";

import { useEffect, useState } from "react";
import { TutorialGuide, type TutorialScene } from "@/components/tutorial/tutorial-guide";
import { TutorialStage } from "@/components/tutorial/tutorial-stage";

const TOTAL_STEPS = 4;

const SCENES = [
  { title: "tutorial.scene1.title", body: ["tutorial.scene1.body1", "tutorial.scene1.body2", "tutorial.scene1.body3"] },
  { title: "tutorial.scene2.title", body: ["tutorial.scene2.body1", "tutorial.scene2.body2", "tutorial.scene2.body3"] },
  { title: "tutorial.scene3.title", body: ["tutorial.scene3.body1", "tutorial.scene3.body2"] },
  { title: "tutorial.scene4.title", body: ["tutorial.scene4.body1", "tutorial.scene4.body2", "tutorial.scene4.body3"] },
] satisfies TutorialScene[];

export default function Module1Page() {
  const [step, setStep] = useState(1);

  // Arrow keys let the operator walk through the module without touching the
  // mouse, keeping screen recordings clean.
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      if (target && (target.tagName === "TEXTAREA" || target.tagName === "INPUT" || target.tagName === "SELECT")) {
        return;
      }
      if (event.key === "ArrowRight") {
        setStep((current) => Math.min(TOTAL_STEPS, current + 1));
      }
      if (event.key === "ArrowLeft") {
        setStep((current) => Math.max(1, current - 1));
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  return (
    <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
      <TutorialGuide
        scenes={SCENES}
        step={step}
        onNext={() => setStep((current) => Math.min(TOTAL_STEPS, current + 1))}
        onPrevious={() => setStep((current) => Math.max(1, current - 1))}
      />
      <TutorialStage step={step} />
    </div>
  );
}
