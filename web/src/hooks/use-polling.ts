"use client";

import { useEffect, useRef } from "react";

export function usePolling(options: {
  enabled: boolean;
  intervalMs: number;
  callback: () => Promise<void> | void;
}) {
  const { enabled, intervalMs, callback } = options;
  const callbackRef = useRef(callback);

  useEffect(() => {
    callbackRef.current = callback;
  }, [callback]);

  useEffect(() => {
    if (!enabled) {
      return undefined;
    }

    const intervalId = window.setInterval(() => {
      void callbackRef.current();
    }, intervalMs);

    return () => {
      window.clearInterval(intervalId);
    };
  }, [enabled, intervalMs]);
}
