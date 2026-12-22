import * as Notifications from "expo-notifications";

import { registerPushToken } from "@/push/pushToken";
import { useSessionStore } from "@/stores/sessionStore";

jest.mock("expo-constants", () => {
  const mockConstants = { expoConfig: { extra: { eas: { projectId: "proj_1" } } } };
  return { __esModule: true, mockConstants, default: mockConstants };
});

jest.mock("expo-notifications", () => ({
  AndroidImportance: { DEFAULT: 3 },
  setNotificationChannelAsync: jest.fn(async () => null),
  getPermissionsAsync: jest.fn(async () => ({ granted: true })),
  requestPermissionsAsync: jest.fn(async () => ({ granted: true })),
  getExpoPushTokenAsync: jest.fn(async () => ({ data: "ExponentPushToken[abc]" })),
}));

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: () => undefined }));

const mockConstants = (
  jest.requireMock("expo-constants") as {
    mockConstants: { expoConfig: { extra: { eas: { projectId: string } } } };
  }
).mockConstants;

const mockFetch = jest.fn();
globalThis.fetch = mockFetch;

const respond = (status: number, body: unknown) =>
  mockFetch.mockResolvedValue({ ok: status < 300, status, text: async () => JSON.stringify(body) });

describe("pushToken", () => {
  beforeEach(() => {
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
    mockFetch.mockReset();
    mockConstants.expoConfig.extra.eas.projectId = "proj_1";
    jest.mocked(Notifications.getPermissionsAsync).mockResolvedValue({ granted: true } as never);
    jest.mocked(Notifications.requestPermissionsAsync).mockResolvedValue({ granted: true } as never);
  });

  test("registerPushToken PUTs the Expo token once permission is granted", async () => {
    respond(204, null);

    await registerPushToken("https://nexul.example.com", "ses_abc");

    expect(mockFetch).toHaveBeenCalledWith("https://nexul.example.com/api/auth/sessions/current/push-token", {
      method: "PUT",
      headers: { Accept: "application/json", "Content-Type": "application/json", Authorization: "Bearer ses_abc" },
      body: JSON.stringify({ push_token: "ExponentPushToken[abc]" }),
      signal: expect.any(AbortSignal),
    });
  });

  test("registerPushToken skips without a project id, never reaching the network", async () => {
    mockConstants.expoConfig.extra.eas.projectId = "";

    await registerPushToken("https://nexul.example.com", "ses_abc");

    expect(mockFetch).not.toHaveBeenCalled();
  });

  test("registerPushToken skips when permission is denied, never reaching the network", async () => {
    jest.mocked(Notifications.getPermissionsAsync).mockResolvedValue({ granted: false } as never);
    jest.mocked(Notifications.requestPermissionsAsync).mockResolvedValue({ granted: false } as never);

    await registerPushToken("https://nexul.example.com", "ses_abc");

    expect(mockFetch).not.toHaveBeenCalled();
  });

  test("registerPushToken never throws when the PUT fails", async () => {
    mockFetch.mockRejectedValue(new Error("network down"));

    await expect(registerPushToken("https://nexul.example.com", "ses_abc")).resolves.toBeUndefined();
  });

  test("a registration still waiting when its account signs out never takes the phone's token back", async () => {
    let finish: (token: { data: string }) => void = () => undefined;
    jest.mocked(Notifications.getExpoPushTokenAsync).mockReturnValueOnce(new Promise((resolve) => (finish = resolve)) as never);
    const slow = registerPushToken("https://nexul.example.com", "ses_abc");
    useSessionStore.getState().signOut();
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_new");
    finish({ data: "ExponentPushToken[abc]" });
    await slow;

    expect(mockFetch).not.toHaveBeenCalled();
  });
});
