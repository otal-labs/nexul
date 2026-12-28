import { useQueryClient, type QueryKey } from "@tanstack/react-query";
import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react";
import { toast } from "sonner";

import * as Y from "yjs";

import { avatarFillHex } from "@nexul/client-core/avatarFill";
import type { LiveSocket } from "@nexul/client-core/liveSocket";

import { getDocKey } from "@/hooks/DocHooks";
import { copyText } from "@/lib/clipboard";
import { collabAddress } from "@/lib/collab/url";
import { RelayCollabProvider } from "@/lib/collab/provider";
import { onNetworkChange } from "@/lib/networkChange";
import { useIsViewingAs } from "@/stores/viewAsStore";
import type { Doc } from "@/models/Doc";
import { bodyToMarkdown, canEditBody } from "@/utils/RichtextUtility";

// Cool-hue palette only, keyed by y client id, so cursors read as part of the black+blue canvas.
const PRESENCE_COLORS = [
  "#3b82f6",
  "#6366f1",
  "#0ea5e9",
  "#8b5cf6",
  "#06b6d4",
  "#2563eb",
  "#7c3aed",
  "#0284c7",
];

export const colorFor = (clientID: number) => PRESENCE_COLORS[clientID % PRESENCE_COLORS.length] ?? "#6366f1";

export interface CollabUser {
  name: string;
  color: string;
  // The account id: what folds one person's several tabs into one avatar, and where peers look up the picture.
  id?: string;
  activity: "viewing" | "editing";
}

export interface CollabParticipant {
  clientID: number;
  /** The account id, when the client sent one. */
  id?: string;
  name: string;
  color: string;
  activity: "viewing" | "editing";
}

export interface CollabSession {
  /** Bump to remount the session from scratch (conflict recovery). */
  key: number;
  doc: Y.Doc;
  provider: RelayCollabProvider;
  user: CollabUser;
  /** The saved text, once the server picked this session to load it into its empty room; else "". Null when an older server
   * sends the word without the text, so the page's own copy goes in. */
  seed: string | null;
  /** The room's replay has landed; before it the doc is empty, so an editor on it would look like a lost body. */
  synced: boolean;
  /** What was typed here in the session before this one, on the text still saved: it goes in as an edit. */
  kept: string | null;
  /** Somebody typed first, so what was kept is offered as a copy instead. */
  onKeptRefused: () => void;
  connected: boolean;
  participants: CollabParticipant[];
  applyError: boolean;
  /** Registers commit source: title is "" unless this client renamed, to avoid clobbering peers. */
  setGetState: (fn: (() => { title: string; body: string } | null) | null) => void;
  /** Register the peer-rename listener (commit relays carrying a title). */
  setOnRemoteTitle: (fn: ((title: string) => void) | null) => void;
  resetSession: () => void;
  dismissApplyError: () => void;
}

export interface CollabSessionOptions {
  userId?: string;
  /** Colours this person's face and cursor with their avatar fill, the same in every session. */
  login?: string;
  wsFactory?: (url: string) => LiveSocket;
  /** The query a reset reloads before the fresh session starts; a doc room reloads its doc. */
  reloadKey?: QueryKey;
}

// The room drops what was typed since its last save (ADR 0109), so whoever has it on screen hears so and can take it with them.
const sayReplaced = (body: string | undefined, typed: boolean) => {
  if (!body) return;
  const id = toast.warning(typed ? "This text was replaced while you were typing" : "This text was replaced", {
    description: typed ? "What you typed since the last save isn't in it." : "It held words that were never saved.",
    action: {
      label: "Copy my version",
      // The toast holds the only copy, so it goes once the words are safely out of it.
      onClick: (event) => {
        event.preventDefault();
        void copyText(bodyToMarkdown(body)).then((copied) => copied && toast.dismiss(id));
      },
    },
    duration: Infinity,
    closeButton: true,
  });
};

// One entry per person: every tab is its own awareness client, so clients sharing an account id fold into the lowest one.
const participantsFrom = (states: Map<number, unknown>): CollabParticipant[] => {
  const byPerson = new Map<string, CollabParticipant>();
  for (const [clientID, state] of [...states].sort(([a], [b]) => a - b)) {
    const u = (state as { user?: Partial<CollabUser> } | null)?.user;
    if (!u?.name) continue;
    const key = u.id ?? `client:${clientID}`;
    if (byPerson.has(key)) continue;
    byPerson.set(key, {
      clientID,
      ...(u.id ? { id: u.id } : {}),
      name: u.name,
      color: u.color ?? colorFor(clientID),
      activity: u.activity === "viewing" ? "viewing" : "editing",
    });
  }
  return [...byPerson.values()].sort((a, b) => a.name.localeCompare(b.name));
};

// Owns a Y.Doc + provider pair; presence derives from awareness, not a domain event.
// room is the path below /ws/collab: a doc's id, or notes/<message id> for a note's file.
export const useCollabSession = (
  room: string | undefined,
  mode: "edit" | "view",
  name: string,
  token: string | null,
  opts: CollabSessionOptions = {},
): CollabSession | null => {
  const [sessionKey, setSessionKey] = useState(0);
  const [session, setSession] = useState<{ doc: Y.Doc; provider: RelayCollabProvider; user: CollabUser; kept: string | null } | null>(
    null,
  );
  const keptRef = useRef<{ title: string; body: string } | null>(null);
  const queryClient = useQueryClient();
  const viewing = useIsViewingAs();
  const [seed, setSeed] = useState<{ doc: Y.Doc; body: string | null } | null>(null);
  const [syncedDoc, setSyncedDoc] = useState<Y.Doc | null>(null);
  const [connected, setConnected] = useState(false);
  const [applyError, setApplyError] = useState(false);
  const [participants, setParticipants] = useState<CollabParticipant[]>([]);
  const getStateRef = useRef<(() => { title: string; body: string } | null) | null>(null);
  const remoteTitleRef = useRef<((title: string) => void) | null>(null);
  // An effect event, so a caller's inline key array never reconnects the session.
  const reloadKey = useEffectEvent((): QueryKey => opts.reloadKey ?? [getDocKey, room]);

  // One effect (not split) keeps StrictMode's double-invoke setup/cleanup symmetric.
  useEffect(() => {
    // No room or token yet means no connection; the effect re-runs once the token dependency lands.
    // A view opens none: the room would accept edits as the signed-in member, not the person being viewed.
    if (!room || !token || viewing) return;
    const doc = new Y.Doc();
    const user: CollabUser = {
      // Peers read this label, so it falls back to the login the way personLabel does.
      name: name || opts.login || "Member",
      color: opts.login ? avatarFillHex(opts.login) : colorFor(doc.clientID),
      activity: mode === "edit" ? "editing" : "viewing",
      ...(opts.userId ? { id: opts.userId } : {}),
    };
    const kept = keptRef.current;
    keptRef.current = null;
    let landed = false;
    const provider = new RelayCollabProvider({
      ...(kept?.title ? { title: kept.title } : {}),
      url: collabAddress(room, mode),
      doc,
      wsFactory: opts.wsFactory ?? ((u) => new WebSocket(u) as unknown as LiveSocket),
      getState: () => getStateRef.current?.() ?? null,
      onRemoteTitle: (title) => remoteTitleRef.current?.(title),
      // The page may hold an older text than the room was asked to load: it reads the new one, and opens that only to read.
      onSeed: (body) => {
        if (canEditBody(body ?? "")) return setSeed({ doc, body });
        provider.destroy();
        // Words kept from the last session have no text to go into any more.
        sayReplaced(kept?.body, true);
        void queryClient.invalidateQueries({ queryKey: reloadKey() });
      },
      onSynced: () => {
        landed = true;
        setSyncedDoc(doc);
      },
      // A server-side write replaced the body: reload it first, so the fresh session seeds the new one, not the old.
      onReset: (keep) => {
        const key = reloadKey();
        const state = getStateRef.current?.();
        const [typed, sent] = [provider.unsaved, provider.lastSent];
        const shown = typed || provider.roomUnsaved;
        void queryClient
          .invalidateQueries({ queryKey: key })
          .then(() => queryClient.getQueryData<Partial<Doc>>(key), () => undefined)
          .then((fresh) => {
            // The answer to our own last commit can die with the server, which had saved it.
            if (typed && state && (keep || fresh?.body === sent.body)) {
              keptRef.current = { title: state.title || sent.title, body: state.body };
              return;
            }
            if (shown) sayReplaced(state?.body, typed);
            // Replaced again before the words kept from the last session could go in.
            if (!landed) sayReplaced(kept?.body, true);
            if (typeof fresh?.title === "string") remoteTitleRef.current?.(fresh.title);
          })
          .catch(() => undefined)
          .then(() => setSessionKey((k) => k + 1));
      },
      onStatus: (status) => setConnected(status === "connected"),
      onApplyError: () => setApplyError(true),
    });
    provider.awareness.setLocalStateField("user", user);
    // Deferred a tick so a StrictMode-discarded instance never opens a real socket.
    const connectTimer = setTimeout(() => provider.connect(), 0);
    const stopWatching = onNetworkChange(() => provider.reopen());
    // A closed tab unmounts nothing, so the seconds since the last commit are saved as the page goes out of sight.
    const saveWhenHidden = () => {
      if (document.visibilityState === "hidden") provider.flushCommit();
    };
    document.addEventListener("visibilitychange", saveWhenHidden);
    setSession({ doc, provider, user, kept: kept?.body ?? null });

    const refresh = () => {
      const out = participantsFrom(provider.awareness.getStates());
      // Keeps prior roster identity when unchanged so typing doesn't re-render the whole tree.
      setParticipants((prev) => (JSON.stringify(prev) === JSON.stringify(out) ? prev : out));
    };
    refresh();
    provider.awareness.on("change", refresh);

    return () => {
      clearTimeout(connectTimer);
      stopWatching();
      document.removeEventListener("visibilitychange", saveWhenHidden);
      provider.awareness.off("change", refresh);
      // Flushes what the 5s commit loop missed — the editor unmounts before cleanup, so refs carry the latest state.
      provider.flushCommit();
      provider.destroy();
      setSession(null);
    };
  }, [room, mode, name, token, viewing, sessionKey, opts.wsFactory, opts.userId, opts.login, queryClient]);

  const setGetState = useCallback(
    (fn: (() => { title: string; body: string } | null) | null) => {
      getStateRef.current = fn;
    },
    [],
  );

  const setOnRemoteTitle = useCallback((fn: ((title: string) => void) | null) => {
    remoteTitleRef.current = fn;
  }, []);

  const resetSession = useCallback(() => setSessionKey((k) => k + 1), []);
  const dismissApplyError = useCallback(() => setApplyError(false), []);

  const kept = session?.kept;
  const onKeptRefused = useCallback(() => sayReplaced(kept ?? undefined, true), [kept]);

  if (!session) return null;
  return {
    key: sessionKey,
    doc: session.doc,
    provider: session.provider,
    user: session.user,
    seed: seed?.doc === session.doc ? seed.body : "",
    synced: syncedDoc === session.doc,
    kept: session.kept,
    onKeptRefused,
    connected,
    participants,
    applyError,
    setGetState,
    setOnRemoteTitle,
    resetSession,
    dismissApplyError,
  };
};
