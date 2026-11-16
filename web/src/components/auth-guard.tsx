"use client";

import { useEffect } from "react";
import { usePathname, useRouter } from "next/navigation";
import { LoaderCircle } from "lucide-react";
import { useAuth } from "@/contexts/auth-context";
import { isPublicRoute } from "@/lib/public-routes";

export function AuthGuard({ children }: { children: React.ReactNode }) {
  const { isAuthenticated, isHydrated } = useAuth();
  const pathname = usePathname();
  const router = useRouter();
  const isLoginRoute = pathname === "/login";
  const isPublic = isPublicRoute(pathname);

  useEffect(() => {
    if (!isHydrated) {
      return;
    }

    if (!isAuthenticated && !isPublic) {
      router.replace("/login");
      return;
    }

    if (isAuthenticated && isLoginRoute) {
      router.replace("/app");
    }
  }, [isAuthenticated, isHydrated, isLoginRoute, isPublic, router]);

  // Public pages (docs, terms, …) never depend on auth: render them right away so
  // their content is server-rendered for crawlers instead of a loading spinner.
  if (isPublic && !isLoginRoute) {
    return <>{children}</>;
  }

  if (!isHydrated) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-background text-foreground">
        <LoaderCircle className="h-6 w-6 animate-spin" />
      </div>
    );
  }

  if ((!isAuthenticated && !isPublic) || (isAuthenticated && isLoginRoute)) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-background text-foreground">
        <LoaderCircle className="h-6 w-6 animate-spin" />
      </div>
    );
  }

  return <>{children}</>;
}
