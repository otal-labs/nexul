import { useRouter, type Href } from "expo-router";
import { useState } from "react";
import { Linking, Pressable, View } from "react-native";

import { LANES, laneEmptyLine, laneLabel, laneShort, laneWhy, pullRequestURL, type Lane, type LaneItem } from "@nexul/client-core/ticketLane";
import { StatusKind } from "@nexul/client-core/boardStage";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Orbit } from "@/components/Orbit";
import { Row } from "@/components/Row";
import { Segments } from "@/components/Segments";
import { Skeleton } from "@/components/Skeleton";
import { StatusGlyph } from "@/components/StatusGlyph";
import { Button } from "@/components/ui/button";
import { CircleQuestionMark, GitPullRequest } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useFetchLane } from "@/hooks/TicketLaneHooks";
import { useReadAhead } from "@/lib/readAhead";
import { laneRowRoute, type LaneTicket } from "@/models/TicketLane";

const FIRST = 5;
const MORE = 20;
const MAX = 100;

// The row's mark says what the lane does: a question to answer, a play turning, a stage to look at.
const LaneMark = ({ item }: { item: LaneItem<LaneTicket> }) => {
  if (item.reason === "question") return <Icon as={CircleQuestionMark} className="size-[18px] text-brand" />;
  if (item.reason === "run") return <Orbit size={20} live className="-mx-px" />;
  if (item.reason === "to_test") return <StatusGlyph kind={StatusKind.Testing} />;
  if (item.lane === "ready_to_merge") return <StatusGlyph kind={StatusKind.Done} />;
  if (item.lane === "working") return <StatusGlyph kind={StatusKind.Progress} />;
  return <StatusGlyph kind={StatusKind.Review} />;
};

// The row opens the ticket, or a question's run; a pull request reason also opens the pull request, beside the row.
const LaneRow = ({ item, prefix }: { item: LaneItem<LaneTicket>; prefix: string | undefined }) => {
  const router = useRouter();
  const { ticket, pr } = item;
  const readAhead = useReadAhead();
  const route = laneRowRoute(item);
  const open = () => {
    if (route.startsWith("/board/ticket/")) readAhead(ticketQuery.options(ticket.id, ""));
    router.push(route as Href, { withAnchor: true });
  };
  const key = prefix ? `${prefix}-${ticket.number}` : `#${ticket.number}`;
  const why = `${laneWhy({ ...item, claim: ticket.claim })}${pr ? ` #${pr.number}` : ""}`;
  return (
    <View className="flex-row items-center">
      <Row
        className="flex-1"
        aria-label={`${ticket.title}, ${key}, ${why}`}
        leading={
          <View className="w-[38px] items-center">
            <LaneMark item={item} />
          </View>
        }
        title={ticket.title}
        sub={`${key} · ${why}`}
        onPress={open}
      />
      {pr && (
        <Pressable
          role="link"
          aria-label={`Open ${pr.owner}/${pr.repo}#${pr.number}`}
          onPress={() => void Linking.openURL(pullRequestURL(pr))}
          className="-ml-4 mr-2.5 size-12 items-center justify-center rounded-full active:bg-accent"
        >
          <Icon as={GitPullRequest} className="size-[18px] text-muted-foreground" />
        </Pressable>
      )}
    </View>
  );
};

// The top of the inbox: the viewer's open tickets by lane across the workspace, each view one request (ADR 0241).
export const LanesSection = () => {
  const [lane, setLane] = useState<Lane>("needs_you");
  const [limit, setLimit] = useState(FIRST);
  const { data, error, isPending, isPlaceholderData } = useFetchLane(lane, limit);
  const { data: projects } = useFetchProjects();
  const prefixOf = (projectId: string) => projects?.find((p) => p.id === projectId)?.prefix;
  const nothing = !!data && LANES.every((l) => data.counts[l] === 0);
  const waiting = isPlaceholderData && data?.items.length === 0 && data.total > 0;
  const hidden = data && !waiting ? Math.min(data.total, MAX) - data.items.length : 0;
  const pick = (value: Lane) => {
    setLane(value);
    setLimit(FIRST);
  };

  return (
    <View aria-label="Your lanes" className="pb-2">
      {isPending && <Skeleton message="Loading your lanes" rows={3} />}
      {error && <ErrorDisplay error={error} />}
      {nothing && <Text className="px-5 py-3 text-label text-muted-foreground">Nothing needs you.</Text>}
      {data && !nothing && (
        <>
          <Segments
            label="Lane"
            value={lane}
            onChange={pick}
            segments={LANES.map((l) => ({ value: l, label: laneShort[l], name: laneLabel[l], count: data.counts[l] || undefined }))}
          />
          {waiting && <Skeleton message="Loading your lanes" rows={Math.min(data.total, FIRST)} />}
          {data.items.length === 0 && !waiting && <Text className="px-5 py-3 text-label text-muted-foreground">{laneEmptyLine[lane]}</Text>}
          {data.items.length > 0 && (
            <View role="list" aria-label={laneLabel[lane]}>
              {data.items.map((item) => (
                <LaneRow key={item.ticket.id} item={item} prefix={prefixOf(item.ticket.project_id)} />
              ))}
            </View>
          )}
          {hidden > 0 && (
            <Button variant="ghost" size="sm" className="ml-[54px] self-start" onPress={() => setLimit((n) => Math.min(n + MORE, MAX))}>
              <Text className="text-muted-foreground">{`${hidden} more`}</Text>
            </Button>
          )}
        </>
      )}
      <View className="mt-2 h-px bg-border" />
    </View>
  );
};
