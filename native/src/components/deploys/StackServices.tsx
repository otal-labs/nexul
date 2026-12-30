import { useRouter } from "expo-router";

import { shownServices } from "@nexul/client-core/stackServices";

import { ContainerRow } from "@/components/deploys/ContainerRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchStackServices } from "@/hooks/StackHooks";
import { containerUp, type Container, type Stack } from "@/models/Stack";

// "2 up", or how many of them when some aren't.
const upLine = (containers: Container[], stack: Stack) => {
  const ill = new Set([...(stack.outages ?? []), ...(stack.degraded ?? [])].map((episode) => episode.service));
  const up = containers.filter((c) => containerUp(c) && !ill.has(c.name)).length;
  return up === containers.length ? `${up} up` : `${up} of ${containers.length} up`;
};

export const StackServices = ({ stack, canReadLogs }: { stack: Stack; canReadLogs: boolean }) => {
  const router = useRouter();
  const { data: listed, error, isPending } = useFetchStackServices(stack.id);
  const containers: Container[] | undefined = listed && shownServices(listed, stack);
  const logsOpener = (service: string) => {
    if (!canReadLogs || !listed?.some((c) => c.name === service)) return undefined;
    return () => router.push({ pathname: "/deploys/stack/[id]/logs/[service]", params: { id: stack.id, service } });
  };
  return (
    <Well title="Services" trailing={containers && containers.length > 0 && upLine(containers, stack)}>
      {isPending && <Skeleton message="Loading services" rows={2} mark={9} sub className="px-4" />}
      {error && <ErrorDisplay error={error} className="px-4" />}
      {containers && containers.length === 0 && <Text className="px-4 pb-3 pt-1 text-label text-muted-foreground">No services parsed yet.</Text>}
      {containers?.map((c) => {
        const outage = stack.outages?.find((o) => o.service === c.name);
        const degraded = stack.degraded?.find((d) => d.service === c.name);
        const episodeId = (outage ?? degraded)?.id;
        return (
          <ContainerRow
            key={c.id}
            container={c}
            onOpenLogs={logsOpener(c.name)}
            outage={outage}
            degraded={degraded}
            onOpenEpisode={() => episodeId && router.push({ pathname: "/deploys/stack/[id]/episodes/[episodeId]", params: { id: stack.id, episodeId } })}
          />
        );
      })}
    </Well>
  );
};
