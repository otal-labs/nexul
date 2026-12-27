import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import {
  getHarnessResolveKey,
  useFetchHarnessProjects,
  useFetchHarnessProviders,
  useHarnessReadiness,
  useListComputers,
  useListOrderComputers,
  useListRunnableComputers,
  useModelComputerId,
} from "@/hooks/PairingHooks";
import type { LiveFollower } from "@/lib/live";
import { COMPUTER_DEFAULT, findModel, slugName, type ModelPick } from "@/models/ModelPick";
import {
  linkSaysSomething,
  type HarnessProvider,
  type PairingDefaults,
  type PlacementAnswer,
  type PlacementAsk,
  type ProjectLink,
  type ProjectLinkFormData,
  type ReadinessLink,
  canOpenRun,
} from "@/models/Pairing";
import type { Play } from "@/models/Play";
import { sharedComputerName } from "@/models/SharedComputer";

export const getProjectLinksKey = "getProjectLinks";

// The caller's own links, one per project they linked and can still open (ADR 0102).
export const useFetchProjectLinks = () =>
  useQuery({
    queryKey: [getProjectLinksKey],
    queryFn: async () => (await api.get<{ links: ProjectLink[] }>("/api/pairing/projects")).data.links,
  });

// The part of a play that decides where its runs can go.
type RunBlockPlay = Pick<Play, "repository" | "model">;

// What blocks a play in the project and where it is fixed: no message when one can start, or when it would ask where;
// undefined until readiness has loaded. A play whose own model can't run opens when another would, since its dialog takes one.
export const useRunBlock = (projectId: string, play?: RunBlockPlay): { message: string; link?: ReadinessLink } | undefined => {
  const readiness = useHarnessReadiness(projectId, play?.repository === "tests", play?.model);
  const others = useHarnessReadiness(projectId, play?.repository === "tests");
  if (readiness === undefined || others === undefined) return undefined;
  if (readiness.state === "ready" || canOpenRun(readiness) || canOpenRun(others)) return { message: "" };
  return readiness;
};

// Why no play can start in the project, "" when one can; undefined until readiness has loaded.
export const useRunBlockedReason = (projectId: string, play: RunBlockPlay): string | undefined => useRunBlock(projectId, play)?.message;

// A link changes which computer the caller's turns in that project land on, so readiness refetches with it.
export const invalidateProjectLinks = (client: QueryClient) =>
  Promise.all([
    client.invalidateQueries({ queryKey: [getProjectLinksKey] }),
    client.invalidateQueries({ queryKey: [getHarnessResolveKey] }),
  ]);

export const projectLinkFollower: LiveFollower = {
  "computer.placement_changed": (_p: unknown, { client }) => client.invalidateQueries({ queryKey: [getProjectLinksKey] }),
};

export const useSetProjectLink = (projectId: string, projectName: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async (input: ProjectLinkFormData) =>
      (await api.put<ProjectLink>(`/api/pairing/projects/${projectId}`, input)).data),
    onSuccess: async () => {
      await invalidateProjectLinks(client);
      toast.success(`${projectName} saved`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

export const useClearProjectLink = (projectId: string, projectName: string) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: requires("none", async () => {
      await api.delete(`/api/pairing/projects/${projectId}`);
    }),
    onSuccess: async () => {
      await invalidateProjectLinks(client);
      toast.success(`${projectName} uses your defaults`);
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
};

// A run's computer and T3 project by name, never by id: an id is no name, so one that no longer resolves reads as unknown.
// Only its owner may list a shared computer's projects, so it goes by its own name alone.
export const useHarnessPlaceName = (computerId: string, harnessProjectId: string) => {
  const computers = useListRunnableComputers();
  const projects = useFetchHarnessProjects(computerId);
  const computer = computers.data?.find((c) => c.id === computerId);
  const project = projects.data?.find((p) => p.id === harnessProjectId)?.title ?? "Unknown project";
  return {
    name: computer?.shared ? sharedComputerName(computer) : `${computer?.name ?? "Unknown computer"} · ${project}`,
    isPending: computers.isPending || (computerId !== "" && projects.isPending),
  };
};

const USES_DEFAULTS = "Uses defaults";

// A pick by its model's name once the computer lists it, else its slug; an empty pick is the computer's default.
const modelName = (providers: HarnessProvider[] | undefined, pick: ModelPick) =>
  pick.model ? (findModel(providers ?? [], pick)?.name ?? slugName(pick.model)) : "";

// "oscar-mini +2": the first computer by name and how many more, so a list preview never runs long.
const computersLabel = (names: string[]) => (names.length > 1 ? `${names[0]} +${names.length - 1}` : (names[0] ?? ""));

// "build-box +1 · Sonnet 5": what the link changes, the computers then the model; undefined while names load.
export const useProjectLinkSummary = (link: ProjectLink | undefined): string | undefined => {
  const computers = useListComputers();
  const modelComputer = useModelComputerId(link?.computers);
  const { data: providers, isPending } = useFetchHarnessProviders(modelComputer);
  if (!linkSaysSomething(link)) return USES_DEFAULTS;
  if (computers.isPending || (link?.model && modelComputer !== "" && isPending)) return undefined;

  const names = link?.computers.map((id) => computers.data?.find((c) => c.id === id)?.name ?? "Unknown computer") ?? [];
  const model = modelName(providers, { provider: link?.provider ?? "", model: link?.model ?? "" });
  return [computersLabel(names), model].filter(Boolean).join(" · ");
};

// "oscar-mini +2 · Sonnet 5": your order's first computer, then the model; undefined while the model's name loads.
export const useDefaultsSummary = (defaults: PairingDefaults | undefined): string | undefined => {
  const { data: ordered } = useListOrderComputers();
  const modelComputer = useModelComputerId();
  const { data: providers, isPending } = useFetchHarnessProviders(modelComputer);
  if (!defaults || (defaults.model && modelComputer !== "" && isPending)) return undefined;

  const model = modelName(providers, { provider: defaults.provider ?? "", model: defaults.model ?? "" }) || COMPUTER_DEFAULT;
  return [computersLabel((ordered ?? []).map((c) => c.name)), model].filter(Boolean).join(" · ");
};

// Where the viewer's runs in a project land now, one answer per ask, in one read however many plays share it.
export const useProjectPlacement = (projectId: string, asks: PlacementAsk[]) => {
  return useQuery({
    queryKey: [getHarnessResolveKey, "placement", projectId, asks],
    queryFn: async () => {
      const named = asks.some((ask) => ask.model !== "");
      const query = new URLSearchParams(
        asks.flatMap((ask) => [["needs", ask.needs.join(",")], ...(named ? [["provider", ask.provider], ["model", ask.model]] : [])]),
      );
      return (await api.get<{ answers: PlacementAnswer[] }>(`/api/pairing/projects/${projectId}/placement?${query}`)).data.answers;
    },
    enabled: projectId !== "" && asks.length > 0,
  });
};
