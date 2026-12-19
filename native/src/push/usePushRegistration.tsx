import { useEffect } from "react";

import { registerPushToken } from "@/push/pushToken";
import { registerQuestionPushTask } from "@/push/questionPushTask";
import { readSessionToken, useSessionStore } from "@/stores/sessionStore";

// Fires after sign-in (and on cold start with a persisted session); registerPushToken no-ops without a project id.
export const usePushRegistration = (): void => {
  const signedIn = useSessionStore((s) => s.signedIn);
  const host = useSessionStore((s) => s.host);

  useEffect(() => {
    if (!signedIn || !host) return;
    const token = readSessionToken();
    if (!token) return;
    // The task turns a question's push into buttons; without a session it has nothing to read, so it waits for one.
    registerQuestionPushTask().catch((error: unknown) => console.warn("push: question task not registered", error));
    void registerPushToken(host, token);
  }, [signedIn, host]);
};
