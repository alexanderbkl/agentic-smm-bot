"use client";

import { createContext, useContext, useEffect, useMemo, useState } from "react";
import {
  AUTH_CHANGED_EVENT,
  clearStoredSession,
  decodeJwtPayload,
  isJwtExpired,
  readStoredToken,
  storeToken,
} from "@/lib/auth";
import type { JwtPayload } from "@/types/api";

type AuthContextValue = {
  token: string | null;
  payload: JwtPayload | null;
  isAuthenticated: boolean;
  isHydrated: boolean;
  login: (token: string) => void;
  logout: () => void;
};

const AuthContext = createContext<AuthContextValue | undefined>(undefined);

function readSession() {
  const token = readStoredToken();
  if (!token) {
    return { token: null, payload: null };
  }

  const payload = decodeJwtPayload(token);
  if (!payload || isJwtExpired(payload)) {
    clearStoredSession();
    return { token: null, payload: null };
  }

  return { token, payload };
}

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [token, setToken] = useState<string | null>(null);
  const [payload, setPayload] = useState<JwtPayload | null>(null);
  const [isHydrated, setIsHydrated] = useState(false);

  useEffect(() => {
    const syncSession = () => {
      const session = readSession();
      setToken(session.token);
      setPayload(session.payload);
      setIsHydrated(true);
    };

    syncSession();
    window.addEventListener(AUTH_CHANGED_EVENT, syncSession);
    window.addEventListener("storage", syncSession);

    return () => {
      window.removeEventListener(AUTH_CHANGED_EVENT, syncSession);
      window.removeEventListener("storage", syncSession);
    };
  }, []);

  const login = (nextToken: string) => {
    const nextPayload = decodeJwtPayload(nextToken);
    storeToken(nextToken);
    setToken(nextToken);
    setPayload(nextPayload);
    setIsHydrated(true);
  };

  const logout = () => {
    clearStoredSession();
    setToken(null);
    setPayload(null);
    setIsHydrated(true);
  };

  const value = useMemo(
    () => ({ token, payload, isAuthenticated: Boolean(token), isHydrated, login, logout }),
    [isHydrated, payload, token],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const context = useContext(AuthContext);
  if (!context) {
    throw new Error("useAuth must be used within AuthProvider");
  }

  return context;
}
