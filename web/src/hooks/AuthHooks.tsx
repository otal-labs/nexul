import { queryOptions, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { useChange } from "@/hooks/useChange";
import { getLicenseKey } from "@/ee/hooks/LicenseHooks";
import { forgetAccount } from "@/lib/forgetAccount";
import { dropLineDrafts } from "@/hooks/LineDraftHooks";
import { startOver } from "@/lib/startOver";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { useDeviceArrivalStore } from "@/stores/deviceArrivalStore";
import { useSignInReturnStore } from "@/stores/signInReturnStore";
import { useViewAsStore } from "@/stores/viewAsStore";
import { useVoiceCallStore } from "@/stores/voiceCallStore";
import { providerLabel } from "@/models/User";
import type {
  BootstrapResponse,
  BootstrapStatus,
  ConnectCode,
  ConnectionToken,
  Identity,
  InstanceSettings,
  MeResponse,
  MintPATResponse,
  PersonalAccessToken,
  Provider,
  Session,
  SessionClient,
  User,
} from "@/models/User";
import { followEach, type LiveFollower } from "@/lib/live";
import { getGitHubLinkKey } from "@/hooks/GitHubLinkHooks";
import { finishTopologySaves } from "@/hooks/TopologyHooks";

export const getMeKey = "getMe";
const getSettingsKey = "getSettings";
export const getPATsKey = "getPATs";
export const getSessionsKey = "getSessions";
export const getIdentitiesKey = "getIdentities";
export const getBootstrapStatusKey = "getBootstrapStatus";

export const meQuery = queryOptions({
  queryKey: [getMeKey],
  queryFn: async () => {
    const me = (await api.get<MeResponse>("/api/auth/me")).data;
    // Viewing as someone answers with them, and their drafts are not this tab's.
    const accountId = me?.user?.id;
    if (accountId && !useViewAsStore.getState().target) useChatDraftStore.getState().claim(accountId);
    return me;
  },
  staleTime: 30_000,
});

export const useFetchMe = (enabled = true) => useQuery({ ...meQuery, enabled });

export const useCompleteOwnerWizard = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (instance_url: string) =>
      (await api.post<MeResponse>("/api/auth/onboarding/owner", { instance_url })).data),
    // No toast: the owner is made mid-wizard, and its Workspace ready view says so at the finish.
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: [getMeKey], refetchType: "all" });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Sets the caller's optional name/avatar override; an empty string for either field clears back to provider-sourced.
export const useUpdateProfile = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (payload: { display_name: string; avatar_override_url: string }) =>
      (await api.put<User>("/api/auth/profile", payload)).data),
    onSuccess: async () => {
      // No toast: Settings answers in its Save button and the wizard moves on.
      await client.invalidateQueries({ queryKey: [getMeKey], refetchType: "all" });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useFetchSettings = () =>
  useQuery({
    queryKey: [getSettingsKey],
    queryFn: async () => (await api.get<InstanceSettings>("/api/auth/settings")).data,
  });

export const useUpdateSettings = () =>
  useChange({
    mutationFn: requires("instance:write", async (instance_url: string) =>
      (await api.put<InstanceSettings>("/api/auth/settings", { instance_url })).data),
    // No toast: the card's Save answers, and its row already says new connection tokens use the address.
    // A license key names the address, so a new one can stop the key fitting.
    refresh: [[getSettingsKey], [getLicenseKey]],
  });

// The secret is write-only; the response never echoes it back.
export const useUpdateProviderOAuth = (provider: Provider, label: string) =>
  useChange({
    mutationFn: requires("instance:write", async (data: { client_id: string; client_secret: string }) =>
      (
        await api.put<{ provider: Provider; client_id: string; callback: string; configured: boolean }>(
          `/api/auth/settings/oauth/${provider}`,
          data,
        )
      ).data),
    refresh: [[getSettingsKey], [getBootstrapStatusKey]],
    done: (data) => data.configured ? `${label} sign-in enabled` : `${label} sign-in disabled`,
  });

// Mints and copies in one step; the caller shows the tick, so success needs no toast.
export const useCopyConnectionToken = () =>
  useChange({
    mutationFn: requires("instance:read", async () => {
      const { token } = (await api.post<ConnectionToken>("/api/auth/connection-token")).data;
      await navigator.clipboard.writeText(token);
    }),
  });

interface PATList {
  tokens: PersonalAccessToken[];
  // The tools a token may ask before; absent from an older server.
  askable_tools?: string[];
  // The tools a token with any ask-first tool always asks before too.
  always_asked?: string[];
}

export const useListPATs = () =>
  useQuery({
    queryKey: [getPATsKey],
    queryFn: async () => (await api.get<PATList>("/api/auth/tokens")).data,
  });

// The answer is the whole list, so the cache takes it as is instead of refetching.
export const useSetAskTools = (id: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (askTools: string[]) => (await api.patch<PATList>(`/api/auth/tokens/${id}`, { ask_tools: askTools })).data),
    onSuccess: (list) => client.setQueryData([getPATsKey], list),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// An empty list lifts the token's scope; the answer is the whole list, as with ask-first tools.
export const useSetPATProjects = (id: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (projectIds: string[]) => (await api.patch<PATList>(`/api/auth/tokens/${id}`, { project_ids: projectIds })).data),
    onSuccess: (list) => client.setQueryData([getPATsKey], list),
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useMintPAT = () =>
  useChange({
    mutationFn: requires("none", async ({ name, project_ids }: { name: string; project_ids: string[] }) =>
      (await api.post<MintPATResponse>("/api/auth/tokens", { name, project_ids })).data),
    refresh: [[getPATsKey]],
    done: "Token created. Copy it now. It won't be shown again.",
  });

export const useRevokePAT = () =>
  useChange({
    mutationFn: requires("none", async (id: string) =>
      (await api.delete<{ tokens: PersonalAccessToken[] }>(`/api/auth/tokens/${id}`)).data),
    refresh: [[getPATsKey]],
    done: "Token revoked",
  });

export const useListSessions = () =>
  useQuery({
    queryKey: [getSessionsKey],
    queryFn: async () => (await api.get<{ sessions: Session[] }>("/api/auth/sessions")).data,
  });

// A mutation, not a query: a code is issued only when the user asks, so visiting the page requests nothing.
export const useConnectCode = () =>
  useMutation({
    mutationFn: requires("none", async () => (await api.post<ConnectCode>("/api/auth/connect-codes")).data),
  });

// Trades the token of a link made on the server for a session; the link is used up by it.
export const useRedeemOwnerLink = () =>
  useMutation({
    mutationFn: requires("none", async (token: string) => (await api.post<{ token: string }>("/api/auth/owner-links/redeem", { token })).data),
  });

export const useSignOutSession = () =>
  useChange({
    mutationFn: requires("none", async (id: string) => api.delete(`/api/auth/sessions/${id}`)),
    refresh: [[getSessionsKey]],
  });

export const useSignOutOtherSessions = () =>
  useChange({
    mutationFn: requires("none", async () => api.delete("/api/auth/sessions/others")),
    refresh: [[getSessionsKey]],
  });

export const useFetchIdentities = () =>
  useQuery({
    queryKey: [getIdentitiesKey],
    queryFn: async () => (await api.get<{ identities: Identity[] }>("/api/auth/identities")).data.identities,
  });

// The server answers the provider's authorize URL; the browser goes there itself and comes back to the Profile section.
// The link lands back on Profile unless returnTo names another page the server allows.
export const useStartIdentityLink = (returnTo?: string) =>
  useMutation({
    mutationFn: requires("none", async (provider: Provider) =>
      (await api.post<{ url: string }>("/api/auth/identities/link", { provider, return_to: returnTo })).data),
    onSuccess: (data) => window.location.assign(data.url),
    onError: (error) => toast.error(errorMessage(error)),
  });

export const useUnlinkIdentity = () =>
  useChange({
    mutationFn: requires("none", async (provider: Provider) => api.delete(`/api/auth/identities/${provider}`)),
    // Unlinking GitHub forgets its token too, so the GitHub row goes stale with the identities.
    refresh: [[getIdentitiesKey], [getGitHubLinkKey]],
    done: (_, provider) => `${providerLabel[provider]} unlinked`,
  });

// Deletes the session server-side first; local state clears either way, since a failed delete still means leaving.
// `to` is where the signed-out app opens, such as the invitation the person is switching accounts for.
export const useLogout = (to = "/") => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async () => {
      // Leaving the view first keeps the view headers off this personal route, which the server answers 404 in a view.
      if (useViewAsStore.getState().target) {
        useViewAsStore.getState().exit();
        client.clear();
      }
      // Before the session goes, so the server still accepts them.
      await finishTopologySaves();
      await useVoiceCallStore.getState().leave();
      return api.delete("/api/auth/sessions/current");
    }),
    onSettled: () => {
      dropLineDrafts();
      forgetAccount(client);
      useSignInReturnStore.getState().clear();
      // Whoever signs in next in this tab starts from an empty memory: every store and cached read goes with the page.
      startOver(to);
    },
  });
};

// Public and unauthenticated: decides whether to show the bootstrap page before any login is reachable.
export const bootstrapStatusQuery = queryOptions({
  queryKey: [getBootstrapStatusKey],
  queryFn: async () => (await api.get<BootstrapStatus>("/api/auth/bootstrap-status")).data,
});

export const useBootstrapStatus = () => useQuery(bootstrapStatusQuery);

export const useBootstrap = () =>
  useChange({
    mutationFn: requires("none", async (data: { instance_url: string; client_id: string; client_secret: string; app_slug: string }) =>
      (await api.post<BootstrapResponse>("/api/auth/bootstrap", data)).data),
    refresh: [[getBootstrapStatusKey]],
  });

// The metadata of a session that just signed in; never the token.
interface SessionCreatedPayload {
  session_id: string;
  user_id: string;
  client: SessionClient;
  platform: string;
  label: string;
}

const refetch = (client: QueryClient, key: string) => client.invalidateQueries({ queryKey: [key], exact: true });

export const authFollower: LiveFollower = {
  // The Devices list follows a phone connecting or a device being signed out; the viewer's own phone flips the page.
  "session.created": (p: SessionCreatedPayload, { client, again }) => {
    if (!again && p.client === "phone" && p.user_id === client.getQueryData<MeResponse>([getMeKey])?.user.id) {
      useDeviceArrivalStore.getState().arrive({ id: p.session_id, platform: p.platform, label: p.label });
    }
    return refetch(client, getSessionsKey);
  },
  // The address is in every callback and in the license, and a sign-in provider's app on the sign-in page.
  "instance.settings_changed": ({ setting }: { setting: string }, { client }) =>
    Promise.all([refetch(client, getSettingsKey), refetch(client, setting === "address" ? getLicenseKey : getBootstrapStatusKey)]),
  "session.revoked": (_payload: unknown, { client }) => refetch(client, getSessionsKey),
  ...followEach(["personal_access_token.minted", "personal_access_token.revoked", "personal_access_token.updated"], (_payload: unknown, { client }) => refetch(client, getPATsKey)),
  "identity.unlinked": (_payload: unknown, { client }) => client.invalidateQueries({ queryKey: [getIdentitiesKey] }),
  // Someone else's new name or picture changes nothing in the viewer's own account.
  "account.profile_updated": ({ account_id }: { account_id: string }, { client }) =>
    account_id === client.getQueryData<MeResponse>([getMeKey])?.user.id && refetch(client, getMeKey),
};
