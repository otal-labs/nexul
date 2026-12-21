import { useRouter } from "expo-router";
import { useState } from "react";
import { View } from "react-native";

import type { EntityAnswer } from "@nexul/client-core/actionState";
import { commitOf, ErrorGroupStatus, type ErrorGroup } from "@nexul/client-core/errorGroups";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { RelativeTime } from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useFetchStackErrors, useSetErrorGroupStatus } from "@/hooks/ErrorHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";

interface RowProps {
  group: ErrorGroup;
  first: boolean;
  projectId: string | undefined;
  answer: EntityAnswer | undefined;
  canReadTickets: boolean;
}

// What was raised and where, how often and how lately, the deploy it first showed under, then the one move it offers: resolve or archive an open group, reopen one filed away.
const ErrorGroupRow = ({ group, first, projectId, answer, canReadTickets }: RowProps) => {
  const router = useRouter();
  const setStatus = useSetErrorGroupStatus();
  const isOpen = group.status === ErrorGroupStatus.Open;
  const gate = { permission: "stacks:write" as const, projectId, answer, verb: "change this stack's errors" };
  const move = (status: ErrorGroupStatus) => setStatus.mutate({ id: group.id, status });
  return (
    <View className={cn("gap-2 px-4 py-3", !first && "border-t border-border")}>
      <View className="gap-0.5">
        <Text className="text-body font-medium" numberOfLines={2}>
          {group.title}
        </Text>
        {group.culprit && (
          <Text className="font-mono text-xs text-muted-foreground" numberOfLines={1}>
            {group.culprit}
          </Text>
        )}
        <Text className="font-mono text-xs text-muted-foreground">
          {`${group.count.toLocaleString()}× · last seen `}
          <RelativeTime iso={group.last_seen} />
          {group.first_deploy && ` · since ${commitOf(group.first_deploy)}`}
          {group.status === ErrorGroupStatus.Resolved && <Text className="font-mono text-xs text-success">{" · resolved"}</Text>}
          {group.status === ErrorGroupStatus.Archived && " · archived"}
          {isOpen && group.regressed_in && <Text className="font-mono text-xs text-warning">{` · regressed in ${commitOf(group.regressed_in)}`}</Text>}
        </Text>
      </View>
      {setStatus.error && <ErrorDisplay error={setStatus.error} className="px-0" />}
      <View className="flex-row flex-wrap justify-end gap-2">
        {group.ticket_id && canReadTickets && (
          <Button variant="ghost" aria-label={`Ticket of ${group.title}`} onPress={() => router.push(`/board/ticket/${group.ticket_id}`)}>
            <Text>Ticket</Text>
          </Button>
        )}
        {isOpen && (
          <ActionButton {...gate} name="Archive" variant="ghost" aria-label={`Archive ${group.title}`} disabled={setStatus.isPending} onPress={() => move(ErrorGroupStatus.Archived)}>
            <Text>Archive</Text>
          </ActionButton>
        )}
        {isOpen && (
          <ActionButton {...gate} name="Resolve" variant="outline" aria-label={`Resolve ${group.title}`} disabled={setStatus.isPending} onPress={() => move(ErrorGroupStatus.Resolved)}>
            <Text>Resolve</Text>
          </ActionButton>
        )}
        {!isOpen && (
          <ActionButton {...gate} name="Reopen" variant="outline" aria-label={`Reopen ${group.title}`} disabled={setStatus.isPending} onPress={() => move(ErrorGroupStatus.Open)}>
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
  const { data, error, isPending } = useFetchStackErrors(stackId, archived, true);
  const canReadTickets = useAreaAccess(projectId)?.("tickets") === true;
  const empty = archived ? "No archived errors." : data?.dsn ? "No errors yet." : "Error tracking is off. Turn it on from the web.";
  return (
    <View className="gap-2">
      <View className="flex-row items-center justify-between px-1">
        <Microheader>Errors</Microheader>
        <ToggleGroup type="single" variant="outline" value={archived ? "archived" : "current"} onValueChange={(next) => next && setArchived(next === "archived")} aria-label="Show">
          <ToggleGroupItem value="current" isFirst className="min-h-11 px-3">
            <Text>Current</Text>
          </ToggleGroupItem>
          <ToggleGroupItem value="archived" isLast className="min-h-11 px-3">
            <Text>Archived</Text>
          </ToggleGroupItem>
        </ToggleGroup>
      </View>
      {isPending && <LoadingDisplay message="Loading errors" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {data && data.groups.length === 0 && <EmptyRow message={empty} />}
      {data && data.groups.length > 0 && (
        <View className="overflow-hidden rounded-xl border border-border bg-card">
          {data.groups.map((g, i) => (
            <ErrorGroupRow key={g.id} group={g} first={i === 0} projectId={projectId} answer={answer} canReadTickets={canReadTickets} />
          ))}
        </View>
      )}
      {data && data.total > data.groups.length && (
        <Text className="px-1 text-xs text-muted-foreground">{`Showing the ${data.groups.length} most recent of ${data.total.toLocaleString()}.`}</Text>
      )}
    </View>
  );
};
