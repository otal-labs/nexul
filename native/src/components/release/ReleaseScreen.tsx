import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { ScrollView, View } from "react-native";

import { RELEASE_TICKET_LIMIT, releaseTicketKey } from "@nexul/client-core/releases";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { ReleaseStateMark } from "@/components/release/ReleaseStateMark";
import { ReleaseTicketRow } from "@/components/release/ReleaseTicketRow";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Text } from "@/components/ui/text";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchRelease, useFetchReleaseTickets } from "@/hooks/ReleaseHooks";

// A release and the tickets of it the viewer may open; a ticket in a project they cannot read is neither shown nor counted.
export const ReleaseScreen = () => {
  const router = useRouter();
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: release, error, isPending } = useFetchRelease(id);
  const tickets = useFetchReleaseTickets(id);
  const { data: projects } = useFetchProjects();
  const project = projects?.find((p) => p.id === release?.project_id);

  return (
    <ProjectRevokedGate projectId={release?.project_id}>
      <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
        <Stack.Screen options={{ title: "Release" }} />
        {isPending && <LoadingDisplay message="Loading the release" />}
        {error && <ErrorDisplay error={error} notFound="This release doesn't exist or you can't open it." />}
        {release && (
          <ScreenHeader
            eyebrow={project?.name}
            title={release.name}
            meta={
              <View className="flex-row flex-wrap items-center gap-x-3">
                <ReleaseStateMark state={release.state} />
                {release.date !== "" && <Text className="font-mono text-xs text-muted-foreground">{release.date}</Text>}
                {release.archived && <Text className="text-row text-muted-foreground">Archived</Text>}
              </View>
            }
            className="pt-2"
          />
        )}
        {release && (
          <View className="gap-2 px-4">
            <Microheader className="px-1">{tickets.data ? `Tickets ${tickets.data.total}` : "Tickets"}</Microheader>
            {tickets.isPending && <LoadingDisplay message="Loading its tickets" />}
            {tickets.error && <ErrorDisplay error={tickets.error} className="px-0" />}
            {tickets.data && tickets.data.items.length === 0 && <EmptyRow message="No tickets you can open are in this release." />}
            {tickets.data && tickets.data.items.length > 0 && (
              <View className="overflow-hidden rounded-xl border border-border bg-card">
                {tickets.data.items.map((entry, i) => (
                  <ReleaseTicketRow
                    key={entry.id}
                    entry={entry}
                    ticketKey={releaseTicketKey(entry, projects)}
                    first={i === 0}
                    onPress={() => router.push(`/board/ticket/${entry.id}`)}
                  />
                ))}
              </View>
            )}
            {tickets.data && tickets.data.total > RELEASE_TICKET_LIMIT && (
              <Text className="px-1 text-xs text-muted-foreground">{`Showing the first ${RELEASE_TICKET_LIMIT} of ${tickets.data.total} tickets.`}</Text>
            )}
          </View>
        )}
      </ScrollView>
    </ProjectRevokedGate>
  );
};
