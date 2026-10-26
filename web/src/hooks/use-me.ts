"use client";

import { useCallback, useEffect, useState } from "react";
import { apiFetch } from "@/lib/api";
import type { MeResponse } from "@/types/api";

export const ME_REFRESH_EVENT = "me:refresh";

// Lets any component refresh every mounted useMe() consumer (e.g. after a paid generation).
export function notifyMeChanged() {
  window.dispatchEvent(new Event(ME_REFRESH_EVENT));
}

export function useMe() {
  const [me, setMe] = useState<MeResponse | null>(null);
  const [isLoading, setIsLoading] = useState(true);

  const refresh = useCallback(async () => {
    try {
      setMe(await apiFetch<MeResponse>("/me"));
    } catch {
      setMe(null);
    } finally {
      setIsLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
    const onRefresh = () => void refresh();
    window.addEventListener(ME_REFRESH_EVENT, onRefresh);
    return () => window.removeEventListener(ME_REFRESH_EVENT, onRefresh);
  }, [refresh]);

  return { me, isLoading, refresh };
}
