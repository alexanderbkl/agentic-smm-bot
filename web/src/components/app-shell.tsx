"use client";

import { useState } from "react";
import { usePathname } from "next/navigation";
import { AppWindow } from "lucide-react";
import { ClientOnboardingWizard } from "@/components/client-onboarding-wizard";
import { Sidebar } from "@/components/sidebar";
import { isPublicRoute } from "@/lib/public-routes";

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const [wizardOpen, setWizardOpen] = useState(false);

  if (isPublicRoute(pathname)) {
    return <>{children}</>;
  }

  return (
    <div className="min-h-screen bg-background text-foreground">
      <Sidebar onOpenWizard={() => setWizardOpen(true)} />
      <ClientOnboardingWizard onClose={() => setWizardOpen(false)} open={wizardOpen} />
      <div className="pl-[260px]">
        <div className="mx-auto flex min-h-screen w-full max-w-[1280px] flex-col px-6 py-6">
          <div className="mb-6 flex items-center gap-3 rounded-[var(--radius)] border border-border bg-sidebar px-4 py-3">
            <AppWindow className="h-5 w-5 text-[var(--accent)]" />
            <div>
              <p className="text-sm font-medium">Enterprise SMM workspace</p>
              <p className="text-xs text-foreground/60">Prompt, curate, save, and publish campaign-ready content.</p>
            </div>
          </div>
          <div className="flex-1">{children}</div>
        </div>
      </div>
    </div>
  );
}
