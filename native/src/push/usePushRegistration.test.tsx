import { renderHook } from "@testing-library/react-native";

import { registerPushToken } from "@/push/pushToken";
import { usePushRegistration } from "@/push/usePushRegistration";
import { useSessionStore } from "@/stores/sessionStore";

jest.mock("@/push/questionPushTask", () => ({ registerQuestionPushTask: jest.fn(async () => null) }));

jest.mock("@/push/pushToken", () => ({
  registerPushToken: jest.fn(async () => undefined),
}));

describe("usePushRegistration", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    useSessionStore.setState({ host: null, signedIn: false });
  });

  test("registers the token after sign-in", async () => {
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");

    await renderHook(() => usePushRegistration());

    expect(registerPushToken).toHaveBeenCalledWith("https://nexul.example.com", "ses_abc");
  });

  test("does nothing while signed out", async () => {
    await renderHook(() => usePushRegistration());

    expect(registerPushToken).not.toHaveBeenCalled();
  });
});
