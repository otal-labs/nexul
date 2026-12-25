import { queryClient } from "@/lib/queryClient";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { readSessionToken, useSessionStore } from "@/stores/sessionStore";

// The store reads the secure store while its module loads, so the fake owns its map inside the hoisted factory.
jest.mock("expo-secure-store", () => {
  const secrets = new Map<string, string>();
  return {
    secrets,
    getItem: jest.fn((key: string) => secrets.get(key) ?? null),
    setItem: (key: string, value: string) => void secrets.set(key, value),
    deleteItemAsync: (key: string) => Promise.resolve().then(() => void secrets.delete(key)),
  };
});

const mockSecureStore = jest.requireMock("expo-secure-store") as { secrets: Map<string, string>; getItem: jest.Mock };
const mockSecrets = mockSecureStore.secrets;

const relaunch = () => {
  let fresh: typeof import("@/stores/sessionStore") | undefined;
  jest.isolateModules(() => {
    fresh = jest.requireActual<typeof import("@/stores/sessionStore")>("@/stores/sessionStore");
  });
  return { ...fresh?.useSessionStore.getState(), token: fresh?.readSessionToken() };
};

describe("sessionStore", () => {
  beforeEach(() => {
    mockSecrets.clear();
    useSessionStore.setState({ host: null, signedIn: false });
  });

  test("signing in keeps the token in the secure store, never in the store state", () => {
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");

    expect(useSessionStore.getState()).toMatchObject({ host: "https://nexul.example.com", signedIn: true });
    expect(Object.values(useSessionStore.getState())).not.toContain("ses_abc");
    expect(readSessionToken()).toBe("ses_abc");
  });

  test("signing out clears the secure store and the query cache", async () => {
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
    queryClient.setQueryData(["getAbout"], { product: "nexul", version: "dev" });

    useSessionStore.getState().signOut();
    await Promise.resolve();

    expect(useSessionStore.getState()).toMatchObject({ host: null, signedIn: false });
    expect(readSessionToken()).toBeNull();
    expect(queryClient.getQueryCache().getAll()).toHaveLength(0);
  });

  // A secure-store read decrypts through the Android Keystore on the JS thread, and every request needs the token.
  test("reading the token for each request never goes back to the secure store", () => {
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
    mockSecureStore.getItem.mockClear();

    for (let i = 0; i < 10; i++) expect(readSessionToken()).toBe("ses_abc");

    expect(mockSecureStore.getItem).not.toHaveBeenCalled();
  });

  test("a session saved by an earlier launch is read once when the app starts", () => {
    mockSecrets.set("session_host", "https://nexul.example.com");
    mockSecrets.set("session_token", "ses_saved");

    expect(relaunch()).toMatchObject({ host: "https://nexul.example.com", signedIn: true, token: "ses_saved" });
  });

  test("an app closed right after signing out opens signed out", () => {
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
    useSessionStore.getState().signOut();

    expect(relaunch()).toMatchObject({ host: null, signedIn: false, token: null });
  });

  test("what a late answer wrote while signed out is gone for the next account", () => {
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
    useSessionStore.getState().signOut();
    queryClient.setQueryData(["getMailPreference"], { address: "alice@example.com" });
    useChatDraftStore.getState().setDraft("c1", "for Bob only");

    useSessionStore.getState().signIn("https://nexul.example.com", "ses_new");

    expect(queryClient.getQueryCache().getAll()).toHaveLength(0);
    expect(useChatDraftStore.getState().drafts).toEqual({});
  });

  test("a sign-in right after a sign-out is still there on the next launch", async () => {
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
    useSessionStore.getState().signOut();
    useSessionStore.getState().signIn("https://acme.example.com", "ses_new");
    await new Promise((resolve) => setImmediate(resolve));

    expect(relaunch()).toMatchObject({ host: "https://acme.example.com", signedIn: true, token: "ses_new" });
  });
});
