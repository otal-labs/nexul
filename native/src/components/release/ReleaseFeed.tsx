import { LegendList } from "@legendapp/list/react-native";
import { useRouter } from "expo-router";
import { useCallback } from "react";

import { RELEASE_TICKET_LIMIT, releaseStateLabel, releaseTicketKey } from "@nexul/client-core/releases";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ReleaseStateMark } from "@/components/release/ReleaseStateMark";
import { ReleaseTicketRow } from "@/components/release/ReleaseTicketRow";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { useScreenList } from "@/components/screen/Screen";
import { SectionHead } from "@/components/SectionHead";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchReleaseTickets } from "@/hooks/ReleaseHooks";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useReadAhead } from "@/lib/readAhead";
import type { Release, ReleaseEntry } from "@/models/Release";

const entryKey = (entry: ReleaseEntry) => entry.id;

export const ReleaseFeed = ({ release, error }: { release: Release; error: Error | null }) => {
  const router = useRouter();
  const { progressViewOffset: _, ...list } = useScreenList();
  const tickets = useFetchReleaseTickets(release.id);
  const { data: projects } = useFetchProjects();
  const project = projects?.find((p) => p.id === release.project_id);
  const readAhead = useReadAhead();
  const open = useCallback(
    (id: string) => {
      readAhead(ticketQuery.options(id, ""));
      router.push(`/board/ticket/${id}`);
    },
    [router, readAhead],
  );
  const renderItem = useCallback(
    ({ item }: { item: ReleaseEntry }) => <ReleaseTicketRow entry={item} ticketKey={releaseTicketKey(item, projects)} onOpen={open} />,
    [projects, open],
  );
  const { data } = tickets;
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={data?.items ?? []}
      keyExtractor={entryKey}
      renderItem={renderItem}
      estimatedItemSize={58}
      ListHeaderComponent={
        <>
          <RecordTitle
            eyebrow={project?.name}
            title={release.name}
            leading={<ReleaseStateMark state={release.state} />}
            meta={[releaseStateLabel(release.state), release.date, release.archived && "Archived"].filter(Boolean).join(" · ")}
          />
          {error && <ErrorDisplay error={error} />}
          <SectionHead trailing={data && String(data.total)}>Tickets</SectionHead>
          {tickets.isPending && <Skeleton message="Loading its tickets" sub mark={0} />}
          {tickets.error && <ErrorDisplay error={tickets.error} />}
        </>
      }
      ListEmptyComponent={
        <>
          {data && <Text className="px-5 py-2 text-label text-muted-foreground">No tickets you can open are in this release.</Text>}
        </>
      }
      ListFooterComponent={
        <>
          {data && data.total > RELEASE_TICKET_LIMIT && (
            <Text className="px-5 py-3 text-row text-muted-foreground">{`Showing the first ${RELEASE_TICKET_LIMIT} of ${data.total} tickets.`}</Text>
          )}
        </>
      }
    />
  );
};
