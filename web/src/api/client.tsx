import axios, { type AxiosError } from "axios";
import { toast } from "sonner";

import { requestTimeoutMs, timedOutMessage } from "@nexul/client-core/requestTimeout";
import { serverFailureMessage, withoutIds } from "@nexul/client-core/serverFailure";

import { isTimeout } from "@/api/timedOut";
import { forgetAccount } from "@/lib/forgetAccount";
import { queryClient } from "@/lib/queryClient";
import { signedInElsewhere, useSessionStore } from "@/stores/sessionStore";
import { currentSetupPass, useSetupPassStore } from "@/stores/setupPassStore";
import { type ServerStart, useServerUpdateStore } from "@/stores/serverUpdateStore";
import { useViewAsStore } from "@/stores/viewAsStore";

export interface ApiErrorBody {
  message: string;
  code: string;
  errors?: Record<string, string[]>;
  // Mirrors httpx.Envelope.Details: the error's structured side, shaped per error (for example pairing.RefusalDetails).
  details?: unknown;
}

const DEFAULT_API_URL = "http://localhost:8080";

export const API_BASE_URL = import.meta.env.VITE_API_URL || DEFAULT_API_URL;

// Strips the trailing slash so API_BASE_URL="/" doesn't produce the protocol-relative "//auth/github".
export const joinAPIURL = (path: string) => `${API_BASE_URL.replace(/\/+$/, "")}${path}`;

// Evaluated at call time so VITE_WS_URL test stubs take effect, not just at module load.
export const resolveWSBase = () =>
  /^https?:\/\//.test(API_BASE_URL)
    ? API_BASE_URL.replace(/^http/, "ws")
    : `${window.location.protocol === "https:" ? "wss" : "ws"}://${window.location.host}`;

// allowAbsoluteUrls: false keeps every request on the API base, so no URL a body names can carry the session token off-origin.
export const api = axios.create({ baseURL: API_BASE_URL, allowAbsoluteUrls: false });

// Before the first user exists there is no session; the setup pass stands in for it.
const bearer = (): string | undefined => {
  const token = useSessionStore.getState().token ?? currentSetupPass();
  return token ? `Bearer ${token}` : undefined;
};

api.interceptors.request.use((config) => {
  // axios waits for ever by default; a call that names its own deadline keeps it.
  config.timeout ||= requestTimeoutMs(config.url ?? "");
  const authorization = bearer();
  if (authorization) config.headers.Authorization = authorization;
  const viewing = useViewAsStore.getState().target;
  if (viewing) {
    config.headers["X-View-As-User"] = viewing.userId;
    config.headers["X-View-As-Workspace"] = viewing.workspaceId;
  }
  return config;
});

// Signing in over a stored session (single sign-on, an invitation, the owner link) loads no new page, so what was read as
// the account before, and a view it held, would show for the one now signed in.
useSessionStore.subscribe((now, before) => {
  if (!before.token || !now.token || now.token === before.token) return;
  useViewAsStore.getState().exit();
  queryClient.clear();
});

// A tab left behind by a sign-in in another one starts over in that session, which only a load reads from storage.
const leaveAccount = () => {
  if (window.location.pathname !== "/login") {
    window.location.assign(signedInElsewhere() ? "/" : "/login");
  }
};

const readRefusal = async (body: unknown): Promise<unknown> => {
  const text = body instanceof Blob ? await body.text() : body;
  try {
    return typeof text === "string" ? JSON.parse(text) : text;
  } catch {
    return text;
  }
};

// A call that asks for bytes or text gets its refusal as bytes or text too, so it is read first and every reader below has the reason.
api.interceptors.response.use(undefined, async (error: AxiosError) => {
  const asked = error.config?.responseType;
  if (error.response && (asked === "blob" || asked === "text")) error.response.data = await readRefusal(error.response.data);
  return Promise.reject(error);
});

api.interceptors.response.use(
  (response) => response,
  (error: AxiosError<ApiErrorBody & { starting?: ServerStart }>) => {
    const starting = error.response?.status === 503 ? error.response.data?.starting : undefined;
    if (starting) useServerUpdateStore.getState().setStarting(starting);
    const viewing = useViewAsStore.getState().target;
    if (viewing && error.response?.status === 403 && error.response.headers?.["x-view-as"] === "refused") {
      useViewAsStore.getState().exit();
      void queryClient.resetQueries();
      toast.error(`Stopped viewing as ${viewing.name}: ${errorMessage(error)}`);
      return Promise.reject(error);
    }
    // Refused for a session this tab has since left, so it says nothing about the one it is in.
    if (error.response?.status === 401 && error.config?.headers.Authorization !== bearer()) return Promise.reject(error);
    if (error.response?.status === 401 && !useSessionStore.getState().token && useSetupPassStore.getState().token) {
      // A refused pass (expired, or a user now exists) sends setup back to the code screen, not to /login.
      useSetupPassStore.getState().clear();
      return Promise.reject(error);
    }
    if (error.response?.status === 401) {
      forgetAccount(queryClient);
      leaveAccount();
    }
    return Promise.reject(error);
  },
);

// A refusal names the rule or role behind it in `details.sentence`; the message around it only repeats the permission.
const refusalSentence = (body: ApiErrorBody | undefined): string | undefined => {
  if (body?.code !== "FORBIDDEN") return undefined;
  const { sentence } = (body.details ?? {}) as { sentence?: unknown };
  return typeof sentence === "string" && sentence !== "" ? sentence : undefined;
};

export const errorMessage = (error: unknown): string => {
  const e = error as AxiosError<ApiErrorBody>;
  if (e?.code === "ERR_NETWORK") return "Can't reach the server. Check your connection and try again.";
  if (isTimeout(e)) return timedOutMessage(e.config?.method);
  const body = e?.response?.data;
  const failure = serverFailureMessage(e?.response?.status, body);
  if (failure) return failure;
  const sentence = refusalSentence(body);
  if (sentence) return sentence;
  if (body?.code === "git_host_not_connected") return "This instance isn't connected to GitHub. Its Owner connects it under Settings → Connectors.";
  const firstField = body?.errors ? Object.values(body.errors)[0]?.[0] : undefined;
  return withoutIds(firstField || body?.message || e?.message || "") || "Something went wrong";
};
