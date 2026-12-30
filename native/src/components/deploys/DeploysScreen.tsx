import { useRouter } from "expo-router";
import { useCallback, useMemo } from "react";

import { StackFeed } from "@/components/deploys/StackFeed";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HandOff, useLoaderShown } from "@/components/HandOff";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { ClipboardCheck, Rocket, Search } from "@/components/ui/glyphs";
import { stackQuery, useFetchCatalog, useFetchStacksWithLatestDeploy } from "@/hooks/StackHooks";
import { useReadAhead } from "@/lib/readAhead";

export const DeploysScreen = () => {
  const router = useRouter();
  const readAhead = useReadAhead();
  const open = useCallback(
    (id: string) => {
      readAhead(stackQuery.options(id));
      router.push(`/deploys/stack/${id}`);
    },
    [readAhead, router],
  );
  const { data, error, isPending } = useFetchStacksWithLatestDeploy();
  // One read says how every stack is doing; without it the list still says how each last deploy went.
  const { data: catalog } = useFetchCatalog();
  const health = useMemo(() => catalog && new Map(catalog.map((entry) => [entry.id, entry.health])), [catalog]);
  const waited = useLoaderShown(isPending);
  const listed = !!data && data.length > 0;

  return (
    <Screen
      root
      title="Deploys"
      actions={
        <>
          <CapsuleButton icon={Search} label="Search" onPress={() => router.push("/more/search")} />
          <CapsuleButton icon={ClipboardCheck} label="Catalog" onPress={() => router.push("/deploys/catalog")} />
        </>
      }
    >
      {!listed && (
        <ScreenFill>
          {isPending && <Skeleton message="Loading stacks" mark={9} className="pt-12" />}
          {error && <ErrorDisplay error={error} />}
          {data && !error && <EmptyState icon={Rocket} title="Nothing deployed yet" message="Stacks set up on the web show their deploys here." />}
        </ScreenFill>
      )}
      {listed && (
        <HandOff after={waited}>
          <StackFeed rows={data} health={health} onSelect={open} />
        </HandOff>
      )}
    </Screen>
  );
};
