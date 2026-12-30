import { useState } from "react";
import { View } from "react-native";

import type { EntityAnswer } from "@nexul/client-core/actionState";
import { commitOf, ErrorGroupStatus, type ErrorGroup } from "@nexul/client-core/errorGroups";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RelativeTime } from "@/components/RelativeTime";
import { Segments } from "@/components/Segments";
import { Skeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useFetchStackErrors, useSetErrorGroupStatus } from "@/hooks/ErrorHooks";
import { useOpenTicket } from "@/hooks/useOpenTicket";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";

interface RowProps {
  group: ErrorGroup;
  stackId: string;
  archived: boolean;
  projectId: string | undefined;
  answer: EntityAnswer | undefined;
  canReadTickets: boolean;
}

// What was raised and where, how often and how lately, the deploy it first showed under, then the one move it offers: resolve or archive an open group, reopen one filed away.
const ErrorGroupRow = ({ group, stackId, archived, projectId, answer, canReadTickets }: RowProps) => {
  const openTicket = useOpenTicket();
  const setStatus = useSetErrorGroupStatus(stackId, archived);
  const ticketId = group.ticket_id;
  const isOpen = group.status === ErrorGroupStatus.Open;
  const gate = { permission: "stacks:write" as const, projectId, answer, verb: "change this stack's errors" };
  const move = (status: ErrorGroupStatus) => setStatus.mutate({ id: group.id, status });
  return (
    <View className="gap-1.5 px-4 py-2.5">
      <View className="gap-0.5">
        <Text className="text-body font-medium" numberOfLines={2}>
          {group.title}
        </Text>
        {group.culprit && (
          <Text className="font-mono text-micro text-muted-foreground" numberOfLines={1}>
            {group.culprit}
          </Text>
        )}
        <Text className="text-row tabular-nums text-muted-foreground">
          {`${group.count.toLocaleString()}× · last seen `}
          <RelativeTime iso={group.last_seen} />
          {group.first_deploy && ` · since ${commitOf(group.first_deploy)}`}
          {group.status === ErrorGroupStatus.Resolved && <Text className="text-row tabular-nums text-success">{" · resolved"}</Text>}
          {group.status === ErrorGroupStatus.Archived && " · archived"}
          {isOpen && group.regressed_in && <Text className="text-row tabular-nums text-warning">{` · regressed in ${commitOf(group.regressed_in)}`}</Text>}
        </Text>
      </View>
      {setStatus.error && <ErrorDisplay error={setStatus.error} className="px-0" />}
      <View className="flex-row flex-wrap justify-end gap-2">
        {ticketId && canReadTickets && (
          <Button variant="ghost" size="sm" aria-label={`Ticket of ${group.title}`} onPress={() => openTicket(ticketId)}>
            <Text>Ticket</Text>
          </Button>
        )}
        {isOpen && (
          <ActionButton {...gate} name="Archive" variant="ghost" size="sm" aria-label={`Archive ${group.title}`} disabled={setStatus.isPending} onPress={() => move(ErrorGroupStatus.Archived)}>
            <Text>Archive</Text>
          </ActionButton>
        )}
        {isOpen && (
          <ActionButton {...gate} name="Resolve" variant="outline" size="sm" aria-label={`Resolve ${group.title}`} disabled={setStatus.isPending} onPress={() => move(ErrorGroupStatus.Resolved)}>
            <Text>Resolve</Text>
          </ActionButton>
        )}
        {!isOpen && (
          <ActionButton {...gate} name="Reopen" variant="outline" size="sm" aria-label={`Reopen ${group.title}`} disabled={setStatus.isPending} onPress={() => move(ErrorGroupStatus.Open)}>
            <Text>Reopen</Text>
          </ActionButton>
        )}
      </View>
    </View>
  );
};

// The stack's error groups from its Sentry DSN; turning tracking on or off stays on the web.
export const StackErrors = ({ stackId, projectId, answer }: { stackId: string; projectId: string | undefined; answer: EntityAnswer | undefined }) => {
  const [archived, setArchived] = useState(false);
  const { data, error, isPending } = useFetchStackErrors(stackId, archived);
  const canReadTickets = useAreaAccess(projectId)?.("tickets") === true;
  const empty = archived ? "No archived errors." : data?.dsn ? "No errors yet." : "Error tracking is off. Turn it on from the web.";
  return (
    <View className="pb-1">
      <Segments
        label="Show"
        value={archived ? "archived" : "current"}
        onChange={(next) => setArchived(next === "archived")}
        segments={[
          { value: "current", label: "Current" },
          { value: "archived", label: "Archived" },
        ]}
      />
      {isPending && <Skeleton message="Loading errors" rows={3} mark={0} sub className="px-1" />}
      {error && <ErrorDisplay error={error} className="px-4" />}
      {data && data.groups.length === 0 && <Text className="px-4 py-2 text-label text-muted-foreground">{empty}</Text>}
      {data?.groups.map((g) => (
        <ErrorGroupRow key={g.id} group={g} stackId={stackId} archived={archived} projectId={projectId} answer={answer} canReadTickets={canReadTickets} />
      ))}
      {data && data.total > data.groups.length && (
        <Text className="px-4 py-2 text-row text-muted-foreground">{`Showing the ${data.groups.length} most recent of ${data.total.toLocaleString()}.`}</Text>
      )}
    </View>
  );
};
