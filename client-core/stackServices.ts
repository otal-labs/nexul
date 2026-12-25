import { ContainerStatus, DeployStrategy } from "@nexul/client-core/deployStates";
import type { DegradedEpisode, ServiceOutage } from "@nexul/client-core/episode";

interface ListedService {
  id: string;
  stack_id: string;
  name: string;
  status: ContainerStatus;
}

interface ServicesOwner {
  id: string;
  slug: string;
  strategy: DeployStrategy;
  outages?: ServiceOutage[] | undefined;
  degraded?: DegradedEpisode[] | undefined;
}

// A service known only from its open episode: its container started, but no deploy that succeeded has listed it, so the server
// opens neither its logs nor a terminal in it.
interface EpisodeService extends ListedService {
  declared: Record<string, never>;
}

// Before its first listing a compose stack made without its file holds one row, a guess named after the stack
// (internal/deploy's IsPlaceholder).
const isGuess = (services: readonly ListedService[], stack: ServicesOwner): boolean =>
  services.length === 1 && stack.strategy === DeployStrategy.Compose && services[0]?.name === stack.slug && services[0].status === ContainerStatus.Pending;

// The services a stack's page shows: those listed, and one for each open episode that names a service not among them, which
// takes the guess's place. So the rows never say less than Health does.
export const shownServices = <S extends ListedService>(services: S[], stack: ServicesOwner | undefined): (S | EpisodeService)[] => {
  if (!stack) return services;
  const known = new Set(services.map((s) => s.name));
  const unlisted: EpisodeService[] = [];
  const add = (episode: ServiceOutage | DegradedEpisode, status: ContainerStatus) => {
    if (known.has(episode.service)) return;
    known.add(episode.service);
    unlisted.push({ id: episode.id, stack_id: stack.id, name: episode.service, status, declared: {} });
  };
  stack.outages?.forEach((o) => add(o, ContainerStatus.Exited));
  stack.degraded?.forEach((d) => add(d, ContainerStatus.Running));
  if (unlisted.length > 0 && isGuess(services, stack)) return unlisted;
  return [...services, ...unlisted];
};
