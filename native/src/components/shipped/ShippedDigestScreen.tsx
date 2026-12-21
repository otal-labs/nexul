import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { ScrollView, View } from "react-native";

import { digestWeek } from "@nexul/client-core/shipped";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { ScreenHeader } from "@/components/ScreenHeader";
import { ShippedDeployRow } from "@/components/shipped/ShippedDeployRow";
import { ShippedTicketRow } from "@/components/shipped/ShippedTicketRow";
import { Text } from "@/components/ui/text";
import { useNotification } from "@/hooks/NotificationHooks";
import { useFetchShipped } from "@/hooks/ShippedHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { formatDate } from "@/lib/time";

const more = (count: number, noun: string) => (count > 0 ? `${count} more ${noun}` : "");

// A weekly digest notice opens here: its project's week, read again as the reader can see it now, like the web's pane.
export const ShippedDigestScreen = () => {
  const router = useRouter();
  const { notice: noticeId } = useLocalSearchParams<{ notice: string }>();
  const notice = useNotification(noticeId);
  const projectId = notice.data?.subject_id;
  const week = notice.data ? digestWeek(notice.data.created_at) : undefined;
  const { data, error, isPending } = useFetchShipped(projectId, week && { since: week.since, until: week.until });
  const can = useAreaAccess(projectId);
  const empty = data && data.tickets.length + data.deploys.length === 0;

  return (
    <ProjectRevokedGate projectId={projectId}>
      <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
        <Stack.Screen options={{ title: "Weekly digest" }} />
        {notice.isPending && <LoadingDisplay message="Loading the digest" />}
        {notice.error && <ErrorDisplay error={notice.error} />}
        {notice.data === null && <Text className="px-4 py-2 text-row text-muted-foreground">This digest isn&apos;t in your inbox.</Text>}
        {notice.data && week && (
          <ScreenHeader
            title={notice.data.subject_title}
            meta={`${formatDate(week.since)} to ${formatDate(week.lastDay)}, as far as you can read it now.`}
            className="pt-2"
          />
        )}
        {notice.data && (
          <View className="gap-6 px-4">
            {isPending && <LoadingDisplay message="Loading that week" />}
            {error && <ErrorDisplay error={error} notFound="This project doesn't exist or you can't open it." className="px-0" />}
            {empty && <EmptyRow message="Nothing from that week is yours to read any more." />}
            {data && data.tickets.length > 0 && (
              <View className="gap-2">
                <Microheader className="px-1">{`Tickets ${data.tickets_total}`}</Microheader>
                <View className="overflow-hidden rounded-xl border border-border bg-card">
                  {data.tickets.map((ticket, i) => (
                    <ShippedTicketRow
                      key={ticket.id}
                      ticket={ticket}
                      first={i === 0}
                      onPress={can?.("tickets") ? () => router.push(`/board/ticket/${ticket.id}`) : undefined}
                    />
                  ))}
                </View>
                {more(data.tickets_total - data.tickets.length, "tickets") !== "" && (
                  <Text className="px-1 text-xs text-muted-foreground">{more(data.tickets_total - data.tickets.length, "tickets")}</Text>
                )}
              </View>
            )}
            {data && data.deploys.length > 0 && (
              <View className="gap-2">
                <Microheader className="px-1">{`Deploys ${data.deploys_total}`}</Microheader>
                <View className="overflow-hidden rounded-xl border border-border bg-card">
                  {data.deploys.map((deploy, i) => (
                    <ShippedDeployRow
                      key={deploy.id}
                      deploy={deploy}
                      first={i === 0}
                      onPress={can?.("stacks") ? () => router.push(`/deploys/deploy/${deploy.id}`) : undefined}
                    />
                  ))}
                </View>
                {more(data.deploys_total - data.deploys.length, "deploys") !== "" && (
                  <Text className="px-1 text-xs text-muted-foreground">{more(data.deploys_total - data.deploys.length, "deploys")}</Text>
                )}
              </View>
            )}
          </View>
        )}
      </ScrollView>
    </ProjectRevokedGate>
  );
};
