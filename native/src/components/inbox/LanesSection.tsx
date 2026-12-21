import { useRouter, type Href } from "expo-router";
import GitPullRequest from "lucide-react-native/icons/git-pull-request";
import { useState } from "react";
import { Linking, Pressable, ScrollView, View } from "react-native";

import { LANES, laneLabel, laneWhy, pullRequestURL, type Lane } from "@nexul/client-core/ticketLane";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { RelativeTime } from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchLane } from "@/hooks/TicketLaneHooks";
import { cn } from "@/lib/utils";
import { laneDot, laneRowRoute, type LaneItem } from "@/models/TicketLane";

const FIRST = 5;
const MORE = 20;
const MAX = 100;

const short: Record<Lane, string> = { needs_you: "Needs you", working: "Working", in_review: "In review", ready_to_merge: "To merge" };

const emptyLine: Record<Lane, string> = {
  needs_you: "Nothing needs you.",
  working: "Nothing of yours is running.",
  in_review: "Nothing of yours is in review.",
  ready_to_merge: "Nothing of yours is ready to merge.",
};

// The row opens the ticket, or a question's run; a pull request reason also opens the pull request, beside the row.
const LaneRow = ({ item, prefix }: { item: LaneItem; prefix: string | undefined }) => {
  const router = useRouter();
  const { ticket, pr } = item;
  const key = prefix ? `${prefix}-${ticket.number}` : `#${ticket.number}`;
  const why = `${laneWhy({ ...item, claim: ticket.claim })}${pr ? ` #${pr.number}` : ""}`;
  return (
    <View className="flex-row items-start">
      <Pressable
        role="button"
        aria-label={`${ticket.title}, ${key}, ${why}`}
        onPress={() => router.push(laneRowRoute(item) as Href, { withAnchor: true })}
        className="min-h-14 min-w-0 flex-1 flex-row gap-3 px-5 py-2.5 active:bg-accent"
      >
        <View className="h-6 w-2 items-center justify-center">
          <View className={cn("size-2 rounded-full", laneDot[item.lane])} />
        </View>
        <View className="min-w-0 flex-1 gap-0.5">
          <View className="flex-row items-start gap-3">
            <Text numberOfLines={2} className="min-w-0 flex-1 text-body font-medium">
              {ticket.title}
            </Text>
            <Text className="font-mono text-xs leading-6 text-muted-foreground">
              <RelativeTime iso={ticket.updated_at} />
            </Text>
          </View>
          <Text className="text-row text-muted-foreground">
            <Text className="font-mono text-xs text-muted-foreground">{key}</Text>
            {` · ${why}`}
          </Text>
        </View>
      </Pressable>
      {pr && (
        <Pressable
          role="link"
          aria-label={`Open ${pr.owner}/${pr.repo}#${pr.number}`}
          onPress={() => void Linking.openURL(pullRequestURL(pr))}
          className="mr-2 size-12 items-center justify-center rounded-lg active:bg-accent"
        >
          <Icon as={GitPullRequest} className="size-4 text-muted-foreground" />
        </Pressable>
      )}
    </View>
  );
};

// The top of the inbox: the viewer's open tickets by lane across the workspace, each view one request (ADR 0241).
export const LanesSection = () => {
  const [lane, setLane] = useState<Lane>("needs_you");
  const [limit, setLimit] = useState(FIRST);
  const { data, error, isPending } = useFetchLane(lane, limit);
  const { data: projects } = useFetchProjects();
  const prefixOf = (projectId: string) => projects?.find((p) => p.id === projectId)?.prefix;
  const nothing = !!data && LANES.every((l) => data.counts[l] === 0);
  const hidden = data ? Math.min(data.total, MAX) - data.items.length : 0;
  const pick = (value: string | undefined) => {
    if (!value) return;
    setLane(value as Lane);
    setLimit(FIRST);
  };

  return (
    <View aria-label="Your lanes" className="gap-2 pb-4">
      <Microheader className="px-5">Your lanes</Microheader>
      {isPending && <LoadingDisplay message="Loading your lanes" />}
      {error && <ErrorDisplay error={error} />}
      {nothing && (
        <View className="px-5">
          <EmptyRow message="Nothing needs you." />
        </View>
      )}
      {data && !nothing && (
        <>
          <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerClassName="px-5">
            <ToggleGroup type="single" variant="outline" value={lane} onValueChange={pick} aria-label="Lane">
              {LANES.map((l, i) => (
                <ToggleGroupItem
                  key={l}
                  value={l}
                  isFirst={i === 0}
                  isLast={i === LANES.length - 1}
                  aria-label={`${laneLabel[l]}, ${data.counts[l]}`}
                  className="min-h-11 gap-1.5 px-3"
                >
                  <Text>{short[l]}</Text>
                  {data.counts[l] > 0 && <Text className="font-mono text-xs text-muted-foreground">{data.counts[l]}</Text>}
                </ToggleGroupItem>
              ))}
            </ToggleGroup>
          </ScrollView>
          {data.items.length === 0 && (
            <View className="px-5">
              <EmptyRow message={emptyLine[lane]} />
            </View>
          )}
          {data.items.length > 0 && (
            <View role="list" aria-label={laneLabel[lane]}>
              {data.items.map((item) => (
                <LaneRow key={item.ticket.id} item={item} prefix={prefixOf(item.ticket.project_id)} />
              ))}
            </View>
          )}
          {hidden > 0 && (
            <Button variant="ghost" size="sm" className="self-start px-5" onPress={() => setLimit((n) => Math.min(n + MORE, MAX))}>
              <Text className="text-sm text-muted-foreground">{`${hidden} more`}</Text>
            </Button>
          )}
        </>
      )}
    </View>
  );
};
