import * as SecureStore from "expo-secure-store";
import { create } from "zustand";

import { dropAnswers, keepAnswersOf } from "@/lib/keptAnswers";
import { queryClient } from "@/lib/queryClient";
import { useChatDraftStore } from "@/stores/chatDraftStore";

const HOST_KEY = "session_host";
const TOKEN_KEY = "session_token";

export type SessionStore = {
  host: string | null;
  signedIn: boolean;
  signIn: (host: string, token: string) => void;
  signOut: () => void;
};

// Signing out stores "", so an empty value reads as none.
const readSecret = (key: string): string | null => SecureStore.getItem(key) || null;

// Overwritten, not deleted: a delete is only async, so it could land after the next sign-in's write and erase it.
const forgetSecret = (key: string): void => {
  try {
    SecureStore.setItem(key, "");
  } catch {
    // Writing encrypts and fails when the phone's keystore does; deleting needs no key.
    SecureStore.deleteItemAsync(key).catch((error: unknown) => console.warn("session: saved value not deleted", error));
  }
};

// Read from the secure store once at launch: a read decrypts on the JS thread, and every request needs the token.
let sessionToken = readSecret(TOKEN_KEY);
const savedHost = readSecret(HOST_KEY);
if (savedHost && sessionToken) keepAnswersOf({ host: savedHost, token: sessionToken });

export const readSessionToken = (): string | null => sessionToken;

export const useSessionStore = create<SessionStore>((set) => ({
  host: savedHost,
  signedIn: sessionToken !== null,
  signIn: (host, token) => {
    // Blank first: a write that fails halfway must not leave the last server's token beside this one's address.
    SecureStore.setItem(TOKEN_KEY, "");
    SecureStore.setItem(HOST_KEY, host);
    SecureStore.setItem(TOKEN_KEY, token);
    sessionToken = token;
    // A request answered while signed out may have written the last account's data after signOut cleared it.
    queryClient.getQueryCache().clear();
    dropAnswers(queryClient);
    keepAnswersOf({ host, token });
    useChatDraftStore.setState({ drafts: {} });
    set({ host, signedIn: true });
  },
  signOut: () => {
    sessionToken = null;
    // Before anything renders signed out, which could read an answer back in.
    keepAnswersOf(null);
    dropAnswers(queryClient);
    set({ host: null, signedIn: false });
    queryClient.clear();
    forgetSecret(TOKEN_KEY);
    forgetSecret(HOST_KEY);
  },
}));
