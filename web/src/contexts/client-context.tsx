"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { ACTIVE_CLIENT_STORAGE_KEY } from "@/lib/auth";
import { apiFetch } from "@/lib/api";
import { useAuth } from "@/contexts/auth-context";
import type { Client, ClientListResponse, ClientPayload, InstagramConnectPayload, LinkedInAuthorizeResponse, TikTokAuthorizeResponse } from "@/types/api";

type ClientContextValue = {
  clients: Client[];
  activeClient: Client | null;
  activeClientId: number | null;
  isLoading: boolean;
  refreshClients: () => Promise<void>;
  selectClient: (clientId: number | null) => void;
  createClient: (payload: ClientPayload) => Promise<Client>;
  deleteClient: (clientId: number) => Promise<void>;
  updateClient: (clientId: number, payload: ClientPayload) => Promise<Client>;
  /** Re-fetches one client (GET /clients/{id}) so connection status/expiries are current. */
  refreshClient: (clientId: number) => Promise<Client>;
  connectInstagram: (clientId: number, payload: InstagramConnectPayload) => Promise<Client>;
  /** Returns the TikTok OAuth consent URL for the client. */
  getTikTokAuthorizeUrl: (clientId: number) => Promise<string>;
  /** Returns the LinkedIn OAuth consent URL for the client. */
  getLinkedInAuthorizeUrl: (clientId: number) => Promise<string>;
};

function replaceClient(clients: Client[], updated: Client) {
  return clients.map((client) => (client.id === updated.id ? updated : client));
}

const ClientContext = createContext<ClientContextValue | undefined>(undefined);

export function ClientProvider({ children }: { children: React.ReactNode }) {
  const { isAuthenticated, isHydrated } = useAuth();
  const [clients, setClients] = useState<Client[]>([]);
  const [activeClientId, setActiveClientId] = useState<number | null>(() => {
    if (typeof window === "undefined") {
      return null;
    }

    return Number(window.localStorage.getItem(ACTIVE_CLIENT_STORAGE_KEY) ?? "0") || null;
  });
  const [isLoading, setIsLoading] = useState(false);

  const selectClient = useCallback((clientId: number | null) => {
    setActiveClientId(clientId);
    if (clientId === null) {
      window.localStorage.removeItem(ACTIVE_CLIENT_STORAGE_KEY);
      return;
    }

    window.localStorage.setItem(ACTIVE_CLIENT_STORAGE_KEY, String(clientId));
  }, []);

  const refreshClients = useCallback(async () => {
    if (!isAuthenticated) {
      setClients([]);
      return;
    }

    setIsLoading(true);
    try {
      const response = await apiFetch<ClientListResponse>("/clients");
      const nextClients = response.clients ?? [];
      setClients(nextClients);
      setActiveClientId((current) => {
        const storedId = Number(window.localStorage.getItem(ACTIVE_CLIENT_STORAGE_KEY) ?? current ?? "0") || null;
        const resolvedId = nextClients.some((client) => client.id === storedId)
          ? storedId
          : nextClients[0]?.id ?? null;
        if (resolvedId) {
          window.localStorage.setItem(ACTIVE_CLIENT_STORAGE_KEY, String(resolvedId));
        } else {
          window.localStorage.removeItem(ACTIVE_CLIENT_STORAGE_KEY);
        }
        return resolvedId;
      });
    } finally {
      setIsLoading(false);
    }
  }, [isAuthenticated]);

  const createClient = useCallback(async (payload: ClientPayload) => {
    const created = await apiFetch<Client>("/clients", {
      method: "POST",
      body: JSON.stringify(payload),
    });

    setClients((current) => [created, ...current]);
    selectClient(created.id);
    return created;
  }, [selectClient]);

  const deleteClient = useCallback(async (clientId: number) => {
    await apiFetch<void>(`/clients/${clientId}`, { method: "DELETE" });

    setClients((current) => {
      const remaining = current.filter((client) => client.id !== clientId);
      setActiveClientId((active) => {
        if (active !== clientId) {
          return active;
        }
        const next = remaining[0]?.id ?? null;
        if (next) {
          window.localStorage.setItem(ACTIVE_CLIENT_STORAGE_KEY, String(next));
        } else {
          window.localStorage.removeItem(ACTIVE_CLIENT_STORAGE_KEY);
        }
        return next;
      });
      return remaining;
    });
  }, []);

  const updateClient = useCallback(async (clientId: number, payload: ClientPayload) => {
    const updated = await apiFetch<Client>(`/clients/${clientId}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    });
    setClients((current) => replaceClient(current, updated));
    return updated;
  }, []);

  const refreshClient = useCallback(async (clientId: number) => {
    const fresh = await apiFetch<Client>(`/clients/${clientId}`);
    setClients((current) => replaceClient(current, fresh));
    return fresh;
  }, []);

  const connectInstagram = useCallback(async (clientId: number, payload: InstagramConnectPayload) => {
    const updated = await apiFetch<Client>(`/clients/${clientId}/instagram`, {
      method: "PUT",
      body: JSON.stringify(payload),
    });
    setClients((current) => replaceClient(current, updated));
    return updated;
  }, []);

  const getTikTokAuthorizeUrl = useCallback(async (clientId: number) => {
    const response = await apiFetch<TikTokAuthorizeResponse>(`/clients/${clientId}/tiktok/authorize`, { method: "POST" });
    return response.url;
  }, []);

  const getLinkedInAuthorizeUrl = useCallback(async (clientId: number) => {
    const response = await apiFetch<LinkedInAuthorizeResponse>(`/clients/${clientId}/linkedin/authorize`, { method: "POST" });
    return response.url;
  }, []);

  useEffect(() => {
    if (!isHydrated) {
      return;
    }

    if (!isAuthenticated) {
      return;
    }

    void refreshClients();
  }, [isAuthenticated, isHydrated, refreshClients]);

  const activeClient = clients.find((client) => client.id === activeClientId) ?? null;

  const value = useMemo(
    () => ({
      clients,
      activeClient,
      activeClientId,
      isLoading,
      refreshClients,
      selectClient,
      createClient,
      deleteClient,
      updateClient,
      refreshClient,
      connectInstagram,
      getTikTokAuthorizeUrl,
      getLinkedInAuthorizeUrl,
    }),
    [
      activeClient,
      activeClientId,
      clients,
      connectInstagram,
      createClient,
      deleteClient,
      getLinkedInAuthorizeUrl,
      getTikTokAuthorizeUrl,
      isLoading,
      refreshClient,
      refreshClients,
      selectClient,
      updateClient,
    ],
  );

  return <ClientContext.Provider value={value}>{children}</ClientContext.Provider>;
}

export function useClient() {
  const context = useContext(ClientContext);
  if (!context) {
    throw new Error("useClient must be used within ClientProvider");
  }

  return context;
}
