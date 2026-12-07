"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { useClient } from "@/contexts/client-context";
import { apiFetch } from "@/lib/api";
import { createId } from "@/lib/utils";
import type { ContentSession, ContentSessionsResponse, PostVariation } from "@/types/api";

export type EngineMode = "ideas" | "newsjack" | "roast" | "month";
export type TurnStatus = "loading" | "ready" | "error";

export type IdeasTurn = {
  id: string;
  kind: "ideas" | "newsjack";
  topic: string;
  status: TurnStatus;
  variations: PostVariation[];
  /** Variants replaced by post_modify, newest last (from the session's metadata). */
  alternates?: PostVariation[];
  sessionId?: number;
  error?: string;
};

export type RoastTurn = {
  id: string;
  kind: "roast";
  text: string;
  imageDataUrl?: string;
  status: TurnStatus;
  critique?: string;
  cost?: number;
  sessionId?: number;
  error?: string;
};

export type MonthTurn = {
  id: string;
  kind: "month";
  theme: string;
  count: number;
  status: TurnStatus;
  jobId?: string;
  total?: number;
  error?: string;
};

export type ConversationTurn = IdeasTurn | RoastTurn | MonthTurn;

export type RoastImageState = {
  name: string;
  dataUrl: string;
  /** Present while the original File is in memory; absent after a restore. */
  file?: File;
};

/**
 * One client's Content Engine workspace: composer inputs, unsaved tool
 * parameters and the conversation turns. Turns hydrate from the backend
 * (GET /clients/{id}/content-sessions); only the composer/params are
 * mirrored to localStorage.
 */
export type MonthMediaType = "text" | "image" | "video";

export type EngineClientState = {
  mode: EngineMode;
  prompt: string;
  roastImage: RoastImageState | null;
  monthTheme: string;
  monthCount: number;
  monthMediaType: MonthMediaType;
  turns: ConversationTurn[];
};

type ContentEngineContextValue = {
  /** The active client's workspace, or null while no client is selected. */
  state: EngineClientState | null;
  setMode: (mode: EngineMode) => void;
  setPrompt: (value: string) => void;
  setRoastImage: (value: RoastImageState | null) => void;
  setMonthTheme: (value: string) => void;
  setMonthCount: (value: number) => void;
  setMonthMediaType: (value: MonthMediaType) => void;
  /** Adds a turn to the slice of the client it was started for (no-op if that client is no longer active). */
  appendTurn: (clientId: number, turn: ConversationTurn) => void;
  /** Patches a turn in the slice of the client it was started for (no-op if that client is no longer active). */
  updateTurn: (clientId: number, turnId: string, patch: Partial<ConversationTurn>) => void;
  /** Whether the active client's sessions have been fetched from the backend at least once. */
  hydrated: boolean;
  /**
   * Brings a persisted session back into the workspace and switches to its
   * tab. Safe to call before hydration: the id is remembered and applied when
   * the sessions arrive.
   */
  resumeSession: (sessionId: number) => void;
};

const ContentEngineContext = createContext<ContentEngineContextValue | undefined>(undefined);

const STORAGE_PREFIX = "smm.engine.";
// Data URLs larger than this are not mirrored to localStorage (quota).
const MAX_PERSISTED_IMAGE_DATA_URL = 1 << 20; // 1 MB

const DEFAULT_STATE: Omit<EngineClientState, "turns"> = {
  mode: "ideas",
  prompt: "",
  roastImage: null,
  monthTheme: "",
  monthCount: 12,
  monthMediaType: "image",
};

function storageKey(clientId: number) {
  return `${STORAGE_PREFIX}${clientId}`;
}

type StoredEngineDraft = Omit<EngineClientState, "turns"> & { clientId: number };

function readStoredDraft(clientId: number): EngineClientState | null {
  try {
    const raw = window.localStorage.getItem(storageKey(clientId));
    if (!raw) {
      return null;
    }
    const parsed = JSON.parse(raw) as Partial<EngineClientState> & { clientId?: number; monthWithImages?: boolean };
    if (parsed.clientId !== undefined && parsed.clientId !== clientId) {
      // Written for another client by an older buggy build; discard it
      // instead of showing one client's workspace under another.
      return null;
    }
    return {
      ...DEFAULT_STATE,
      turns: [],
      mode: parsed.mode ?? DEFAULT_STATE.mode,
      prompt: parsed.prompt ?? DEFAULT_STATE.prompt,
      roastImage: parsed.roastImage ?? DEFAULT_STATE.roastImage,
      monthTheme: parsed.monthTheme ?? DEFAULT_STATE.monthTheme,
      monthCount: parsed.monthCount ?? DEFAULT_STATE.monthCount,
      monthMediaType:
        parsed.monthMediaType ?? (parsed.monthWithImages === false ? "text" : DEFAULT_STATE.monthMediaType),
    };
  } catch {
    return null;
  }
}

function writeStoredDraft(clientId: number, state: EngineClientState) {
  const roastImage =
    state.roastImage && state.roastImage.dataUrl.length <= MAX_PERSISTED_IMAGE_DATA_URL ? state.roastImage : null;
  const draft: StoredEngineDraft = {
    clientId,
    mode: state.mode,
    prompt: state.prompt,
    roastImage,
    monthTheme: state.monthTheme,
    monthCount: state.monthCount,
    monthMediaType: state.monthMediaType,
  };
  try {
    window.localStorage.setItem(storageKey(clientId), JSON.stringify(draft));
  } catch {
    // Quota exceeded: the backend sessions still hydrate the turns.
  }
}

/** Maps one persisted session into its UI turns (empty for kinds without a UI yet). */
function sessionToTurns(session: ContentSession): ConversationTurn[] {
  const metadata = session.metadata ?? {};
  if (session.kind === "roast") {
    return [
      {
        id: createId("turn"),
        kind: "roast",
        text: typeof metadata.draft_text === "string" ? metadata.draft_text : session.topic,
        imageDataUrl: typeof metadata.image_data_url === "string" ? metadata.image_data_url : undefined,
        status: "ready",
        critique: typeof metadata.critique === "string" ? metadata.critique : "",
        cost: typeof metadata.cost_usd === "number" ? metadata.cost_usd : undefined,
        sessionId: session.id,
      } satisfies RoastTurn,
    ];
  }
  if (session.kind === "post_ideas" || session.kind === "newsjack") {
    return [
      {
        id: createId("turn"),
        kind: session.kind === "newsjack" ? "newsjack" : "ideas",
        topic: session.topic,
        status: "ready",
        variations: Array.isArray(session.variations) ? session.variations : [],
        alternates: Array.isArray(metadata.alternates) ? (metadata.alternates as PostVariation[]) : undefined,
        sessionId: session.id,
      } satisfies IdeasTurn,
    ];
  }
  // bulk_plan and standalone_media have no chat workspace yet.
  return [];
}

export function ContentEngineProvider({ children }: { children: React.ReactNode }) {
  const { activeClientId } = useClient();
  const [state, setState] = useState<EngineClientState | null>(null);
  const [hydrated, setHydrated] = useState(false);
  // Per-client slices survive switching without going through localStorage.
  const slicesRef = useRef(new Map<number, EngineClientState>());
  const activeClientIdRef = useRef<number | null>(activeClientId);
  // Which client the current React state belongs to. Effects run in
  // declaration order, so without this the persist effect would run with
  // the OLD client's state and the NEW activeClientId right after a switch,
  // contaminating the new client's slice with the previous client's work.
  const stateOwnerRef = useRef<number | null>(null);
  // Session the user asked to resume from the Generated content page. This
  // provider lives in the root layout, so it survives the /history → /app
  // navigation and its hydrate effect does not re-run; the page has to hand
  // the id over explicitly.
  const resumeRef = useRef<number>(0);
  // Latest committed state, readable from callbacks with empty dependency
  // lists (resumeSession needs to know whether the turn is already loaded).
  const stateRef = useRef<EngineClientState | null>(null);

  useEffect(() => {
    activeClientIdRef.current = activeClientId;
  }, [activeClientId]);

  // Mirror the committed state for callbacks that cannot depend on it.
  useEffect(() => {
    stateRef.current = state;
  }, [state]);

  // Persist the active slice back into the per-client map and localStorage —
  // only when the state actually belongs to the active client.
  useEffect(() => {
    if (activeClientId == null || state == null || stateOwnerRef.current !== activeClientId) {
      return;
    }
    slicesRef.current.set(activeClientId, state);
    writeStoredDraft(activeClientId, state);
  }, [activeClientId, state]);

  // Task 2.1: on client switch, swap in that client's slice (from memory or
  // localStorage) and immediately hydrate its sessions from the backend.
  useEffect(() => {
    if (activeClientId == null) {
      stateOwnerRef.current = null;
      setState(null);
      setHydrated(false);
      return;
    }
    stateOwnerRef.current = activeClientId;
    const slice = slicesRef.current.get(activeClientId) ?? readStoredDraft(activeClientId) ?? { ...DEFAULT_STATE, turns: [] };
    setState(slice);
    setHydrated(false);

    let cancelled = false;
    apiFetch<ContentSessionsResponse>(`/clients/${activeClientId}/content-sessions?limit=100`)
      .then((response) => {
        if (cancelled) {
          return;
        }
        const sessions = response?.sessions ?? [];
        // The API returns newest first; flip to oldest-first chat order.
        const hydratedTurns = sessions.flatMap(sessionToTurns).reverse();
        // resumeRef covers the hard-load case (/app?session=N opened directly):
        // the page component asked to resume before these sessions arrived.
        const requested = resumeRef.current || Number(new URLSearchParams(window.location.search).get("session")) || 0;
        setState((current) => {
          if (!current) {
            return current;
          }
          const next = [...current.turns];
          for (const turn of hydratedTurns) {
            const isDuplicate =
              "sessionId" in turn && turn.sessionId != null && next.some((item) => "sessionId" in item && item.sessionId === turn.sessionId);
            if (!isDuplicate) {
              next.push(turn);
            }
          }
          // "Resume" from the Generated content page: bring that session back
          // into the workspace. Moving it to the END matters — the feed is
          // oldest-first and auto-scrolls to the bottom, so promoting it to the
          // front would leave it scrolled out of view above the fold. Switching
          // the mode tab matters just as much: the feed only renders turns of
          // the active mode, so a resumed newsjack session is invisible while
          // the "ideas" tab is selected.
          let mode = current.mode;
          if (requested) {
            const index = next.findIndex((item) => "sessionId" in item && item.sessionId === requested);
            if (index >= 0) {
              const [wanted] = next.splice(index, 1);
              next.push(wanted);
              mode = wanted.kind;
            }
          }
          const reordered = next.some((turn, index) => turn.id !== current.turns[index]?.id);
          if (next.length === current.turns.length && !reordered && mode === current.mode) {
            return current;
          }
          return { ...current, turns: next, mode };
        });
      })
      .catch(() => undefined)
      .finally(() => {
        if (!cancelled) {
          setHydrated(true);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [activeClientId]);

  const setMode = useCallback((mode: EngineMode) => setState((current) => (current ? { ...current, mode } : current)), []);
  const setPrompt = useCallback((value: string) => setState((current) => (current ? { ...current, prompt: value } : current)), []);
  const setRoastImage = useCallback(
    (value: RoastImageState | null) => setState((current) => (current ? { ...current, roastImage: value } : current)),
    [],
  );
  const setMonthTheme = useCallback(
    (value: string) => setState((current) => (current ? { ...current, monthTheme: value } : current)),
    [],
  );
  const setMonthCount = useCallback(
    (value: number) => setState((current) => (current ? { ...current, monthCount: value } : current)),
    [],
  );
  const setMonthMediaType = useCallback(
    (value: MonthMediaType) => setState((current) => (current ? { ...current, monthMediaType: value } : current)),
    [],
  );

  // Async guard: a response that lands after the user switched clients is
  // dropped here — the backend session re-hydrates it when they switch back.
  const appendTurn = useCallback((clientId: number, turn: ConversationTurn) => {
    if (activeClientIdRef.current !== clientId) {
      return;
    }
    setState((current) => (current ? { ...current, turns: [...current.turns, turn] } : current));
  }, []);
  const updateTurn = useCallback((clientId: number, turnId: string, patch: Partial<ConversationTurn>) => {
    if (activeClientIdRef.current !== clientId) {
      return;
    }
    setState((current) =>
      current
        ? { ...current, turns: current.turns.map((turn) => (turn.id === turnId ? ({ ...turn, ...patch } as ConversationTurn) : turn)) }
        : current,
    );
  }, []);

  // Resume a session opened from the Generated content page. The provider is
  // mounted in the root layout, so /history → /app does not remount it and the
  // hydrate effect above never re-runs; this is the hand-off. When the turn is
  // already in memory the session is reordered now; otherwise it is fetched by
  // id, which is the only way to open a session older than the newest page the
  // list endpoint returns (it is capped at 100).
  const resumeSession = useCallback((sessionId: number) => {
    if (!sessionId) {
      return;
    }
    resumeRef.current = sessionId;
    const current = stateRef.current;
    const index = current ? current.turns.findIndex((turn) => "sessionId" in turn && turn.sessionId === sessionId) : -1;
    if (current && index >= 0) {
      setState((slice) => {
        if (!slice) {
          return slice;
        }
        const position = slice.turns.findIndex((turn) => "sessionId" in turn && turn.sessionId === sessionId);
        if (position < 0) {
          return slice;
        }
        const next = [...slice.turns];
        const [wanted] = next.splice(position, 1);
        next.push(wanted);
        return { ...slice, turns: next, mode: wanted.kind };
      });
      return;
    }
    const clientId = activeClientIdRef.current;
    if (!clientId) {
      return;
    }
    apiFetch<ContentSession>(`/clients/${clientId}/content-sessions/${sessionId}`)
      .then((session) => {
        if (!session) {
          return;
        }
        const [turn] = sessionToTurns(session);
        if (!turn) {
          return;
        }
        setState((slice) => {
          if (!slice) {
            return slice;
          }
          if (slice.turns.some((item) => "sessionId" in item && item.sessionId === sessionId)) {
            return slice;
          }
          return { ...slice, turns: [...slice.turns, turn], mode: turn.kind };
        });
      })
      .catch(() => undefined);
  }, []);

  const value = useMemo<ContentEngineContextValue>(
    () => ({
      state,
      hydrated,
      setMode,
      setPrompt,
      setRoastImage,
      setMonthTheme,
      setMonthCount,
      setMonthMediaType,
      appendTurn,
      updateTurn,
      resumeSession,
    }),
    [state, hydrated, setMode, setPrompt, setRoastImage, setMonthTheme, setMonthCount, setMonthMediaType, appendTurn, updateTurn, resumeSession],
  );

  return <ContentEngineContext.Provider value={value}>{children}</ContentEngineContext.Provider>;
}

export function useContentEngine() {
  const context = useContext(ContentEngineContext);
  if (!context) {
    throw new Error("useContentEngine must be used within ContentEngineProvider");
  }
  return context;
}
