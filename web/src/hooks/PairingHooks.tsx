import { queryOptions, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import type { AxiosError } from "axios";
import { toast } from "sonner";

import { burstQuietMs, createAfterBurst } from "@nexul/client-core/afterBurst";
import { orderComputers } from "@nexul/client-core/computerOrder";
import { requires } from "@nexul/client-core/requires";

import { api, errorMessage, type ApiErrorBody } from "@/api/client";
import { getLiveSessionsKey } from "@/hooks/LiveSessionHooks";
import { useChange } from "@/hooks/useChange";
import { getPATsKey } from "@/hooks/AuthHooks";
import type { ModelPick } from "@/models/ModelPick";
import {
  HARNESS_READINESS_COPY,
  SHARED_READINESS_COPY,
  PAIR_FIELDS,
  leftoverSessionNote,
  type Computer,
  type HarnessProject,
  type HarnessProjects,
  type HarnessProvider,
  type HarnessReadiness,
  type MCPToken,
  type MintedMCPToken,
  type OptionSetting,
  type PairField,
  type PairingDefaults,
  type PairingDefaultsFormData,
  type PassOver,
  hasLiveSession,
  passOverLines,
} from "@/models/Pairing";
import { missingToolOf } from "@/models/ComputerTools";
import { ownComputers } from "@/models/SharedComputer";
import { notViewing } from "@/stores/viewAsStore";
import { followEach, type LiveFollower } from "@/lib/live";
import type { RunFrame } from "@/models/Trail";
import { answered } from "@/lib/queryAnswered";

export const getComputersKey = "getComputers";
export const getPairingDefaultsKey = "getPairingDefaults";
export const getHarnessProjectsKey = "getHarnessProjects";
export const getPairingPresenceKey = "getPairingPresence";
export const getHarnessProvidersKey = "getHarnessProviders";
export const getHarnessResolveKey = "getHarnessResolve";
export const getMCPTokenKey = "getMCPToken";

// The NotConfiguredReason values a pressed play's preview can fail with, mapped onto HarnessReadiness states; any other
// reason names one computer that can't take it, which reads like none can.
const RESOLVE_REASON_TO_STATE: Record<string, Exclude<HarnessReadiness["state"], "ready">> = {
  unpaired: "unpaired",
  expired_token: "expired",
  needs_location: "needs_location",
  offline: "offline",
};

interface ResolveResponse {
  ok: boolean;
  reason?: string;
  // The computer it lands on, or one of those that refused, is someone else's, shared with the viewer.
  shared?: boolean;
  computer_id?: string;
  harness_project_id?: string;
  provider?: string;
  model?: string;
  model_options?: OptionSetting[];
  passed_over?: PassOver[];
}

// The blocked state for a refused preview: its own copy, with every computer's reason after it when the server named them.
const blockedReadiness = (data: ResolveResponse): HarnessReadiness => {
  const state = RESOLVE_REASON_TO_STATE[data.reason ?? ""] ?? "no_computer_ready";
  const copy = (data.shared && SHARED_READINESS_COPY[state]) || HARNESS_READINESS_COPY[state];
  const passes = state === "needs_location" ? [] : (data.passed_over ?? []);
  const message = passes.length > 0 ? `${copy.message} ${passOverLines(passes)}.` : copy.message;
  const link = copy.link;
  // Offline is the refusal of the one computer there was.
  const computerId = state === "offline" ? passes[0]?.computer_id : undefined;
  return { state, message, passedOver: passes, ...(computerId && { computerId }), ...(link && { link }) };
};

// One request lists the viewer's computers and those shared with them; each hook selects its half.
export const computersQuery = queryOptions({
  queryKey: [getComputersKey],
  queryFn: async () => (await api.get<{ computers: Computer[] }>("/api/pairing/computers")).data.computers,
});

export const useListComputers = () => useQuery({ ...computersQuery, select: ownComputers, enabled: notViewing });

// Every computer the viewer may run on: their own and every one shared with them, added to the order or not.
export const useListRunnableComputers = () => useQuery({ ...computersQuery, enabled: notViewing });

// The run order: your own computers and the shared ones you added (ADR 0211).
export const useListOrderComputers = () => useQuery({ ...computersQuery, select: orderComputers<Computer>, enabled: notViewing });

// The field each failure belongs to, from the error envelope's errors map; empty when the failure has no field.
export const pairFieldErrors = (error: unknown): [PairField, string][] => {
  const errors = (error as AxiosError<ApiErrorBody> | null)?.response?.data?.errors ?? {};
  return PAIR_FIELDS.flatMap((field): [PairField, string][] => {
    const message = errors[field]?.[0];
    return message ? [[field, message]] : [];
  });
};

// The note carries commands to copy, so it stays until closed.
const sessionNoteToast = (note?: string) => (note ? { description: note, duration: Infinity, closeButton: true } : undefined);

export const useDeleteComputer = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (computer: Computer) => {
      await api.delete(`/api/pairing/computers/${computer.id}`);
    }),
    onSuccess: async (_, computer) => {
      await client.invalidateQueries({ queryKey: [getComputersKey] });
      await client.invalidateQueries({ queryKey: [getPATsKey] });
      toast.success("Computer removed", sessionNoteToast(leftoverSessionNote(computer)));
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Setups that never enrolled hold no session, so clearing them is one delete each and one note.
export const useClearUnfinishedComputers = () =>
  useChange({
    mutationFn: requires("none", async (computers: Computer[]) => {
      await Promise.all(computers.map((c) => api.delete(`/api/pairing/computers/${c.id}`)));
    }),
    refresh: [[getComputersKey]],
    done: (_, computers) => computers.length === 1 ? "Setup cleared" : `${computers.length} setups cleared`,
  });

// Metadata only; the raw token exists solely on the mint mutation's data.
export const useFetchMCPToken = (computerId: string) =>
  useQuery({
    queryKey: [getMCPTokenKey, computerId],
    queryFn: async () =>
      (await api.get<{ mcp_token: MCPToken | null }>(`/api/pairing/computers/${computerId}/mcp-token`)).data.mcp_token,
  });

const invalidateMCPToken = async (client: QueryClient, computerId: string) => {
  await client.invalidateQueries({ queryKey: [getMCPTokenKey, computerId] });
  await client.invalidateQueries({ queryKey: [getPATsKey] });
};

export const useMintMCPToken = (computerId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async () =>
      (await api.post<MintedMCPToken>(`/api/pairing/computers/${computerId}/mcp-token`)).data),
    onSuccess: async () => {
      await invalidateMCPToken(client, computerId);
      toast.success("MCP token created. Copy it now. It won't be shown again.");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useRevokeMCPToken = (computerId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async () => {
      await api.delete(`/api/pairing/computers/${computerId}/mcp-token`);
    }),
    onSuccess: async () => {
      await invalidateMCPToken(client, computerId);
      toast.success("MCP token revoked");
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Each change after the first read arrives as computer.presence_changed, which the pairing follower patches in.
export const useFetchPresence = () =>
  useQuery({
    queryKey: [getPairingPresenceKey],
    queryFn: async () => (await api.get<{ computers: Record<string, string> }>("/api/pairing/presence")).data.computers,
    enabled: notViewing,
  });

// Whether readiness has answered, for a page that holds its layout until the note above its play buttons is known.
export const useHarnessReadinessAnswered = (projectId: string, enabled: boolean) => {
  const resolve = useQuery({ ...resolveQuery(projectId, false), enabled });
  const presence = useFetchPresence();
  return answered(resolve) && (!enabled || answered(presence));
};

const NO_MODEL: ModelPick = { provider: "", model: "" };

// Joins the read-only resolve route, where a pressed play would land now (ADR 0165), with presence: ready needs both a
// computer and a connected session. Presence holds the viewer's own computers only, so for a shared one resolve's answer,
// which read its runner's connection and T3 Code's state, stands alone.
// Returns undefined while either query is loading, so callers never flash "offline" before presence has an answer.
// tests is a play that works in the project's tests repository, which can land in another checkout (ADR 0204); own is the
// play's own model, which a computer has to offer (ADR 0609).
const resolveQuery = (projectId: string | undefined, tests: boolean, { provider, model }: ModelPick = NO_MODEL) => ({
  queryKey: [getHarnessResolveKey, projectId ?? null, tests, provider, model],
  queryFn: async () =>
    (
      await api.get<ResolveResponse>("/api/pairing/resolve", {
        params: { ...(projectId && { project_id: projectId }), ...(tests && { tests: true }), ...(model && { provider, model }) },
      })
    ).data,
});

export const useHarnessReadiness = (projectId?: string, tests = false, own?: ModelPick): HarnessReadiness | undefined => {
  const resolve = useQuery(resolveQuery(projectId, tests, own));
  const presence = useFetchPresence();

  if (resolve.isPending || presence.isPending || !resolve.data) {
    return undefined;
  }
  if (!resolve.data.ok) {
    return blockedReadiness(resolve.data);
  }
  const computerId = resolve.data.computer_id ?? "";
  const state = resolve.data.shared ? "connected" : presence.data?.[computerId];
  if (state === "rejected") {
    return { state: "expired", ...HARNESS_READINESS_COPY.expired };
  }
  if (state !== "connected") {
    return { state: "offline", computerId, ...HARNESS_READINESS_COPY.offline };
  }
  return {
    state: "ready",
    computerId,
    harnessProjectId: resolve.data.harness_project_id ?? "",
    provider: resolve.data.provider ?? "",
    model: resolve.data.model ?? "",
    modelOptions: resolve.data.model_options ?? [],
    passedOver: resolve.data.passed_over ?? [],
  };
};

// One request reads the computer's T3 projects and whether its session may clone; each hook selects its half.
const harnessProjectsQuery = (computerId: string) =>
  queryOptions({
    queryKey: [getHarnessProjectsKey, computerId],
    queryFn: async () => (await api.get<HarnessProjects>(`/api/pairing/computers/${computerId}/projects`)).data,
    enabled: !!computerId,
    retry: false,
    staleTime: 60_000,
  });

// Comes from the computer's live T3 server, so consumers fall back to manual id entry on error.
export const useFetchHarnessProjects = (computerId: string) =>
  useQuery({ ...harnessProjectsQuery(computerId), select: (data) => data.projects });

// False for a computer paired before Nexul could clone there; it needs pairing again.
export const useCanCloneOnComputer = (computerId: string) =>
  useQuery({ ...harnessProjectsQuery(computerId), select: (data) => data.can_clone });

// The new project lands in the cached list at once, since T3 registers it before the clone finishes.
const useAddHarnessProject = <V,>(computerId: string, body: (input: V) => object, message: (project: HarnessProject, input: V) => string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (input: V) => (await api.post<HarnessProject>(`/api/pairing/computers/${computerId}/projects`, body(input))).data),
    onSuccess: (project, input) => {
      client.setQueryData<HarnessProjects>([getHarnessProjectsKey, computerId], (old) => old && { ...old, projects: [...old.projects, project] });
      void client.invalidateQueries({ queryKey: [getHarnessProjectsKey, computerId], exact: true });
      toast.success(message(project, input));
    },
    onError: (error) => {
      // A missing tool is toasted by the button that started the clone, with its offer to install it.
      if (missingToolOf(error)) return;
      toast.error(errorMessage(error));
    },
  });
};

export const useCloneHarnessProject = (computerId: string) =>
  useAddHarnessProject(computerId, (repository: string) => ({ repository }), (project, repository) => `Cloning ${repository} into ${project.path}`);

export const useCreateEmptyHarnessProject = (computerId: string) =>
  useAddHarnessProject(computerId, (name: string) => ({ name }), (project) => `Added ${project.title} at ${project.path}`);

// Same live-server caveat as useFetchHarnessProjects: falls back to manual provider/model entry on error.
export const useFetchHarnessProviders = (computerId: string) => {
  const client = useQueryClient();
  return useQuery({
    queryKey: [getHarnessProvidersKey, computerId],
    queryFn: async () => {
      const computer = client.getQueryData(computersQuery.queryKey)?.find((c) => c.id === computerId);
      if (computer && !hasLiveSession(computer)) throw new Error("This computer's session has expired. Re-pair it first.");
      return (await api.get<{ providers: HarnessProvider[] }>(`/api/pairing/computers/${computerId}/providers`)).data.providers;
    },
    enabled: !!computerId,
    retry: false,
    staleTime: 60_000,
  });
};

// The computer to list models from: the first of `ids`, or of the person's order, that is online, because an offline
// one can't answer; the first of them when none is.
export const useModelComputerId = (ids: string[] = []) => {
  const { data: computers } = useListComputers();
  const { data: presence } = useFetchPresence();
  const order = ids.length > 0 ? ids : (computers ?? []).map((c) => c.id);
  const online = (id: string) => presence?.[id] === "connected" || computers?.find((c) => c.id === id)?.runner?.connected === true;
  return order.find(online) ?? order[0] ?? "";
};

export const useFetchPairingDefaults = () =>
  useQuery({
    queryKey: [getPairingDefaultsKey],
    queryFn: async () => (await api.get<PairingDefaults>("/api/pairing/defaults")).data,
  });

export const useUpdatePairingDefaults = () =>
  useChange({
    mutationFn: requires("none", async (input: PairingDefaultsFormData) =>
      (await api.put<PairingDefaults>("/api/pairing/defaults", input)).data),
    refresh: [[getPairingDefaultsKey]],
  });

// The order is the person's alone and every runs-at-once row reads from it, so it lands in the list at once and rolls
// back if the server refuses it.
export const useReorderComputers = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (ids: string[]) => {
      await api.put("/api/pairing/computers/order", { computer_ids: ids });
    }),
    onMutate: async (ids) => {
      await client.cancelQueries({ queryKey: [getComputersKey] });
      const before = client.getQueryData<Computer[]>([getComputersKey]);
      client.setQueryData<Computer[]>([getComputersKey], (old) =>
        old && [...old].sort((a, b) => rank(ids, a.id) - rank(ids, b.id)).map((c) => (ids.includes(c.id) ? { ...c, position: ids.indexOf(c.id) } : c)),
      );
      return { before };
    },
    onError: (error, _ids, context) => {
      client.setQueryData([getComputersKey], context?.before);
      toast.error(errorMessage(error));
    },
    onSettled: () => Promise.all([client.invalidateQueries({ queryKey: [getComputersKey] }), client.invalidateQueries({ queryKey: [getHarnessResolveKey] })]),
  });
};

// Shared computers outside the order sort after it, as the server lists them.
const rank = (ids: string[], id: string) => {
  const i = ids.indexOf(id);
  return i < 0 ? ids.length : i;
};

export interface ComputerSettingsInput {
  runs_at_once?: number;
  chat_project_id?: string;
  shell_enabled?: boolean;
  plays_off?: boolean;
  auto_plays_off?: boolean;
  skip_when_spent?: boolean;
  labels?: string[];
}

// A computer's runs at once, chat folder and commands switch apply the moment they are picked, like the appearance settings.
export const useUpdateComputerSettings = (computerId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (input: ComputerSettingsInput) =>
      (await api.patch<Computer>(`/api/pairing/computers/${computerId}`, input)).data),
    onSuccess: (computer) => {
      client.setQueryData<Computer[]>([getComputersKey], (old) => old?.map((c) => (c.id === computer.id ? { ...c, ...pick(computer) } : c)));
      void client.invalidateQueries({ queryKey: [getHarnessResolveKey] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// Its own route: only the owner's own session may show or hide their sessions, never a token (ADR 0485).
export const useShowSessions = (computerId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (on: boolean) => {
      await api.put(`/api/pairing/computers/${computerId}/show-sessions`, { on });
      return on;
    }),
    onSuccess: (on) => {
      patchShown(client, computerId, on);
      return client.invalidateQueries({ queryKey: [getLiveSessionsKey] });
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

const patchShown = (client: QueryClient, computerId: string, on: boolean) =>
  client.setQueryData<Computer[]>([getComputersKey], (old) => old?.map((c) => (c.id === computerId ? { ...c, show_sessions: on } : c)));

const pick = (c: Computer) => ({ runs_at_once: c.runs_at_once, chat_project_id: c.chat_project_id, shell_enabled: c.shell_enabled, plays_off: c.plays_off ?? false, auto_plays_off: c.auto_plays_off ?? false, skip_when_spent: c.skip_when_spent ?? false, labels: c.labels ?? [] });

// Pairing frames name the computer they are about (internal/pairing/events.go).
interface ComputerPayload {
  computer_id: string;
}

// The state is "" once Nexul no longer holds a connection to the computer.
interface PresencePayload extends ComputerPayload {
  state: string;
}

const refetchComputers = (client: QueryClient, readiness: boolean) =>
  Promise.all([client.invalidateQueries({ queryKey: [getComputersKey] }), readiness && client.invalidateQueries({ queryKey: [getHarnessResolveKey] })]);

const afterTeamFrames = createAfterBurst(burstQuietMs);

export const pairingFollower: LiveFollower = {
  // A computer row goes from pairing to paired, goes away, loses the tunnel it was paired through, or shows its T3 Code's new version.
  ...followEach(["computer.paired", "computer.removed", "computer.harness_switched", "computer.tunnel_removed"], (_p: unknown, { client }) => refetchComputers(client, true)),
  // A computer row and readiness follow its personal runner enrolling, connecting and going away.
  "runner.personal_changed": (_p: unknown, { client }) => refetchComputers(client, true),
  // The person's own order, defaults, and each computer's name, switches and runs at once, changed in another of their tabs.
  "computer.placement_changed": (_p: unknown, { client }) =>
    Promise.all([refetchComputers(client, true), client.invalidateQueries({ queryKey: [getPairingDefaultsKey] })]),
  // A computer row follows a failed pairing's reason.
  "computer.pair_failed": (_p: unknown, { client }) => refetchComputers(client, false),
  // A computer row, its readiness and its pickers follow its facts, T3 Code answering among them.
  "computer.facts_changed": ({ computer_id }: ComputerPayload, { client }) =>
    Promise.all([
      refetchComputers(client, true),
      client.invalidateQueries({ queryKey: [getHarnessProvidersKey, computer_id], exact: true }),
    ]),
  // Readiness follows Nexul's held connection to a computer's T3 Code; the frame carries the whole new state.
  "computer.presence_changed": ({ computer_id, state }: PresencePayload, { client }) => {
    client.setQueryData<Record<string, string>>([getPairingPresenceKey], (old) => {
      if (!old) return old;
      const next = { ...old, [computer_id]: state };
      if (!state) delete next[computer_id];
      return next;
    });
    return client.invalidateQueries({ queryKey: [getLiveSessionsKey] });
  },
  "computer.sessions_changed": ({ computer_id, shown }: ComputerPayload & { shown?: boolean }, { client }) => {
    if (shown !== undefined) patchShown(client, computer_id, shown);
    return client.invalidateQueries({ queryKey: [getLiveSessionsKey] });
  },
  // Several sessions of several teammates may change at once, so a burst is one read.
  "computer.team_sessions_changed": (_p: unknown, { client }) => afterTeamFrames("team", () => client.invalidateQueries({ queryKey: [getLiveSessionsKey] })),
  // On a lent computer the owner's own list leaves out what an agent opened by itself; the other person's runs may land elsewhere.
  "computer.grant_changed": (_p: unknown, { client }) => Promise.all([refetchComputers(client, true), client.invalidateQueries({ queryKey: [getLiveSessionsKey] })]),
  // Teammates' sessions also follow whatever may open or close a project or an account.
  ...followEach(
    [
      "access.grant.changed", "role.updated", "workspace.member.added", "workspace.member.removed", "workspace.member.updated",
      "workspace.archived", "workspace.restored", "project.deleted", "project.updated", "ticket.project_changed", "account.disabled", "account.reactivated", "account.removed",
    ],
    (_p: unknown, { client }) => client.invalidateQueries({ queryKey: [getLiveSessionsKey] }),
  ),
  // The pickers' "needs setup" tags and the settings dot follow a setup turn confirming or withdrawing a provider.
  ...followEach(["computer.setup_confirmed", "computer.setup_unconfirmed", "computer.setup_finished"], ({ computer_id }: ComputerPayload, { client }) =>
    Promise.all([
      client.invalidateQueries({ queryKey: [getHarnessProvidersKey, computer_id], exact: true }),
      refetchComputers(client, false),
    ]),
  ),
  // A computer's "n of m running" follows a run starting and ending; the frames between carry only its steps.
  "play.run": ({ state, ended_at }: RunFrame, { client }) =>
    (state === "starting" || ended_at !== null) && client.invalidateQueries({ queryKey: [getComputersKey] }),
  // A computer row's MCP token line follows a mint or revoke from setup, the row, or an MCP tool.
  ...followEach(["personal_access_token.minted", "personal_access_token.revoked"], ({ computer_id }: Partial<ComputerPayload>, { client }) =>
    computer_id && client.invalidateQueries({ queryKey: [getMCPTokenKey, computer_id], exact: true }),
  ),
};

// Puts a computer shared with you in your run order, or takes it out; it stays shared either way.
export const useSetInOrder = (computerId: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (inOrder: boolean) => {
      const url = `/api/pairing/computers/${computerId}/order`;
      await (inOrder ? api.post(url) : api.delete(url));
    }),
    onSettled: () => Promise.all([client.invalidateQueries({ queryKey: [getComputersKey] }), client.invalidateQueries({ queryKey: [getHarnessResolveKey] })]),
    onError: (error) => toast.error(errorMessage(error)),
  });
};
