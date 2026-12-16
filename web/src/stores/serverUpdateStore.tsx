import { create } from "zustand";

// What a starting server reports on every request until it serves: its version and how far its start has got.
export type ServerStart = { version: string; step: string; done: number; total: number };

export type ServerUpdateStore = {
  pendingVersion: string | null;
  starting: ServerStart | null;
  setPending: (version: string) => void;
  setStarting: (starting: ServerStart | null) => void;
  dismiss: () => void;
};

export const useServerUpdateStore = create<ServerUpdateStore>()((set) => ({
  pendingVersion: null,
  starting: null,
  setPending: (version) => set({ pendingVersion: version }),
  setStarting: (starting) => set({ starting }),
  dismiss: () => set({ pendingVersion: null }),
}));
